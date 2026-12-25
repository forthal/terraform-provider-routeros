package routeros

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	tfstate "github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const testContainer = "routeros_container.test"

// Needs device-mode container=yes and the image of busybox on the router as
// the file ROS_TEST_CONTAINER_FILE, which the test environment puts there
// (make testenv-up DEVICE_MODE=container, or provision-hardware), so it
// needs no internet. dns is set: a container does not start on a router
// without DNS servers (a real router without internet), and busybox needs
// none. TestAccContainerTest_remoteImage pulls an image instead.
func TestAccContainerTest_basic(t *testing.T) {
	testRequireDeviceMode(t, "container")
	file := os.Getenv("ROS_TEST_CONTAINER_FILE")
	if file == "" {
		t.Skip("needs the image file on the router, ROS_TEST_CONTAINER_FILE " +
			"(make testenv-up DEVICE_MODE=container, or testenv provision-hardware)")
	}
	if os.Getenv("TF_ACC") != "" { // resource.Test skips without it
		testRequireRouterFile(t, file)
	}
	for i, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/container", "routeros_container"),
				Steps: []resource.TestStep{
					{
						Config: testAccContainerConfig(t, name, i, file, "A=1", ":rw", ""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testContainer),
							resource.TestCheckResourceAttr(testContainer, "name", "test-"+name),
							resource.TestCheckResourceAttr(testContainer, "file", file),
							resource.TestCheckResourceAttr(testContainer, "root_dir", "/test-"+name+"-root"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
							resource.TestCheckResourceAttr(testContainer, "running", "true"),
							resource.TestCheckResourceAttr(testContainer, "env.#", "2"),
							resource.TestCheckTypeSetElemAttr(testContainer, "env.*", "A=1"),
							resource.TestCheckTypeSetElemAttr(testContainer, "mount.*", "/test-"+name+":/data:rw"),
							testCheckList(testContainer, "hosts", "router:172.17.0.1"),
							testCheckList(testContainer, "dns", fmt.Sprintf("172.17.%v.1", 10+i)),
							testCheckSet(testContainer, "cpu_list", "cpu0"),
							testCheckList(testContainer, "entrypoint", "/bin/busybox", "env"),
							testCheckList(testContainer, "shell", "/bin/sh", "-c"),
							testCheckList(testContainer, "envlist", "t046b-"+name, "t046a-"+name),
							resource.TestCheckResourceAttr(testContainer, "tmpfs.#", "2"),
							resource.TestCheckResourceAttr(testContainer, "stop_time", "5s"),
							resource.TestCheckResourceAttr(testContainer, "restart_policy", "on-failure"),
							resource.TestCheckResourceAttrSet(testContainer, "image_id"),
							resource.TestCheckResourceAttrSet(testContainer, "memory_current"),
							testCheckRouterItemAttr(testContainer, "/container", "layer-dir", ""), // left out
						),
					},
					{
						// The mount without a mode, as after an upgrade from a
						// state with :rw: no change of the mount, RouterOS
						// keeps rw, and the plan after the apply is empty.
						Config: testAccContainerConfig(t, name, i, file, "A=2", "", ""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckTypeSetElemAttr(testContainer, "env.*", "A=2"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
							resource.TestCheckTypeSetElemAttr(testContainer, "mount.*", "/test-"+name+":/data:rw"),
						),
					},
					{
						// rw to ro is a change, made in place.
						Config: testAccContainerConfig(t, name, i, file, "A=2", ":ro", ""),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testContainer, plancheck.ResourceActionUpdate),
							},
						},
						Check: resource.TestCheckTypeSetElemAttr(testContainer, "mount.*", "/test-"+name+":/data:ro"),
					},
					{
						// Without a mode again: no change, the router keeps
						// ro.
						Config: testAccContainerConfig(t, name, i, file, "A=2", "", ""),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.TestCheckTypeSetElemAttr(testContainer, "mount.*", "/test-"+name+":/data:ro"),
					},
					{
						// RouterOS refuses the update, which needs the
						// container stopped, and it runs again.
						Config: strings.Replace(testAccContainerConfig(t, name, i, file, "A=2", "", ""),
							`["cpu0"]`, `["99"]`, 1),
						ExpectError: regexp.MustCompile("any value of cpu"),
					},
					{
						Config: testAccContainerConfig(t, name, i, file, "A=2", "", ""),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.TestCheckResourceAttr(testContainer, "status", "running"),
					},
					{
						// RouterOS keeps the root directory a container was
						// added with: a new one is a new container.
						Config: testAccContainerConfig(t, name, i, file, "A=2", "", "-2"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testContainer, plancheck.ResourceActionReplace),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testContainer, "root_dir", "/test-"+name+"-root-2"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
						),
					},
				},
			})
		})
	}
}

func testAccContainerConfig(t *testing.T, name string, n int, file, env, mountMode, rootSuffix string) string {
	labels := ""
	if testCheckMinVersion(t, "7.26") {
		labels = "\n  labels         = [\"b=2\", \"a=1\"]"
	}
	return fmt.Sprintf(`%v

resource "routeros_interface_veth" "test" {
  name    = "veth-%[2]v"
  address = ["172.17.%[3]v.2/24"]
  gateway = "172.17.%[3]v.1"
}

resource "routeros_container_envs" "a" {
  name  = "t046a-%[2]v"
  key   = "T046A"
  value = "a"
}

resource "routeros_container_envs" "b" {
  name  = "t046b-%[2]v"
  key   = "T046B"
  value = "b"
}

resource "routeros_container" "test" {
  name           = "test-%[2]v"
  interface      = [routeros_interface_veth.test.name]
  file           = %[5]q
  cmd            = "sleep 3600"
  root_dir       = "test-%[2]v-root%[7]v" # RouterOS reads it back as /test-...
  env            = [%[4]q, "B=b"]
  mount          = ["/test-%[2]v:/data%[6]v"]
  hosts          = ["router:172.17.0.1"]
  dns            = ["172.17.%[3]v.1"]
  cpu_list       = ["cpu0"]
  entrypoint     = ["/bin/busybox", "env"] # runs cmd
  shell          = ["/bin/sh", "-c"]
  envlist        = [routeros_container_envs.b.name, routeros_container_envs.a.name]
  tmpfs          = ["/scratch:1M:01777", "/run:64k"]%[8]v
  stop_time      = "5s"
  restart_policy = "on-failure"
}
`, providerConfig, name, 10+n, env, file, mountMode, rootSuffix, labels)
}

// The times and the layer directory in another form than RouterOS reads them
// back plan nothing, neither after the apply nor written differently again.
// RouterOS cannot change the layer directory: another one is a new container.
// The container does not run, as the times of a health check would need one.
func TestAccContainerTest_forms(t *testing.T) {
	testRequireDeviceMode(t, "container")
	file := os.Getenv("ROS_TEST_CONTAINER_FILE")
	if file == "" {
		t.Skip("needs the image file on the router, ROS_TEST_CONTAINER_FILE")
	}
	if os.Getenv(resource.EnvTfAcc) != "" { // resource.Test skips without it
		testRequireRouterFile(t, file)
	}
	for i, name := range testNames {
		t.Run(name, func(t *testing.T) {
			dir := "t034-" + name
			testRemoveRouterFiles(t, dir+"-layers", dir+"-layers2")
			config := func(layers, second, minute string) string {
				return testAccContainerFormsConfig(name, i, file, layers, second, minute)
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/container", "routeros_container"),
				Steps: []resource.TestStep{
					{
						Config: config(dir+"-layers", "5", "90"),
						Check: resource.ComposeTestCheckFunc(
							testContainerUnpacked(testContainer),
							testCheckRouterItemAttr(testContainer, "/container", "layer-dir", "/"+dir+"-layers"),
							testCheckRouterItemAttr(testContainer, "/container", "stop-time", "5s"),
							testCheckRouterItemAttr(testContainer, "/container", "healthcheck-interval", "1m30s"),
							testCheckRouterItemAttr(testContainer, "/container", "healthcheck-start-interval", "5s"),
							testCheckRouterItemAttr(testContainer, "/container", "healthcheck-start-period", "1m30s"),
							testCheckRouterItemAttr(testContainer, "/container", "healthcheck-timeout", "5s"),
						),
					},
					{
						Config: config("/"+dir+"-layers/", "5000ms", "90000ms"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						// An update of another attribute, with the same directory,
						// which is not known before the apply.
						Config: strings.Replace(config(dir+"-layers", "5s", "1m30s"), fmt.Sprintf("layer_dir = %q", dir+"-layers"),
							"layer_dir = terraform_data.layers.output\n  comment   = \"two\"", 1) + fmt.Sprintf(`
resource "terraform_data" "layers" {
  input = %q
}
`, dir+"-layers"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectUnknownValue(testContainer, tfjsonpath.New("layer_dir")),
								plancheck.ExpectResourceAction(testContainer, plancheck.ResourceActionUpdate),
							},
						},
						Check: testCheckRouterItemAttr(testContainer, "/container", "layer-dir", "/"+dir+"-layers"),
					},
					{
						// Another attribute alone.
						Config: strings.Replace(config(dir+"-layers", "5s", "1m30s"), "  running ", "  comment   = \"three\"\n  running ", 1),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testContainer, plancheck.ResourceActionUpdate),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testContainer, "/container", "comment", "three"),
							testCheckRouterItemAttr(testContainer, "/container", "layer-dir", "/"+dir+"-layers"),
						),
					},
					{
						Config: config("//"+dir+"-layers2//a/", "5s", "1m30s"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testContainer, plancheck.ResourceActionReplace),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							testContainerUnpacked(testContainer),
							testCheckRouterItemAttr(testContainer, "/container", "layer-dir", "/"+dir+"-layers2/a"),
						),
					},
					{
						// The directory the first container left behind.
						Config: config(dir+"-layers", "5s", "1m30s"),
						Check: resource.ComposeTestCheckFunc(
							testContainerUnpacked(testContainer),
							testCheckRouterItemAttr(testContainer, "/container", "layer-dir", "/"+dir+"-layers"),
						),
					},
				},
			})
		})
	}
}

func testAccContainerFormsConfig(name string, n int, file, layers, second, minute string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_veth" "test" {
  name    = "veth-t034-%[2]v"
  address = ["172.17.%[3]v.2/24"]
  gateway = "172.17.%[3]v.1"
}

resource "routeros_container" "test" {
  name      = "t034-%[2]v"
  interface = [routeros_interface_veth.test.name]
  file      = %[4]q
  root_dir  = "t034-%[2]v-root"
  layer_dir = %[5]q
  running   = false

  stop_time                  = %[6]q
  healthcheck_interval       = %[7]q
  healthcheck_start_interval = %[6]q
  healthcheck_start_period   = %[7]q
  healthcheck_timeout        = %[6]q
}
`, providerConfig, name, 30+n, file, layers, second, minute)
}

// testContainerUnpacked waits until the image is unpacked: RouterOS does not
// change or remove the container before.
func testContainerUnpacked(name string) resource.TestCheckFunc {
	return func(s *tfstate.State) error {
		var item MikrotikItem
		for start := time.Now(); time.Since(start) < 2*time.Minute; time.Sleep(time.Second) {
			if err := testCheckResourceExists(name, "/container", &item)(s); err != nil {
				return err
			}
			if containerStatus(item) == "stopped" {
				return nil
			}
		}
		return fmt.Errorf("%s is not unpacked: %s", name, containerStatus(item))
	}
}

// testRemoveRouterFiles removes the files when the test ends: RouterOS leaves
// the layer directory of a removed container behind.
func testRemoveRouterFiles(t *testing.T, names ...string) {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		return // resource.Test skips the test.
	}
	testRequireTestRouter(t)
	t.Cleanup(func() {
		c, closeClient, err := testRouterClient()
		if err != nil {
			t.Errorf("removing %v: %v", names, err)
			return
		}
		defer closeClient()
		for _, name := range names {
			files, err := ReadItemsFiltered([]string{"name=" + name}, "/file", c)
			if err != nil {
				t.Errorf("looking up %s: %v", name, err)
				continue
			}
			for _, f := range *files {
				if err := DeleteItem(&ItemId{Id, f.GetID(Id)}, "/file", c); err != nil {
					t.Errorf("removing %s: %v", name, err)
				}
			}
		}
	})
}

// The directories in another form than RouterOS reads them back.
func TestAccContainerConfigTest_directories(t *testing.T) {
	testRequireDeviceMode(t, "container")
	// memory-max, swap-max and swap-current of the menu have no attribute yet.
	t.Setenv("ROS_STRICT_SCHEMA", "")
	const name = "routeros_container_config.test"
	config := func(tmp, layers string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_container_config" "test" {
  tmpdir    = %q
  layer_dir = %q
}
`, tmp, layers)
	}
	testRestoreItem(t, "/container/config", nil, "tmpdir", "layer-dir")
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			dir := "t034-" + transport
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, transport)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: config(dir+"/tmp", dir+"/layers"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(name, "tmpdir", "/"+dir+"/tmp"),
							resource.TestCheckResourceAttr(name, "layer_dir", "/"+dir+"/layers"),
						),
					},
					{
						Config: config("/"+dir+"/tmp", "/"+dir+"/layers"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
				},
			})
		})
	}
}

// Pulls busybox from Docker Hub with remote_image, so it needs internet on
// the router: ROS_TEST_INTERNET=1 says the router has it. It covers what
// file does not: the pull, the name of the image read back, a tag left out
// for latest (no change) and another image (a new container).
func TestAccContainerTest_remoteImage(t *testing.T) {
	testRequireDeviceMode(t, "container")
	if os.Getenv("ROS_TEST_INTERNET") != "1" {
		t.Skip("pulls from Docker Hub: needs internet on the router (ROS_TEST_INTERNET=1)")
	}
	for i, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/container", "routeros_container"),
				Steps: []resource.TestStep{
					{
						Config: testAccContainerRemoteConfig(name, i, "library/busybox:latest"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testContainer),
							resource.TestCheckResourceAttr(testContainer, "remote_image", "library/busybox:latest"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
							resource.TestCheckResourceAttrSet(testContainer, "image_id"),
						),
					},
					{
						// The same image: latest is the tag left out.
						Config: testAccContainerRemoteConfig(name, i, "library/busybox"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						// Another image: a new container.
						Config: testAccContainerRemoteConfig(name, i, "library/busybox:1.37"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testContainer, plancheck.ResourceActionReplace),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testContainer, "remote_image", "library/busybox:1.37"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
						),
					},
				},
			})
		})
	}
}

func testAccContainerRemoteConfig(name string, n int, image string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_veth" "test" {
  name    = "veth-pull-%[2]v"
  address = ["172.17.%[3]v.2/24"]
  gateway = "172.17.%[3]v.1"
}

resource "routeros_container" "test" {
  name         = "test-pull-%[2]v"
  interface    = [routeros_interface_veth.test.name]
  remote_image = %[4]q
  cmd          = "sleep 3600"
  root_dir     = "/test-pull-%[2]v-root"
}
`, providerConfig, name, 20+n, image)
}

// testRequireRouterFile fails the test unless the router has the file, so a
// missing image is named before the test adds anything. It asks REST at
// ROS_HOSTURL's host and ROS_TEST_REST_PORT.
func testRequireRouterFile(t *testing.T, name string) {
	t.Helper()
	host := reHost.FindStringSubmatch(os.Getenv("ROS_HOSTURL"))
	if host == nil {
		t.Fatalf("ROS_HOSTURL %q: no host", os.Getenv("ROS_HOSTURL"))
	}
	u := "https://" + testHostPort(host[1], "ROS_TEST_REST_PORT", "") + "/rest/file?name=" + url.QueryEscape(name)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(os.Getenv("ROS_USERNAME"), os.Getenv("ROS_PASSWORD"))
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		// The test router's certificate is self-signed, as with ROS_INSECURE.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("looking up %s on the router: %v", name, err)
	}
	defer res.Body.Close()
	var files []map[string]string
	if err := json.NewDecoder(res.Body).Decode(&files); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("looking up %s on the router: %s %v", name, res.Status, err)
	}
	if len(files) == 0 {
		t.Fatalf("ROS_TEST_CONTAINER_FILE=%s: no such file on the router "+
			"(make testenv-up DEVICE_MODE=container, or testenv provision-hardware, puts it there)", name)
	}
}

// containerTestClient is a router with one container.
type containerTestClient struct {
	running             bool
	status              string // while it runs, if not running
	stopTakes           time.Duration
	lateStop            bool // it is running during the stop, not stopping
	stopped             time.Time
	stopErr, updateErr  error
	startErr            error
	starts, stops, sets int
}

func (c *containerTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *containerTestClient) GetTransport() TransportType  { return TransportREST }
func (c *containerTestClient) SendRequest(method crudMethod, _ *URL, _ MikrotikItem, result interface{}) error {
	status, stopping := "stopped", time.Now().Before(c.stopped)
	switch {
	case stopping && c.lateStop:
		status = "running"
	case stopping:
		status = "stopping"
	case c.running && c.status != "":
		status = c.status
	case c.running:
		status = "running"
	}
	item := MikrotikItem{".id": "*1", "name": "t", status: "true"}
	switch method {
	case crudRead:
		*result.(*[]MikrotikItem) = []MikrotikItem{item}
	case crudUpdate:
		c.sets++
		if c.updateErr != nil {
			return c.updateErr
		}
		*result.(*MikrotikItem) = item
	case crudStop:
		c.stops++
		if c.stopErr != nil {
			return c.stopErr
		}
		c.running, c.stopped = false, time.Now().Add(c.stopTakes)
	case crudStart:
		c.starts++
		if status != "stopped" {
			return fmt.Errorf("started while %s", status)
		}
		c.status = ""
		if c.startErr != nil {
			return c.startErr
		}
		c.running = true
	default:
		return fmt.Errorf("unexpected request %v", method)
	}
	return nil
}

// An update RouterOS refuses leaves the container as it was: running again if
// it ran, and stopped if it did not, whatever the configuration wants.
func TestContainerFailedUpdate(t *testing.T) {
	staticTestSetVersion(t)
	refused := fmt.Errorf("input does not match any value of cpu")
	for _, tt := range []struct {
		name    string
		client  containerTestClient
		want    string // in the errors
		running bool
		starts  int
	}{
		{"it ran", containerTestClient{running: true, updateErr: refused}, "value of cpu", true, 1},
		{"it was starting", containerTestClient{running: true, status: "starting", updateErr: refused}, "value of cpu", true, 1},
		{"it was stopped", containerTestClient{updateErr: refused}, "value of cpu", false, 0},
		{"the stop takes effect late", containerTestClient{running: true, stopTakes: 150 * time.Millisecond, lateStop: true, updateErr: refused},
			"value of cpu", true, 1},
		{"the stop outlasts its wait", containerTestClient{running: true, stopTakes: 800 * time.Millisecond, updateErr: refused},
			"to be stopped", true, 1},
		{"the stop failed", containerTestClient{running: true, stopErr: fmt.Errorf("busy"), updateErr: refused},
			"busy", true, 0},
		{"the stop failed while it was starting", containerTestClient{running: true, status: "starting",
			stopErr: fmt.Errorf("busy"), updateErr: refused}, "busy", true, 0},
		{"the start fails", containerTestClient{running: true, updateErr: refused, startErr: fmt.Errorf("no memory")},
			"no memory", false, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, c := ResourceContainer(), tt.client
			values := map[string]cty.Value{"name": cty.StringVal("t"), "comment": cty.StringVal("new")}
			state := &terraform.InstanceState{ID: "*1", Attributes: map[string]string{
				"id": "*1", "name": "t", "comment": "old", "running": fmt.Sprint(c.running)}}
			diff, err := staticTestDiff(r, state, values)
			if err != nil || diff == nil {
				t.Fatalf("diff %v, error %v", diff, err)
			}
			// Delete is the wait for a stop.
			timeouts := schema.ResourceTimeout{Create: schema.DefaultTimeout(time.Minute), Delete: schema.DefaultTimeout(500 * time.Millisecond)}
			if err := timeouts.DiffEncode(diff); err != nil {
				t.Fatal(err)
			}
			diff.RawConfig = staticTestConfig(r, values)
			_, diags := r.Apply(t.Context(), state, diff, &c)
			if !diags.HasError() || !strings.Contains(fmt.Sprint(diags), "value of cpu") || !strings.Contains(fmt.Sprint(diags), tt.want) {
				t.Errorf("errors: %v, want the refused update and %q", diags, tt.want)
			}
			if c.running != tt.running || c.starts != tt.starts || c.sets != 1 {
				t.Errorf("running %v after %d starts and %d updates, want %v, %d and 1", c.running, c.starts, c.sets, tt.running, tt.starts)
			}
		})
	}
}

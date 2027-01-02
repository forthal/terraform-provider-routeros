package routeros

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// removalClient has one item, and writes down what it is asked to do.
type removalClient struct {
	transport TransportType
	item      MikrotikItem
	refuse    string // a command that fails
	did       []string
}

func (c *removalClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *removalClient) GetTransport() TransportType  { return c.transport }
func (c *removalClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudRead {
		if r, ok := result.(*[]MikrotikItem); ok && c.item != nil {
			*r = []MikrotikItem{c.item}
		}
		return nil
	}
	did := map[crudMethod]string{crudUpdate: "set", crudDelete: "remove", crudConnect: "connect", crudDisconnect: "disconnect"}[method]
	var arguments []string
	for k, v := range item {
		if k != ".id" {
			arguments = append(arguments, k+"="+v)
		}
	}
	slices.Sort(arguments)
	c.did = append(c.did, strings.Join(append([]string{did, url.Path}, arguments...), " "))
	if did == c.refuse {
		return errors.New("failure: refused")
	}
	return nil
}

func TestOnlyVirtualDisk(t *testing.T) {
	r := ResourceDisk()
	for _, tt := range []struct {
		kind    string
		removed bool
	}{
		{"tmpfs", true}, {"file", true}, {"nvme-tcp", true},
		{"hardware", false}, {"partition", false}, {"raid", false}, {"crypted", false}, {"", false}, {"new-in-7.30", false},
	} {
		c := &removalClient{transport: TransportAPI, item: MikrotikItem{".id": "*1", "slot": "usb1", "type": tt.kind}}
		d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{"type": "tmpfs"})
		d.SetId("*1")
		diags := r.DeleteContext(context.Background(), d, c)
		if removed := len(c.did) == 1 && !diags.HasError(); removed != tt.removed {
			t.Errorf("destroy of a disk of the kind %q: did %q, says %v", tt.kind, c.did, diags)
		}
		c.did = nil
		if diags := r.UpdateContext(context.Background(), d, c); !tt.removed && (len(c.did) > 0 || !diags.HasError()) {
			t.Errorf("change of a disk of the kind %q: did %q, says %v", tt.kind, c.did, diags)
		}
	}
}

func TestCheckDisk(t *testing.T) {
	for _, tt := range []struct{ kind, set, on, want string }{
		{"tmpfs", "tmpfs_max_size", "", ""},
		{"tmpfs", "", "", ""},
		{"tmpfs", "ramdisk_size", "", "ramdisk_size is only for"},
		{"file", "nfs_address", "", "nfs_address is only for"},
		{"file", "file_path file_offset", "", ""},
		{"nfs", "nfs_share", "", ""},
		{"smb", "smb_address nfs_share", "", "nfs_share is only for"},
		{"tmpfs", "smb_server_user", "", "smb_server_user needs smb_sharing"},
		{"tmpfs", "smb_server_user", "smb_sharing", ""},
		{"ramdisk", "iscsi_server_port", "nvme_tcp_export", "iscsi_server_port needs iscsi_export"},
		{"ramdisk", "nvme_tcp_server_password", "nvme_tcp_export", "needs nvme_tcp_server_allow_host_name"},
		{"ramdisk", "nvme_tcp_server_password nvme_tcp_server_allow_host_name", "nvme_tcp_export", ""},
	} {
		has := func(list string) func(string) bool {
			return func(a string) bool { return slices.Contains(strings.Fields(list), a) }
		}
		err := checkDisk(tt.kind, has(tt.set), func(a string) bool { return !has(tt.set)(a) }, func(a string) bool { return !has(tt.on)(a) })
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s with %q, on: %q: %v, want %q", tt.kind, tt.set, tt.on, err, tt.want)
		}
	}
}

// Every attribute that is only for one kind of disk is in the tables, and each name there is an attribute.
func TestDiskArguments(t *testing.T) {
	s := ResourceDisk().Schema
	var known []string
	for _, table := range []map[string][]string{diskArguments, diskShares} {
		for _, attributes := range table {
			known = append(known, attributes...)
		}
	}
	for _, a := range known {
		if s[a] == nil {
			t.Errorf("%s is no attribute", a)
		}
	}
	for a := range s {
		for _, prefix := range []string{"tmpfs_", "ramdisk_", "file_", "nfs_", "smb_", "sshfs_", "iscsi_", "nvme_tcp_"} {
			if strings.HasPrefix(a, prefix) && !slices.Contains(known, a) && !strings.HasSuffix(a, "_sharing") && !strings.HasSuffix(a, "_export") {
				t.Errorf("%s belongs to no kind of disk", a)
			}
		}
	}
}

// testDisk is a disk of Terraform and of an artificial router.
type testDisk struct {
	terraformCLI
	f *fakeRouter
}

func newTestDisk(t *testing.T) testDisk {
	return testDisk{newTerraformCLI(t), testFakeRouter(t, &lifecycleRun{path: "/disk"})}
}

const diskOfTest = "routeros_disk.test"

func diskConfig(lines string) string {
	return "resource \"routeros_disk\" \"test\" {\n" + lines + "\n}\n"
}

// router changes the disk as somebody else would, and returns what it has.
func (d testDisk) router(change MikrotikItem) MikrotikItem {
	d.f.mu.Lock()
	defer d.f.mu.Unlock()
	d.f.menus["/disk"][0].set(change)
	return maps.Clone(d.f.menus["/disk"][0])
}

// hide is for the fields that RouterOS does not show.
func (d testDisk) hide(fields ...string) {
	d.f.mu.Lock()
	defer d.f.mu.Unlock()
	d.f.hides = map[string]string{}
	for _, field := range fields {
		d.f.hides[field] = "*"
	}
}

// A share can go off although it has a name: only while it stays on does RouterOS have no way back to its own name.
func TestDiskShareOff(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const disk = "  type = \"ramdisk\"\n  ramdisk_size = 4194304\n"
	for _, tt := range []struct{ share, attribute, field string }{
		{"iscsi_export", "iscsi_server_iqn", "iscsi-server-iqn"},
		{"nvme_tcp_export", "nvme_tcp_server_nqn", "nvme-tcp-server-nqn"},
	} {
		t.Run(tt.share, func(t *testing.T) {
			d := newTestDisk(t)
			on, off, name := "  "+tt.share+" = true\n", "  "+tt.share+" = false\n", "  "+tt.attribute+" = \"name-a\"\n"
			d.apply(diskConfig(disk + on + name)).does("create " + diskOfTest)
			d.planFails(diskConfig(disk+on)).refuses(diskOfTest, "cannot be removed", tt.attribute, "while "+tt.share+" is \"true\"", "Or change "+tt.share+", too")
			d.planFails(diskConfig(disk+off+name)).refuses(diskOfTest, tt.attribute+" needs "+tt.share+" = true")
			for _, without := range []string{off, ""} {
				d.apply(diskConfig(disk + without)).does("update " + diskOfTest)
				if now := d.router(nil); now[tt.field] != "name-a" || BoolFromMikrotikJSON(now[SnakeToKebab(tt.share)]) {
					t.Errorf("after %q the router has %v", without, now)
				}
				d.hide(tt.field)
				d.plan(diskConfig(disk + without)).does()
				d.hide()
				// RouterOS has the old name again, and that is no change.
				d.apply(diskConfig(disk + on)).does("update " + diskOfTest)
				d.plan(diskConfig(disk + on)).does()
				d.apply(diskConfig(disk + on + name))
			}
		})
	}
	t.Run("from iSCSI to NVMe", func(t *testing.T) {
		d := newTestDisk(t)
		d.apply(diskConfig(disk + "  iscsi_export = true\n  iscsi_server_iqn = \"name-a\"\n")).does("create " + diskOfTest)
		other := disk + "  nvme_tcp_export = true\n  nvme_tcp_server_nqn = \"name-b\"\n"
		d.apply(diskConfig(other)).does("update " + diskOfTest)
		now := d.router(nil)
		if BoolFromMikrotikJSON(now["iscsi-export"]) || !BoolFromMikrotikJSON(now["nvme-tcp-export"]) || now["iscsi-server-iqn"] != "name-a" || now["nvme-tcp-server-nqn"] != "name-b" {
			t.Errorf("the router has %v", now)
		}
		d.hide("iscsi-server-iqn")
		d.plan(diskConfig(other)).does()
	})
}

// The plan asks diskDiff. One of its attributes that only the apply knows can be null then, and is no mistake.
func TestDiskDiff(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	d := newTestDisk(t)
	d.planFails(diskConfig("  type = \"file\"")).refuses(diskOfTest, "needs file_path")
	d.planFails(diskConfig("  type = \"tmpfs\"\n  ramdisk_size = 4194304")).refuses(diskOfTest, "ramdisk_size is only for a disk with type")
	d.planFails(diskConfig("  type = \"ramdisk\"\n  iscsi_server_port = 3261")).refuses(diskOfTest, "iscsi_server_port needs iscsi_export = true")
	later := func(value string) string {
		return "  type = \"tmpfs\"\n  nfs_share = terraform_data.later.output == \"x\" ? \"/a\" : null\n}\nresource \"terraform_data\" \"later\" {\n  input = \"" + value + "\""
	}
	d.plan(diskConfig(later("x"))).does("create "+diskOfTest, "create terraform_data.later")
	d.applyFails(diskConfig(later("x"))).refuses(diskOfTest, "nfs_share is only for a disk with type")
	d.apply(diskConfig(later("y"))).does("create "+diskOfTest, "update terraform_data.later")
}

// Another file without file_size keeps its own size, and the plan says what takes data away.
func TestDiskData(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	d := newTestDisk(t)
	file := func(path, size string) string {
		if size != "" {
			size = "\n  file_size = \"" + size + "\""
		}
		return "  type = \"file\"\n  slot = \"data\"\n  file_path = \"" + path + "\"" + size
	}
	size := func(want string) {
		t.Helper()
		if now := d.router(nil)["file-size"]; now != want {
			t.Errorf("file-size is %s, want %s", now, want)
		}
	}
	const cut = "This change of a routeros_disk deletes data"
	d.apply(diskConfig(file("/a.img", "8388608"))).does("create " + diskOfTest).quiet()
	d.plan(diskConfig(file("/a.img", "4194304"))).warns(diskOfTest, cut, "from 8388608 to 4194304", "the end of /a.img")
	d.plan(diskConfig(file("a.img", "4194304"))).warns(diskOfTest, cut)
	d.plan(diskConfig(file("/a.img", "9437184"))).does("update " + diskOfTest).quiet()
	d.plan(diskConfig(file("/a.img", ""))).does().quiet()
	d.apply(diskConfig(file("/b.img", ""))).does("update " + diskOfTest).quiet()
	size("auto")
	d.router(MikrotikItem{"file-size": "8388608"})
	d.plan(diskConfig(file("/b.img", ""))).does().quiet()
	d.plan(diskConfig(file("/b.img", "4194304"))).warns(diskOfTest, cut)
	d.apply(diskConfig(file("/c.img", "4194304"))).does("update " + diskOfTest).omits(cut)
	size("4194304")
	d.plan(diskConfig(file("/c.img", "4194304")), tfexec.Destroy(true)).does("delete " + diskOfTest).quiet()
	const lost = "this routeros_disk deletes its data"
	d.apply(diskConfig("  type = \"tmpfs\"\n  slot = \"data\"")).does("delete "+diskOfTest, "create "+diskOfTest).quiet()
	d.apply(diskConfig("  type = \"ramdisk\"\n  slot = \"data\"\n  ramdisk_size = 4194304")).warns(diskOfTest, "Replacing "+lost, "The disk data is in the memory")
	d.plan(diskConfig("  type = \"ramdisk\"\n  slot = \"data\"\n  ramdisk_size = 4194304"), tfexec.Destroy(true)).warns(diskOfTest, "Destroying "+lost)
}

// testDiskSteps changes one disk from the first lines to the next ones.
func testDiskSteps(t *testing.T, lines []string, checks []resource.TestCheckFunc) {
	t.Helper()
	var steps []resource.TestStep
	for i := range lines {
		steps = append(steps, resource.TestStep{
			Config: providerConfig + "\nresource \"routeros_disk\" \"test\" {\n" + lines[i] + "\n}\n",
			Check:  checks[i],
		})
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testWithUsed(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/disk", "routeros_disk"),
				Steps:                    steps,
			})
		})
	}
}

// RouterOS refuses a disk of the type file without a path, so the common test cannot remove it.
func TestAccDiskFilePath(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { testAccPreCheck(t); testSetTransportEnv(t, testNames[0]) },
			ProtoV5ProviderFactories: testAccProviderFactories,
			Steps: []resource.TestStep{{
				Config:      providerConfig + "\nresource \"routeros_disk\" \"test\" {\n  type = \"file\"\n}\n",
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`needs file_path`),
			}},
		})
	})
	line := func(path string) string {
		return fmt.Sprintf("  type = \"file\"\n  file_path = %q\n  file_size = \"4194304\"", path)
	}
	check := func(path string) resource.TestCheckFunc {
		return testCheckRouterItemAttr("routeros_disk.test", "/disk", "file-path", path)
	}
	testDiskSteps(t, []string{line("lifecycle-1.img"), line("/lifecycle-2.img")},
		[]resource.TestCheckFunc{check("/lifecycle-1.img"), check("/lifecycle-2.img")})
}

// A disk that goes to a larger file without a file_size leaves that file whole. RouterOS alone cuts it to the size of the
// file before.
func TestAccDiskLargerFile(t *testing.T) {
	line := func(path, size string) string {
		return fmt.Sprintf("  type = \"file\"\n  file_path = %q\n%s", path, size)
	}
	check := func(path, size string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			testCheckRouterItemAttr("routeros_disk.test", "/disk", "file-path", path),
			testCheckRouterItemAttr("routeros_disk.test", "/disk", "file-size", size),
		)
	}
	testDiskSteps(t, []string{
		line("/lifecycle-large.img", `  file_size = "8388608"`), line("/lifecycle-small.img", `  file_size = "4194304"`), line("/lifecycle-large.img", ""),
	}, []resource.TestCheckFunc{
		check("/lifecycle-large.img", "8388608"), check("/lifecycle-small.img", "4194304"), check("/lifecycle-large.img", "8388608"),
	})
}

// A share goes off together with its name, and to the other kind. RouterOS keeps the name.
func TestAccDiskShareOff(t *testing.T) {
	line := func(more string) string { return "  type = \"ramdisk\"\n  ramdisk_size = 4194304\n" + more }
	const iqn, nqn = "iqn.2000-02.com.mikrotik:t065", "nqn.2000-02.com.mikrotik:t065"
	check := func(iscsi, iqn, nvme, nqn string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			testCheckRouterItemAttr("routeros_disk.test", "/disk", "iscsi-export", iscsi),
			testCheckRouterItemAttr("routeros_disk.test", "/disk", "iscsi-server-iqn", iqn),
			testCheckRouterItemAttr("routeros_disk.test", "/disk", "nvme-tcp-export", nvme),
			testCheckRouterItemAttr("routeros_disk.test", "/disk", "nvme-tcp-server-nqn", nqn),
		)
	}
	testDiskSteps(t, []string{
		line("  iscsi_export = true\n  iscsi_server_iqn = \"" + iqn + "\""),
		line("  iscsi_export = false"),
		line("  iscsi_export = true"),
		line("  nvme_tcp_export = true\n  nvme_tcp_server_nqn = \"" + nqn + "\""),
		line(""),
		line("  nvme_tcp_export = true"),
	}, []resource.TestCheckFunc{
		check("true", iqn, "false", ""),
		check("false", "", "false", ""),
		check("true", iqn, "false", ""),
		check("false", "", "true", nqn),
		check("false", "", "false", ""),
		check("false", "", "true", nqn),
	})
}

// RouterOS refuses two disks with one host name and different passwords, and 7.26 two with one NQN, so the common
// test, which has two disks, keeps them.
func TestAccDiskNvmeTcpServer(t *testing.T) {
	line := func(host, nqn, password string) string {
		return fmt.Sprintf(`  type                            = "ramdisk"
  ramdisk_size                    = 4194304
  nvme_tcp_export                 = true
  nvme_tcp_server_allow_host_name = %q
  nvme_tcp_server_nqn             = %q
  nvme_tcp_server_password        = %q`, host, nqn, password)
	}
	check := func(host, nqn, password string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			testCheckRouterItemAttr("routeros_disk.test", "/disk", "nvme-tcp-server-allow-host-name", host),
			testCheckRouterItemAttr("routeros_disk.test", "/disk", "nvme-tcp-server-nqn", nqn),
			testCheckRouterItemAttr("routeros_disk.test", "/disk", "nvme-tcp-server-password", password),
		)
	}
	const nqn = "nqn.2000-02.com.mikrotik:"
	testDiskSteps(t, []string{line("host-a", nqn+"a", "lifecycle-one"), line("host-b", nqn+"b", "lifecycle-two")},
		[]resource.TestCheckFunc{check("host-a", nqn+"a", "lifecycle-one"), check("host-b", nqn+"b", "lifecycle-two")})
}

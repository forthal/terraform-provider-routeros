package routeros

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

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
		err := checkDisk(tt.kind, has(tt.set), func(a string) bool { return !has(tt.on)(a) })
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

// testDiskSteps changes one disk from the first lines to the second ones.
func testDiskSteps(t *testing.T, lines [2]string, checks [2]resource.TestCheckFunc) {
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
	testDiskSteps(t, [2]string{line("lifecycle-1.img"), line("/lifecycle-2.img")},
		[2]resource.TestCheckFunc{check("/lifecycle-1.img"), check("/lifecycle-2.img")})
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
	testDiskSteps(t, [2]string{line("host-a", nqn+"a", "lifecycle-one"), line("host-b", nqn+"b", "lifecycle-two")},
		[2]resource.TestCheckFunc{check("host-a", nqn+"a", "lifecycle-one"), check("host-b", nqn+"b", "lifecycle-two")})
}

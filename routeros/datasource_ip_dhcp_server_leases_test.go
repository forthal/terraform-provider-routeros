package routeros

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Two leases, of which the filter takes one.
func TestAccDatasourceIpDhcpServerLeasesTest_basic(t *testing.T) {
	const address = "data.routeros_ip_dhcp_server_leases.test"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/dhcp-server/lease", "routeros_ip_dhcp_server_lease"),
				Steps: []resource.TestStep{
					{
						Config: providerConfig + `
resource "routeros_ip_dhcp_server_lease" "a" {
  address     = "192.0.2.44"
  mac_address = "02:00:00:00:44:01"
  comment     = "t044"
}
resource "routeros_ip_dhcp_server_lease" "b" {
  address     = "192.0.2.45"
  mac_address = "02:00:00:00:44:02"
  comment     = "t044"
  routes      = ["198.51.100.0/24 192.0.2.1", "203.0.113.0/24 192.0.2.1"]
}
data "routeros_ip_dhcp_server_leases" "test" {
  filter = {
    comment = "t044"
    address = "192.0.2.45"
  }
  depends_on = [routeros_ip_dhcp_server_lease.a, routeros_ip_dhcp_server_lease.b]
}
`,
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(address, "data.#", "1"),
							resource.TestCheckResourceAttrPair(address, "data.0.id", "routeros_ip_dhcp_server_lease.b", "id"),
							resource.TestCheckResourceAttr(address, "data.0.address", "192.0.2.45"),
							resource.TestCheckResourceAttr(address, "data.0.mac_address", "02:00:00:00:44:02"),
							resource.TestCheckResourceAttr(address, "data.0.comment", "t044"),
							resource.TestCheckResourceAttr(address, "data.0.disabled", "false"),
							resource.TestCheckResourceAttr(address, "data.0.routes.#", "2"),
							resource.TestCheckTypeSetElemAttr(address, "data.0.routes.*", "198.51.100.0/24 192.0.2.1"),
							resource.TestCheckTypeSetElemAttr(address, "data.0.routes.*", "203.0.113.0/24 192.0.2.1"),
							resource.TestCheckResourceAttr(address, "data.0.dynamic", "false"),
						),
					},
				},
			})
		})
	}
}

// The data source knows everything that the resource of a lease has, so none
// of it gives a warning about an unknown field.
func TestDatasourceIpDhcpServerLeasesFields(t *testing.T) {
	item, want := MikrotikItem{".id": "*1"}, map[string]any{"id": "*1"}
	list := DatasourceIpDhcpServerLeases().Schema["data"].Elem.(*schema.Resource).Schema
	for name, attr := range ResourceDhcpServerLease().Schema {
		if reMetadataFields.MatchString(name) {
			continue
		}
		item[SnakeToKebab(name)] = "true"
		// These three are older than this test; another type would break configurations.
		differs := name == "address_lists" || name == "dhcp_option" || name == "radius"
		if s := list[name]; s != nil && differs != (s.Type != attr.Type) {
			t.Errorf("%s is a %v, and a %v in the resource", name, s.Type, attr.Type)
		}
		switch s := list[name]; {
		case name == "reconfigure_key":
			if s != nil {
				t.Errorf("%s is a secret, and a computed list shows it", name)
			}
		case s == nil:
			t.Errorf("no attribute %s", name)
		case attr.Type == schema.TypeBool || s.Type == schema.TypeBool:
			want[name] = true
		case s.Type == schema.TypeSet:
			item[SnakeToKebab(name)] = "b,a"
			want[name] = []any{"a", "b"}
		default:
			want[name] = "true"
		}
	}
	s := DatasourceIpDhcpServerLeases().Schema
	d := schema.TestResourceDataRaw(t, s, nil)
	if diags := MikrotikResourceDataToTerraformDatasource(&[]MikrotikItem{item}, "data", s, d); len(diags) > 0 {
		t.Errorf("a lease with every field: %v", diags)
	}
	got, _ := d.Get("data").([]any)[0].(map[string]any)
	for name, v := range got {
		if set, ok := v.(*schema.Set); ok {
			got[name] = set.List()
			slices.SortFunc(got[name].([]any), func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

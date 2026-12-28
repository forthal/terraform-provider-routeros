package routeros

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Terraform finds the item of an import block by each kind of ID that the documentation has. It plans no change where the
// configuration has every value of the router.
func TestAccImportBlock(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("asks a router")
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			for _, tt := range []struct{ address, config, id string }{
				{"routeros_ip_pool.test", `resource "routeros_ip_pool" "test" {
  name   = "import-block"
  ranges = ["192.0.2.10-192.0.2.20"]
}`, "name=import-block"},
				{"routeros_ip_firewall_addr_list.test", `resource "routeros_ip_firewall_addr_list" "test" {
  list    = "import-block"
  address = "192.0.2.1"
  comment = "import-block"
}`, "comment=import-block"},
				{"routeros_ip_firewall_addr_list.test", `resource "routeros_ip_firewall_addr_list" "test" {
  list    = "import-block"
  address = "192.0.2.1"
}`, ""}, // the ID of RouterOS
				{"routeros_ip_upnp.test", `resource "routeros_ip_upnp" "test" {
  enabled                          = false
  allow_disable_external_interface = false
  show_dummy_rule                  = true
}`, "."},
			} {
				t.Run(tt.address+" "+tt.id, func(t *testing.T) {
					testSetTransportEnv(t, name)
					config := providerConfig + "\n" + tt.config
					resource.Test(t, resource.TestCase{
						PreCheck:                 func() { testAccPreCheck(t); testSetTransportEnv(t, name) },
						ProtoV5ProviderFactories: testAccProviderFactories,
						Steps: []resource.TestStep{
							{Config: config},
							{
								Config: config, ResourceName: tt.address, ImportState: true, ImportStateKind: resource.ImportBlockWithID,
								ImportStateIdFunc: func(s *terraform.State) (string, error) {
									if tt.id != "" {
										return tt.id, nil
									}
									return s.RootModule().Resources[tt.address].Primary.ID, nil
								},
							},
						},
					})
				})
			}
		})
	}
}

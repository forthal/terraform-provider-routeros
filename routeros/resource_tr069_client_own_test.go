package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The common test never turns the client on, as a server takes over the router. Here nothing answers at the address.
func TestAccTr069ClientOn(t *testing.T) {
	step := func(line, want string) resource.TestStep {
		return resource.TestStep{
			Config: fmt.Sprintf(`%s
resource "routeros_tr069_client" "test" {
  acs_url                     = "http://127.0.0.1:9/lifecycle"
  connection_request_username = "lifecycle"
  connection_request_password = "lifecycle-Test-1"
  %s
}
`, providerConfig, line),
			Check: testCheckMenuValue("/tr069-client", "enabled", want),
		}
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testWithUsed(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testRequireTestRouter(t)
					testSetTransportEnv(t, name)
					testRestoreItem(t, "/tr069-client", nil, "acs-url", "connection-request-password", "connection-request-username", "enabled")
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps:                    []resource.TestStep{step("enabled = true", "yes"), step("", "no")},
			})
		})
	}
}

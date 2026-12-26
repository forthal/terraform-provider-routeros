package routeros

import (
	"os"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testDhcpServerOptionRawValue checks what RouterOS makes of s'10.10.10.22': the text in
// hexadecimal. The tests without a router have nobody who computes it.
func testDhcpServerOptionRawValue(s *terraform.State) error {
	if os.Getenv(resource.EnvTfAcc) == "" {
		return nil
	}
	return resource.TestCheckResourceAttr("routeros_ip_dhcp_server_option.test", "raw_value", "31302e31302e31302e3232")(s)
}

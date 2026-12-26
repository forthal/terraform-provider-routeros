package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestValidateSocksRate(t *testing.T) {
	for v, ok := range map[string]bool{
		"64000": true, "64k": true, "64k/32k": true, "64k/64k 128k/128k": true, "64k/64k 0/0": true, "": true,
		"0": false, "0/64k": false, "64k/0": false, "0/64k 128k/128k": false, "0/0": false, "0k": false, "0k/0": false,
	} {
		_, errs := validateSocksRate(v, "rate_limit")
		if (len(errs) == 0) != ok {
			t.Errorf("%q: %v, want valid %v", v, errs, ok)
		} else if !ok && !strings.Contains(errs[0].Error(), "leave rate_limit out") {
			t.Errorf("%q: %v", v, errs[0])
		}
	}
}

// One rate is for both directions, for a new user and after two that differ. RouterOS shows
// it in another form, which is no change.
func TestAccIpSocksUsersRateLimit(t *testing.T) {
	config := func(rate string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_ip_socks_users" "test" {
  name       = "t068-rate"
  password   = "t068-Test-1"
  disabled   = true
  rate_limit = %q
}
`, rate)
	}
	onRouter := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			item, err := testReadItem("/ip/socks/users", []string{"name=t068-rate"})
			if err == nil && item["rate-limit"] != want {
				err = fmt.Errorf("rate-limit is %q, want %q", item["rate-limit"], want)
			}
			return err
		}
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/socks/users", "routeros_ip_socks_users"),
				Steps: []resource.TestStep{ // the plan after each is empty
					{Config: config("64000"), Check: onRouter("64k/64k")},
					{Config: config("64k/32000"), Check: onRouter("64k/32k")},
					{Config: config("64k"), Check: onRouter("64k/64k")},
				},
			})
		})
	}
}

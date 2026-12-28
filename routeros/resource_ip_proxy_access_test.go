package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The first rule that matches decides, so a rule that refuses the rest has to come last, also when it was made first.
// The rules are off: a real router can have clients.
func TestAccIpProxyRulesOrder(t *testing.T) {
	for _, menu := range []string{"access", "cache", "direct"} {
		config := func(sequence ...string) string {
			for i, name := range sequence {
				sequence[i] = fmt.Sprintf("routeros_ip_proxy_%s.%s.id", menu, name)
			}
			return providerConfig + fmt.Sprintf(`
resource "routeros_ip_proxy_%[1]s" "rest" {
  action   = "deny"
  comment  = "t-move-rest"
  disabled = true
}

resource "routeros_ip_proxy_%[1]s" "lan" {
  action      = "allow"
  comment     = "t-move-lan"
  disabled    = true
  src_address = "192.0.2.0/24"

  depends_on = [routeros_ip_proxy_%[1]s.rest]
}

resource "routeros_move_items" "test" {
  resource_path = "/ip/proxy/%[1]s"
  sequence      = [%[2]s]
}
`, menu, strings.Join(sequence, ", "))
		}
		for _, name := range testNames {
			t.Run(menu+" "+name, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy("/ip/proxy/"+menu, "routeros_ip_proxy_"+menu),
					Steps: []resource.TestStep{
						{Config: config("lan", "rest"), Check: testMoveItemsOrder("/ip/proxy/"+menu, "t-move-lan", "t-move-rest")},
						{Config: config("rest", "lan"), Check: testMoveItemsOrder("/ip/proxy/"+menu, "t-move-rest", "t-move-lan")},
					},
				})
			})
		}
	}
}

// RouterOS takes the port 0 for a rule without a port, which matches every request.
func TestProxyPort(t *testing.T) {
	for v, ok := range map[string]bool{
		"80": true, "80,8000-8999": true, "!443": true, "10": true,
		"0": false, "!0": false, "80,0": false, "": false, "80,": false,
	} {
		if _, errs := validateProxyPort(v, "dst_port"); (len(errs) == 0) != ok {
			t.Errorf("validateProxyPort(%q): %v, want it taken: %v", v, errs, ok)
		}
	}
}

// RouterOS takes the port 0 of a rule, and reports none (unreportedValues). validateProxyPort refuses it in a
// configuration; TestAccUnsettableFields writes it to a router.
func TestProxyPortNotReported(t *testing.T) {
	for _, r := range []*schema.Resource{ResourceIpProxyAccess(), ResourceIpProxyCache(), ResourceIpProxyDirect()} {
		path := r.Schema[MetaResourcePath].Default.(string)
		for value, want := range map[string]string{"0": "0", "80": ""} {
			d := r.TestResourceData()
			if err := d.Set("dst_port", value); err != nil {
				t.Fatal(err)
			}
			if diags := clearUnsetFields(r.Schema, d, map[string]struct{}{}); diags.HasError() {
				t.Fatal(diags)
			}
			if got := d.Get("dst_port"); got != want {
				t.Errorf("%s: dst_port %s is %q after a read without it, want %q", path, value, got, want)
			}
		}
	}
}

func TestValidateProxyMethod(t *testing.T) {
	for v, ok := range map[string]bool{
		"GET": true, "CONNECT": true, "GET,HEAD": true, "!GET,HEAD": true, "!TRACE": true,
		"get": false, "GE": false, "GET, HEAD": false, "GET,": false, "!": false, "": false, "GET,!HEAD": false, "PATCH": false,
	} {
		if _, errs := validateProxyMethod(v, "method"); (len(errs) == 0) != ok {
			t.Errorf("validateProxyMethod(%q): %v, want it taken: %v", v, errs, ok)
		}
	}
	for _, r := range []*schema.Resource{ResourceIpProxyAccess(), ResourceIpProxyCache(), ResourceIpProxyDirect()} {
		if _, errs := r.Schema["method"].ValidateFunc("GE", "method"); len(errs) == 0 {
			t.Errorf("%s takes the method GE", r.Schema[MetaResourcePath].Default)
		}
	}
}

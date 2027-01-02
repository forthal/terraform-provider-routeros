package routeros

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// planWithout checks that a plan, which has the state from before, too, has none of the secrets.
type planWithout []string

func (secrets planWithout) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	plan := *req.Plan
	plan.Config, plan.Variables = nil, nil // These are the configuration, whose default has the secret in this test.
	b, err := json.Marshal(plan)
	if err != nil {
		resp.Error = err
		return
	}
	for _, secret := range secrets {
		if strings.Contains(string(b), secret) {
			resp.Error = errors.New("the plan has a secret")
		}
	}
}

// A write-only secret reaches the router, is sent again only with another version, and is cleared with its lines.
func TestAccWriteOnlySecret(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	const menu, name, one, two, other = "/ppp/secret", "write-only", "Not-for-login-1", "Not-for-login-2", "Not-for-login-3"
	const test = "routeros_ppp_secret.test"
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			config := func(secret, lines string) string {
				return providerConfig + fmt.Sprintf(`
variable "secret" {
  type      = string
  sensitive = true
  ephemeral = true
  default   = %q
}
resource "routeros_ppp_secret" "test" {
  name = %q
  %s
}
`, secret, name, lines)
			}
			twin := func(version string) string {
				return "password_wo = var.secret\n  password_wo_version = " + version
			}
			onRouter := func(want string) resource.TestCheckFunc {
				return func(*terraform.State) error {
					got, err := testReadItem(menu, []string{"name=" + name})
					if err == nil && got["password"] != want {
						err = fmt.Errorf("the password on the router is %q, want %q", got["password"], want)
					}
					return err
				}
			}
			byHand := func() {
				c, close, err := testRouterClient()
				if err != nil {
					t.Fatal(err)
				}
				defer close()
				item, err := testReadItem(menu, []string{"name=" + name})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := UpdateItem(&ItemId{Id, item[".id"]}, menu, MikrotikItem{"password": other}, c); err != nil {
					t.Fatal(err)
				}
			}
			checks := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
				return resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(test, action), planWithout{one, two, other}},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), planWithout{one, two, other}},
				}
			}
			noSecret := resource.ComposeTestCheckFunc(resource.TestCheckNoResourceAttr(test, "password"), resource.TestCheckNoResourceAttr(test, "password_wo"))
			version := func(want string) resource.TestCheckFunc {
				return resource.TestCheckResourceAttr(test, "password_wo_version", want)
			}
			testWithUsed(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
				Steps: []resource.TestStep{
					{Config: config(one, twin("1")), ConfigPlanChecks: checks(plancheck.ResourceActionCreate),
						Check: resource.ComposeTestCheckFunc(onRouter(one), noSecret, version("1"))},
					// Another secret with the same version is not sent, also with a change of something else.
					{Config: config(two, twin("1")+"\n  comment = \"b\""), ConfigPlanChecks: checks(plancheck.ResourceActionUpdate),
						Check: resource.ComposeTestCheckFunc(onRouter(one), noSecret)},
					// Nobody sees that somebody has changed it.
					{PreConfig: byHand, Config: config(two, twin("1")+"\n  comment = \"b\""), ConfigPlanChecks: checks(plancheck.ResourceActionNoop),
						Check: resource.ComposeTestCheckFunc(onRouter(other), noSecret)},
					{Config: config(two, twin("2")+"\n  comment = \"b\""), ConfigPlanChecks: checks(plancheck.ResourceActionUpdate),
						Check: resource.ComposeTestCheckFunc(onRouter(two), noSecret, version("2"))},
					{Config: config(two, "comment = \"b\""), ConfigPlanChecks: checks(plancheck.ResourceActionUpdate),
						Check: resource.ComposeTestCheckFunc(onRouter(""), noSecret, resource.TestCheckNoResourceAttr(test, "password_wo_version"))},
					// From password to its twin.
					{Config: config(two, "password = \""+other+"\""), Check: onRouter(other)},
					{Config: config(one, twin("1")), Check: resource.ComposeTestCheckFunc(onRouter(one), noSecret, version("1")),
						ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), planWithout{one, two, other}}}},
				},
			})
		})
	}
}

// writeOnlyOnRouter is a resource and two ways to write it, next to the twins of its secrets.
type writeOnlyOnRouter struct {
	name, resource, menu string
	config               string   // of other resources
	first, second        string   // the other lines, before and after the change
	secrets              []string // with the field of the router, such as "password password", and two values where RouterOS takes no other text
}

// The twins of the resources whose test is older than testLifecycle, which has the same steps for the others
// (writeOnlySteps): what RouterOS makes of an update without the secret that is there.
func TestAccWriteOnlySecretsOfOlderTests(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	const bridge = "resource \"routeros_interface_bridge\" \"test\" {\n  name = \"write-only-bridge\"\n}\n"
	const client = "name = \"write-only\"\n connect_to = \"192.0.2.1\"\n disabled = true\n"
	const ospf = "resource \"routeros_routing_ospf_instance\" \"test\" {\n  name = \"write-only\"\n}\n" +
		"resource \"routeros_routing_ospf_area\" \"test\" {\n  name = \"write-only\"\n  instance = routeros_routing_ospf_instance.test.name\n}\n"
	const bgp = "resource \"routeros_routing_bgp_instance\" \"test\" {\n  as = \"65550\"\n  name = \"write-only\"\n}\n"
	const peer = "resource \"routeros_ip_ipsec_peer\" \"test\" {\n  name = \"write-only\"\n  address = \"192.0.2.1/32\"\n  disabled = true\n}\n"
	const vrrp = "name = \"write-only\"\n interface = routeros_interface_bridge.test.name\n version = 2\n authentication = \"simple\"\n "
	const tunnel = "name = \"write-only\"\n remote_address = \"192.0.2.1\"\n allow_fast_path = false\n disabled = true\n "
	const profile = "name = \"write-only\"\n authentication_types = [\"wpa-psk\", \"wpa2-psk\"]\n management_protection = \"allowed\"\n "
	wep := "static_sta_private_algo = \"40bit-wep\"\n"
	for i := range 4 {
		wep += fmt.Sprintf(" static_algo_%d = \"40bit-wep\"\n", i)
	}
	testWriteOnlyOnRouter(t, []writeOnlyOnRouter{
		{"user", "routeros_system_user", "/user", "", `name = "write-only"
  group = "read"`, `name = "write-only"
  group = "write"
  comment = "b"`, []string{"password"}}, // RouterOS never shows it.
		{"identity", "routeros_ip_ipsec_identity", "/ip/ipsec/identity", peer, `peer = routeros_ip_ipsec_peer.test.name`, `peer = routeros_ip_ipsec_peer.test.name
  generate_policy = "port-strict"
  comment = "b"`, []string{"secret secret"}},
		{"identity with a user", "routeros_ip_ipsec_identity", "/ip/ipsec/identity", peer, `peer = routeros_ip_ipsec_peer.test.name
  auth_method = "pre-shared-key-xauth"
  username = "a"`, `peer = routeros_ip_ipsec_peer.test.name
  auth_method = "pre-shared-key-xauth"
  username = "b"`, []string{"password password", "secret secret"}},
		{"pppoe", "routeros_interface_pppoe_client", "/interface/pppoe-client", bridge, `name = "write-only"
  interface = [routeros_interface_bridge.test.name]
  disabled = true
  user = "a"`, `name = "write-only"
  interface = [routeros_interface_bridge.test.name]
  disabled = true
  user = "b"`, []string{"password password"}},
		{"l2tp", "routeros_interface_l2tp_client", "/interface/l2tp-client", "", client + "use_ipsec = true\n user = \"a\"", client + "use_ipsec = true\n user = \"b\"",
			[]string{"ipsec_secret ipsec-secret", "password password"}},
		{"ovpn", "routeros_interface_ovpn_client", "/interface/ovpn-client", "", client + "user = \"a\"", client + "user = \"b\"", []string{"password password"}},
		{"hotspot user", "routeros_ip_hotspot_user", "/ip/hotspot/user", "", `name = "write-only"`, `name = "write-only"
  comment = "b"`, []string{"password password"}},
		{"hotspot profile", "routeros_ip_hotspot_profile", "/ip/hotspot/profile", "", `name = "write-only"
  login_by = ["mac"]`, `name = "write-only"
  login_by = ["mac", "https"]`, []string{"mac_auth_password mac-auth-password"}},
		{"community", "routeros_snmp_community", "/snmp/community", "", `addresses = ["192.0.2.1/32"]
  disabled = true
  security = "private"`, `addresses = ["192.0.2.2/32"]
  disabled = true
  security = "private"`, []string{"authentication_password authentication-password", "encryption_password encryption-password", "name name"}},
		{"e-mail", "routeros_tool_email", "/tool/e-mail", "", `user = "a"`, `user = "b"`, []string{"password password"}},
		{"bgp", "routeros_routing_bgp_connection", "/routing/bgp/connection", bgp, `name = "write-only"
  instance = routeros_routing_bgp_instance.test.name
  as = "65550"
  disabled = true
  local {
    role = "ebgp"
  }
  remote {
    address = "192.0.2.1"
    as = "65551"
  }`, `name = "write-only"
  instance = routeros_routing_bgp_instance.test.name
  as = "65550"
  disabled = true
  comment = "b"
  local {
    role = "ebgp"
  }
  remote {
    address = "192.0.2.1"
    as = "65551"
  }`, []string{"tcp_md5_key tcp-md5-key"}},
		{"ospf", "routeros_routing_ospf_interface_template", "/routing/ospf/interface-template", ospf, `area = routeros_routing_ospf_area.test.name
  disabled = true
  auth = "md5"
  auth_id = 1`, `area = routeros_routing_ospf_area.test.name
  disabled = true
  auth = "sha256"
  auth_id = 1`, []string{"auth_key auth-key"}},
		{"vrrp", "routeros_interface_vrrp", "/interface/vrrp", bridge, vrrp + "priority = 50", vrrp + "priority = 60", []string{"password password first-1 second-2"}},
		{"vrrp, second name", "routeros_vrrp", "/interface/vrrp", bridge, vrrp + "priority = 50", vrrp + "priority = 60", []string{"password password first-1 second-2"}},
		{"gre, second name", "routeros_gre", "/interface/gre", "", tunnel + "comment = \"a\"", tunnel + "comment = \"b\"", []string{"ipsec_secret ipsec-secret"}},
		{"ipip, second name", "routeros_ipip", "/interface/ipip", "", tunnel + "comment = \"a\"", tunnel + "comment = \"b\"", []string{"ipsec_secret ipsec-secret"}},
		{"user manager router", "routeros_user_manager_router", "/user-manager/router", "", `name = "write-only"
  address = "192.0.2.1"`, `name = "write-only"
  address = "192.0.2.2"`, []string{"shared_secret shared-secret"}},
		{"user manager user", "routeros_user_manager_user", "/user-manager/user", "", `name = "write-only"`, `name = "write-only"
  comment = "b"`, []string{"otp_secret otp-secret JBSWY3DPEHPK3PXP GEZDGNBVGY3TQOJQ", "password password"}},
		{"capsman access list", "routeros_capsman_access_list", "/caps-man/access-list", "", `comment = "write-only"
  mac_address = "02:00:00:00:00:01"`, `comment = "write-only"
  mac_address = "02:00:00:00:00:02"`, []string{"private_passphrase private-passphrase"}},
		{"capsman security", "routeros_capsman_security", "/caps-man/security", "", `name = "write-only"
  authentication_types = ["wpa2-psk"]`, `name = "write-only"
  authentication_types = ["wpa-psk", "wpa2-psk"]`, []string{"passphrase passphrase"}},
		{"multi passphrase", "routeros_wifi_security_multi_passphrase", "/interface/wifi/security/multi-passphrase", "", `group = "write-only"`, `group = "write-only"
  comment = "b"`, []string{"passphrase passphrase"}},
		{"wireless profile", "routeros_interface_wireless_security_profiles", "/interface/wireless/security-profiles", "", profile + "mode = \"dynamic-keys\"\n group_key_update = \"6m\"",
			profile + "mode = \"dynamic-keys\"\n group_key_update = \"7m\"", []string{"management_protection_key management-protection-key",
				"mschapv2_password mschapv2-password", "wpa2_pre_shared_key wpa2-pre-shared-key", "wpa_pre_shared_key wpa-pre-shared-key"}},
		{"wireless profile, static keys", "routeros_interface_wireless_security_profiles", "/interface/wireless/security-profiles", "", profile + "mode = \"static-keys-optional\"\n" + wep,
			profile + "mode = \"static-keys-required\"\n" + wep, []string{"static_key_0 static-key-0 1000000001 2000000001", "static_key_1 static-key-1 1000000002 2000000002",
				"static_key_2 static-key-2 1000000003 2000000003", "static_key_3 static-key-3 1000000004 2000000004",
				"static_sta_private_key static-sta-private-key 1000000005 2000000005"}},
		{"wireless access list", "routeros_interface_wireless_access_list", "/interface/wireless/access-list", "", `mac_address = "02:00:00:00:00:01"
  private_algo = "40bit-wep"`, `mac_address = "02:00:00:00:00:02"
  private_algo = "40bit-wep"`, []string{"management_protection_key management-protection-key", "private_key private-key 1000000001 2000000001",
			"private_pre_shared_key private-pre-shared-key"}},
	})
}

// The password of the registry needs a router that can run containers.
func TestAccContainerConfigTest_writeOnly(t *testing.T) {
	testRequireDeviceMode(t, "container")
	t.Setenv("ROS_STRICT_SCHEMA", "") // As in TestAccContainerConfigTest_directories.
	testWriteOnlyOnRouter(t, []writeOnlyOnRouter{
		{"container registry", "routeros_container_config", "/container/config", "", `registry_url = "https://192.0.2.1"`, `registry_url = "https://192.0.2.2"`,
			[]string{"password password"}},
	})
}

func testWriteOnlyOnRouter(t *testing.T, cases []writeOnlyOnRouter) {
	t.Helper()
	for _, tt := range cases {
		for _, transport := range testNames {
			t.Run(tt.name+"/"+transport, func(t *testing.T) {
				testSetTransportEnv(t, transport)
				settings := writeOnlySettings[tt.menu] != nil
				if settings {
					testRestoreItem(t, tt.menu, nil, "password", map[string]string{"/tool/e-mail": "user", "/container/config": "registry-url"}[tt.menu])
				}
				address := tt.resource + ".test"
				attributes, fields := []string{}, []string{}
				values, all := [2][]string{}, planWithout{}
				for i, secret := range tt.secrets {
					words := append(strings.Fields(secret), "", "", "")
					attributes, fields = append(attributes, words[0]), append(fields, words[1])
					if words[2] == "" {
						words[2], words[3] = fmt.Sprintf("First-Secret-1-%d", i), fmt.Sprintf("Second-Secret-2-%d", i)
					}
					values[0], values[1] = append(values[0], words[2]), append(values[1], words[3])
					all = append(all, words[2], words[3])
				}
				step := func(secrets, onRouter []string, others string, version int, action plancheck.ResourceActionType) resource.TestStep {
					var twins strings.Builder
					checks := []resource.TestCheckFunc{}
					for i, name := range attributes {
						fmt.Fprintf(&twins, "  %[1]s_wo = var.secrets[%[2]d]\n  %[1]s_wo_version = %[3]d\n", name, i, version)
						checks = append(checks, resource.TestCheckNoResourceAttr(address, name), resource.TestCheckNoResourceAttr(address, name+"_wo"),
							resource.TestCheckResourceAttr(address, name+"_wo_version", fmt.Sprint(version)))
					}
					checks = append(checks, func(s *terraform.State) error {
						c, closeClient, err := testRouterClient()
						if err != nil {
							return err
						}
						defer closeClient()
						var id *ItemId
						if !settings {
							id = &ItemId{Id, s.RootModule().Resources[address].Primary.ID}
						}
						items, err := ReadItems(id, tt.menu, c)
						if err != nil || len(*items) != 1 {
							return fmt.Errorf("%s: %v", tt.menu, err)
						}
						for i, field := range fields {
							if got := (*items)[0][field]; field != "" && got != onRouter[i] {
								err = errors.Join(err, fmt.Errorf("%s on the router is %q, want %q", field, got, onRouter[i]))
							}
						}
						return err
					})
					return resource.TestStep{
						Config: fmt.Sprintf("%s\nvariable \"secrets\" {\n  type      = list(string)\n  sensitive = true\n  ephemeral = true\n  default   = %s\n}\n%s\nresource %q \"test\" {\n  %s\n%s}\n",
							providerConfig, hclValue(secrets), tt.config, tt.resource, others, twins.String()),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action), all},
							PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), all},
						},
						Check: resource.ComposeTestCheckFunc(checks...),
					}
				}
				testWithUsed(t, resource.TestCase{
					ProtoV5ProviderFactories: testAccProviderFactories,
					TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
					Steps: []resource.TestStep{
						step(values[0], values[0], tt.first, 1, plancheck.ResourceActionCreate),
						step(values[1], values[0], tt.second, 1, plancheck.ResourceActionUpdate),
						step(values[1], values[1], tt.second, 2, plancheck.ResourceActionUpdate),
					},
				})
			})
		}
	}
}

package routeros

import (
	"cmp"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const upnp = "routeros_ip_upnp.test"

// upnpConfig is /ip/upnp with these arguments.
func upnpConfig(args string) string {
	return providerConfig + "resource \"routeros_ip_upnp\" \"test\" {\n" + args + "\n}\n"
}

func planIs(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(upnp, action)}}
}

// What the plan shows of an attribute that the configuration does not have:
// show_dummy_rule, which the router has as yes from the start.
func TestLeftOutAttribute(t *testing.T) {
	const enabled, dummy, noDummy = "enabled = true", "show_dummy_rule = true", "show_dummy_rule = false"
	const ignore = "\nlifecycle { ignore_changes = [show_dummy_rule] }"
	var f *fakeRouter
	onRouter := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if got, ok := f.menus["/ip/upnp"][0]["show-dummy-rule"]; got != want {
				return fmt.Errorf("show-dummy-rule on the router is %q (%v), want %q", got, ok, want)
			}
			return nil
		}
	}
	byHand := func(v string) func() {
		return func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.menus["/ip/upnp"][0]["show-dummy-rule"] = v
		}
	}
	step := func(args, want string, action plancheck.ResourceActionType) resource.TestStep {
		return resource.TestStep{Config: upnpConfig(args), Check: onRouter(want), ConfigPlanChecks: planIs(action),
			ProtoV5ProviderFactories: testAccProviderFactories}
	}
	byRelease := func(s resource.TestStep) resource.TestStep {
		s.ProtoV5ProviderFactories = protoFactories{"routeros": func() (tfprotov5.ProviderServer, error) { return released(), nil }}
		return s
	}
	noop, update, create := plancheck.ResourceActionNoop, plancheck.ResourceActionUpdate, plancheck.ResourceActionCreate
	cleared := "yes" // the default
	imported := func(args string) resource.TestStep {
		return resource.TestStep{Config: upnpConfig(args), ResourceName: upnp, ImportState: true, ImportStatePersist: true,
			ImportStateId: "ip.upnp", ProtoV5ProviderFactories: testAccProviderFactories}
	}
	stays := func(s resource.TestStep) resource.TestStep { s.ExpectNonEmptyPlan = true; return s }

	tests := map[string][]resource.TestStep{
		"never in the configuration": {
			step(enabled, "yes", create),
			step(enabled, "yes", noop),
			step("enabled = false", "yes", update), // the second apply
		},
		"set by hand later": {
			step(enabled, "yes", create),
			{PreConfig: byHand("no"), Config: upnpConfig(enabled), PlanOnly: true, ProtoV5ProviderFactories: testAccProviderFactories},
			{PreConfig: byHand("yes"), Config: upnpConfig(enabled), PlanOnly: true, ProtoV5ProviderFactories: testAccProviderFactories},
		},
		"removed": {
			step(enabled+"\n"+dummy, "yes", create),
			step(enabled, cleared, update),
			step(enabled, cleared, noop),
		},
		"added with the value it has, and removed": {
			step(enabled, "yes", create),
			step(enabled+"\n"+dummy, "yes", update), // null -> true
			step(enabled, cleared, update),
		},
		"no, and removed": {
			step(enabled+"\n"+noDummy, "no", create),
			step(enabled, cleared, update),
			step(enabled, cleared, noop),
		},
		"no, and changed by hand": {
			step(enabled+"\n"+noDummy, "no", create),
			func() resource.TestStep {
				s := step(enabled+"\n"+noDummy, "no", update)
				s.PreConfig = byHand("yes")
				return s
			}(),
		},
		"imported": {
			imported(enabled + "\n" + dummy),
			step(enabled+"\n"+dummy, "yes", update), // enabled is not on the router
			step(enabled, cleared, update),
		},
		"imported, not in the configuration": {
			imported(enabled),
			step(enabled, cleared, update),
			step(enabled, cleared, noop),
			{PreConfig: byHand("no"), Config: upnpConfig(enabled), PlanOnly: true, ProtoV5ProviderFactories: testAccProviderFactories},
		},
		"state of a release": {
			byRelease(stays(step(enabled, "yes", create))), // Its plan already removes it.
			step(enabled, cleared, update),
			step(enabled, cleared, noop),
		},
		"state of a release, with a no that was never in the configuration": {
			func() resource.TestStep {
				s := byRelease(step(enabled, "no", create))
				s.PreConfig = byHand("no")
				return s
			}(),
			step(enabled, "no", noop),
			step("enabled = false", "no", update),
			{PreConfig: byHand("yes"), Config: upnpConfig("enabled = false"), PlanOnly: true, ProtoV5ProviderFactories: testAccProviderFactories},
		},
		"state of a release, in the configuration": {
			byRelease(step(enabled+"\n"+dummy, "yes", create)),
			step(enabled+"\n"+dummy, "yes", noop),
			step(enabled, cleared, update),
		},
		"ignore_changes, never in the configuration": {
			step(enabled+ignore, "yes", create),
			step("enabled = false"+ignore, "yes", update),
			step("enabled = false", "yes", noop),
		},
		"ignore_changes, removed": {
			step(enabled+"\n"+dummy+ignore, "yes", create),
			step("enabled = false"+ignore, "yes", update),
			step("enabled = false", cleared, update),
		},
	}
	if name := os.Getenv(envFakeProcess); name != "" {
		r, err := newLifecycleRun(t, lifecycleIpUpnp)
		if err != nil {
			t.Fatal(err)
		}
		f = testFakeRouter(t, r)
		f.menus["/ip/upnp"][0]["show-dummy-rule"] = "yes" // as on a new CHR
		resource.UnitTest(t, resource.TestCase{Steps: tests[name]})
		return
	}
	if os.Getenv("TF_ACC") != "" || testing.Short() {
		t.Skip("runs Terraform against a fake router")
	}
	for name := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if out, err := testFakeProcess(t, name); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

// unmeasured has the attributes with no rule in mikrotik_clearing_rules.go, by the
// names of RouterOS: a plan that removes one fails. A new attribute needs a line
// in clearedMenus and in clearingWays, or one here with the reason.
var unmeasured = map[string]string{
	// The hardware, or the package, is on no test router.
	"/caps-man/datapath": "openflow-switch", "/caps-man/manager/interface": "forbid", "/caps-man/provisioning": "slave-configurations",
	"/interface/ethernet": "power-cycle-ping-address",
	"/interface/ethernet/switch": "bypass-ingress-port-policing-for bypass-vlan-ingress-filter-for cpu-flow-control " +
		"drop-if-no-vlan-assignment-on-ports l3-hw-offloading mirror-egress-if-ingress-mirrored mirror-tx-on-mirror-port " +
		"override-existing-when-ufdb-full qos-hw-offloading rspan use-svid-in-one2one-vlan-lookup",
	"/interface/ethernet/switch/egress-vlan-tag": "tagged-ports", "/interface/ethernet/switch/egress-vlan-translation": "ports swap-vids",
	"/interface/ethernet/switch/ingress-vlan-translation": "ports protocol swap-vids", "/interface/ethernet/switch/port": "mirror-egress mirror-ingress",
	"/interface/ethernet/switch/rule": "mirror-ports", "/interface/ethernet/switch/vlan": "flood ingress-mirror ports svl",
	"/interface/lte": "band modem-init nr-band pin", "/interface/w60g": "mdmg-fix",
	"/interface/wireless": "allow-sharedkey antenna-mode area burst-time compression default-ap-tx-limit default-client-tx-limit " +
		"disable-running-check frame-lifetime frequency-offset hide-ssid master-interface nv2-preshared-key periodic-calibration " +
		"periodic-calibration-interval prism-cardtype tx-power wds-ignore-ssid",
	"/interface/wireless/cap": "caps-man-addresses caps-man-certificate-common-names caps-man-names discovery-interfaces interfaces " +
		"lock-to-caps-man static-virtual",
	"/interface/wireless/connect-list": "3gpp area-prefix iw-authentication-types iw-connection-capabilities iw-realms ssid",
	"/system/routerboard/settings":     "disable-pci",
	// The test routers take it and do not report it, or do not know it.
	"/interface/ethernet/switch/host": "copy-to-cpu drop mirror redirect-to-cpu share-vlan-learned", "/interface/vrrp": "remote-address",
	"/ip/hotspot/profile": "rate-limit", "/ip/firewall/filter": "hw-offload", "/ip/ssh": "allow-none-crypto",
	"/ipv6/route": "suppress-hw-offload", "/routing/bgp/connection": "cluster-id router-id", "/routing/bgp/template": "cluster-id router-id",
	"/system/logging/action": "bsd-syslog",
	// Not tried yet: device-mode, a file, a key, the static keys, the login of the test itself.
	"/container":                            "domain-name envlists file hostname labels logging mountlists start-on-boot",
	"/ip/dns/adlist":                        "file",
	"/ip/ipsec/identity":                    "key remote-key",
	"/interface/wireless/access-list":       "private-key",
	"/interface/wireless/security-profiles": "static-key-0 static-key-1 static-key-2 static-key-3 static-sta-private-key",
	"/user":                                 "address password", "/user/aaa": "exclude-groups",
	// RouterOS refuses to change it.
	"/ip/ipsec/policy": "template",
}

// Every attribute whose removal a plan shows has a rule, or is in unmeasured.
func TestEveryRemovalHasARule(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = "7.26"
	seen := map[string]bool{}
	for name, r := range testAccProvider.ResourcesMap {
		if _, ok := r.Schema[MetaResourcePath]; !ok {
			continue
		}
		path := r.Schema[MetaResourcePath].Default.(string)
		fields := attributeFields(r.Schema)
		for _, attribute := range shownWhenLeftOut(r.Schema) {
			known := !strings.HasPrefix(clearingOf(r.Schema, attribute, cty.NullVal(cty.DynamicPseudoType)).refused, notMeasured)
			listed := slices.Contains(strings.Fields(unmeasured[path]), fields[attribute])
			if known == listed {
				t.Errorf("%s.%s (%s %s): has a rule: %v, is in unmeasured: %v", name, attribute, path, fields[attribute], known, listed)
			}
			seen[path+" "+fields[attribute]] = true
		}
	}
	for path, fields := range unmeasured {
		for _, field := range strings.Fields(fields) {
			if !seen[path+" "+field] {
				t.Errorf("unmeasured: no attribute has %s %s", path, field)
			}
		}
	}
}

// How the removal of an argument from the configuration reaches the router.
func TestRemovedAttribute(t *testing.T) {
	tests := map[string]struct {
		resource, path string
		args, extra    string // the arguments that stay, and the one that goes
		after          string // the arguments afterwards, when others change, too
		field          string
		refuses        string // the error of the router for an empty value
		want           string // on the router afterwards, "" is not reported
		planError      string
		tainted        bool // the way out: a replacement, which the removal does not refuse
		applyError     string
	}{
		"unset": {
			resource: "routeros_wifi_security", path: "/interface/wifi/security", args: `name = "a"`, extra: `sae_pwe = "both"`, field: "sae-pwe", refuses: "invalid value",
		},
		"unset of a yes": {
			resource: "routeros_wifi_security", path: "/interface/wifi/security", args: `name = "a"`, extra: `ft = true`, field: "ft", refuses: "invalid value",
		},
		"unset of a no": {
			resource: "routeros_wifi_security", path: "/interface/wifi/security", args: `name = "a"`, extra: `ft = false`, field: "ft", refuses: "invalid value",
		},
		"unset of a 0": {
			resource: "routeros_wifi_security", path: "/interface/wifi/security", args: `name = "a"`, extra: `connect_group = "0"`, field: "connect-group", refuses: "invalid value",
		},
		"a value that means none": {
			resource: "routeros_ip_pool", path: "/ip/pool", args: "name = \"a\"\nranges = [\"192.0.2.1\"]", extra: `next_pool = "b"`, field: "next-pool",
			refuses: "ambiguous value of next-pool", want: "none",
		},
		"an address that means none": {
			resource: "routeros_radius", path: "/radius", args: `address = "192.0.2.1"`, extra: `src_address = "192.0.2.2"`, field: "src-address",
			refuses: "invalid value for argument src-address", want: "0.0.0.0",
		},
		"a no where the default is yes": {
			resource: "routeros_ip_dhcp_server", path: "/ip/dhcp-server", args: "name = \"a\"\ninterface = \"ether4\"", extra: `conflict_detection = false`,
			field: "conflict-detection", want: "yes",
		},
		"an empty value": {
			resource: "routeros_radius", path: "/radius", args: `address = "192.0.2.1"`, extra: `domain = "b"`, field: "domain",
		},
		"not possible": {
			resource: "routeros_system_led", path: "/system/leds", args: `type = "on"`, extra: `leds = ["user-led"]`, field: "leds", want: "user-led",
			planError: `leds\s+cannot\s+be\s+removed\s+from\s+the\s+configuration`,
		},
		"not measured": {
			resource: "routeros_system_user", path: "/user", args: "name = \"a\"\ngroup = \"read\"", extra: `address = ["192.0.2.0/24"]`, field: "address",
			want: "192.0.2.0/24", planError: `authors\s+have\s+not\s+tested\s+how\s+RouterOS\s+does\s+that`,
		},
		"a yes that is not measured": {
			resource: "routeros_ip_firewall_filter", path: "/ip/firewall/filter", args: "chain = \"input\"\naction = \"accept\"", extra: `hw_offload = true`, field: "hw-offload",
			want: "yes", planError: `\n[^\n\w]*  hw_offload = true\n[^a]*Or turn it off:\n[^\n\w]*  hw_offload = false\n`,
		},
		"a number that nothing clears": {
			resource: "routeros_capsman_datapath", path: "/caps-man/datapath", args: `name = "a"`, extra: `mtu = 1500`, field: "mtu", want: "1500", tainted: true,
			planError: `\n[^\n\w]*  mtu = 1500\n`,
		},
		"a secret": {
			resource: "routeros_ip_ipsec_identity", path: "/ip/ipsec/identity", args: "peer = \"a\"\nauth_method = \"pre-shared-key\"",
			extra: `secret = "lifecycle-Test-1"`, field: "secret", want: "lifecycle-Test-1", planError: `a\s+value\s+for\s+secret,\s+which\s+is\s+not\s+shown`,
		},
		"a long line is in one piece": {
			resource: "routeros_system_led", path: "/system/leds", args: `type = "on"`,
			extra: `leds = ["user-led-number-1", "user-led-number-2", "user-led-number-3", "user-led-number-4", "user-led-number-5"]`, field: "leds",
			want:      "user-led-number-1,user-led-number-2,user-led-number-3,user-led-number-4,user-led-number-5",
			planError: `\n[^\n\w]*  leds = \["user-led-number-1", "user-led-number-2", "user-led-number-3", "user-led-number-4", "user-led-number-5"\]\n`,
		},
		"the action needs it": {
			resource: "routeros_ip_firewall_filter", path: "/ip/firewall/filter", args: "chain = \"input\"\naction = \"reject\"",
			extra: `reject_with = "icmp-admin-prohibited"`, field: "reject-with", want: "icmp-admin-prohibited",
			planError: `cannot\s+clear\s+it\s+while\s+action\s+is\s+"reject"`,
		},
		"the action changes, too": { // This router keeps what nobody sends.
			resource: "routeros_ip_firewall_filter", path: "/ip/firewall/filter", args: "chain = \"input\"\naction = \"reject\"",
			extra: `reject_with = "icmp-admin-prohibited"`, after: "chain = \"input\"\naction = \"accept\"", field: "reject-with",
			refuses: "invalid", want: "icmp-admin-prohibited",
		},
		"the action is not known before the apply": {
			resource: "routeros_ip_firewall_filter", path: "/ip/firewall/filter", args: "chain = \"input\"\naction = \"reject\"",
			extra: `reject_with = "icmp-admin-prohibited"`, after: "chain = \"input\"\naction = terraform_data.action.output", field: "reject-with",
			want: "icmp-admin-prohibited", applyError: `cannot\s+clear\s+it\s+while\s+action\s+is\s+"reject"`,
		},
		"another argument takes its place, and an empty value clears it": {
			resource: "routeros_ip_dns_record", path: "/ip/dns/static", args: "type = \"A\"\naddress = \"192.0.2.1\"", extra: `name = "a"`,
			after: "type = \"A\"\naddress = \"192.0.2.1\"\nregexp = \"b\"", field: "name",
		},
		"refused by the router": {
			resource: "routeros_radius", path: "/radius", args: `address = "192.0.2.1"`, extra: `domain = "b"`, field: "domain",
			refuses: "invalid value for argument domain", want: "b", applyError: `invalid\s+value\s+for\s+argument`,
		},
	}
	if name := os.Getenv(envFakeProcess); name != "" {
		tt := tests[name]
		f := testFakeRouter(t, &lifecycleRun{})
		if tt.refuses != "" {
			f.refuses[tt.field] = tt.refuses
		}
		config := func(args string) string {
			c := fmt.Sprintf("%s\nresource %q \"test\" {\n%s\n}\n", providerConfig, tt.resource, args)
			if strings.Contains(args, "terraform_data") {
				c += "resource \"terraform_data\" \"action\" { input = \"reject\" }\n"
			}
			return c
		}
		onRouter := func(*terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if got := f.menus[tt.path][0][tt.field]; got != tt.want {
				return fmt.Errorf("%s on the router is %q, want %q", tt.field, got, tt.want)
			}
			return nil
		}
		steps := []resource.TestStep{{Config: config(tt.args + "\n" + tt.extra)}}
		after := config(cmp.Or(tt.after, tt.args))
		switch message := tt.planError + tt.applyError; {
		case message != "":
			// Twice: the removal is not forgotten when it fails.
			failed := resource.TestStep{Config: after, ExpectError: regexp.MustCompile(message), PlanOnly: tt.planError != ""}
			steps = append(steps, failed, failed, resource.TestStep{Config: config(tt.args + "\n" + tt.extra), Check: onRouter})
			if tt.tainted {
				steps = append(steps, resource.TestStep{Config: after, Taint: []string{tt.resource + ".test"}, Check: func(*terraform.State) error {
					f.mu.Lock()
					defer f.mu.Unlock()
					if got, ok := f.menus[tt.path][0][tt.field]; ok {
						return fmt.Errorf("%s on the router is %q after the replacement", tt.field, got)
					}
					return nil
				}})
			}
		default:
			steps = append(steps, resource.TestStep{Config: after, Check: onRouter,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tt.resource+".test", plancheck.ResourceActionUpdate)}}})
		}
		resource.UnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: steps})
		return
	}
	if os.Getenv("TF_ACC") != "" || testing.Short() {
		t.Skip("runs Terraform against a fake router")
	}
	for name := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if out, err := testFakeProcess(t, name); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

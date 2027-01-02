package routeros

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

const destroyNote = "\n\nOnly if you want to destroy the resource: terraform destroy -refresh=false does it without a change of the configuration."

func TestRemovalErrors(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = "7.25.3"
	const untested = "This provider cannot clear it yet, as its authors have not tested how RouterOS does that. " +
		"That is a gap in the provider, not a mistake in the configuration. Nothing of this resource was changed on the router."
	for name, tt := range map[string]struct {
		resource, attribute string
		planned             map[string]cty.Value // the rest is null
		now                 cty.Value
		want                string
	}{
		"word of a list": {"routeros_ip_firewall_filter", "reject_with", map[string]cty.Value{"action": cty.StringVal("reject")}, cty.StringVal("icmp-admin-prohibited"),
			`The router has reject_with = "icmp-admin-prohibited". RouterOS cannot clear it while action is "reject". Nothing of this resource was changed on the router.

To keep it, put this line back into the resource:
  reject_with = "icmp-admin-prohibited"

Or change action, too.`},
		"another attribute instead": {"routeros_ip_dns_record", "name", nil, cty.StringVal("a"),
			`The router has a value for name. It is not shown here, as it could be a secret. RouterOS cannot clear it while regexp is not set. Nothing of this resource was changed on the router.

To keep it, put the line of name back into the resource, as it was before. If you do not have the line any more, look the value up on the router: it is name in the menu /ip/dns/static.

Or set regexp instead.`},
		"a yes": {"routeros_ip_firewall_nat", "same_not_by_dst", map[string]cty.Value{"action": cty.StringVal("same")}, cty.True,
			`The router has same_not_by_dst = true. RouterOS cannot clear it while action is "same". Nothing of this resource was changed on the router.

To keep it, put this line back into the resource:
  same_not_by_dst = true

Or turn it off:
  same_not_by_dst = false

Or change action, too.`},
		"password": {"routeros_system_user", "password", nil, cty.StringVal("lifecycle-Test-1"),
			`The router has a value for password. It is not shown here, as it could be a secret. The provider does not clear it, as anybody could then log in as this user without a password. Nothing of this resource was changed on the router.

Put the line of password back into the resource, as it was before. If you do not have it any more, set a new password: RouterOS does not show the old one.`},
		"a yes that RouterOS does not change": {"routeros_ip_ipsec_policy", "template", nil, cty.True,
			`The router has template = true. RouterOS has no way to clear it. Nothing of this resource was changed on the router.

To keep it, put this line back into the resource:
  template = true

` + orReplace},
		"not tested": {"routeros_interface_wireless", "tx_power", nil, cty.NumberIntVal(17),
			"The router has tx_power = 17. " + untested + `

To keep it, put this line back into the resource:
  tx_power = 17`},
		"number": {"routeros_capsman_datapath", "mtu", nil, cty.NumberIntVal(1500),
			`The router has mtu = 1500. RouterOS has no way to clear it. Nothing of this resource was changed on the router.

To keep it, put this line back into the resource:
  mtu = 1500

Or have the resource deleted on the router and created without it: run terraform taint with the address of the resource, then terraform apply.`},
		"list": {"routeros_system_led", "leds", nil, cty.ListVal([]cty.Value{cty.StringVal("led1"), cty.StringVal("led2")}),
			`The router has a value for leds. It is not shown here, as it could be a secret. RouterOS has no way to clear it. Nothing of this resource was changed on the router.

To keep it, put the line of leds back into the resource, as it was before. If you do not have the line any more, look the value up on the router: it is leds in the menu /system/leds.

Or name other LEDs.`},
		"secret": {"routeros_interface_lte", "pin", nil, cty.StringVal("lifecycle-Test-1"),
			"The router has a value for pin. It is not shown here, as it could be a secret. " + untested + `

To keep it, put the line of pin back into the resource, as it was before. If you do not have the line any more, look the value up on the router: it is pin in the menu /interface/lte.`},
	} {
		t.Run(name, func(t *testing.T) {
			r := testAccProvider.ResourcesMap[tt.resource]
			planned := map[string]cty.Value{}
			for name, typ := range r.CoreConfigSchema().ImpliedType().AttributeTypes() {
				planned[name] = cty.NullVal(typ)
			}
			for name, v := range tt.planned {
				planned[name] = v
			}
			if got := clearingOf(r.Schema, tt.attribute, cty.ObjectVal(planned)).explain(r.Schema, tt.attribute, tt.now); got != tt.want+destroyNote {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want+destroyNote)
			}
		})
	}
}

// The error shows a value only if it is true or false, a number, or a word that
// the schema lists: every other text, also in a list, map or block, can come from
// a sensitive variable.
func TestRemovalErrorsHideTexts(t *testing.T) {
	const secret = "lifecycle-Test-1"
	hidden := 0
	for name, r := range testAccProvider.ResourcesMap {
		if _, ok := r.Schema[MetaResourcePath]; !ok {
			continue
		}
		types := r.CoreConfigSchema().ImpliedType().AttributeTypes()
		for attribute := range attributeFields(r.Schema) {
			var v cty.Value
			switch typ := types[attribute]; {
			case typ == cty.String:
				v = cty.StringVal(secret)
			case typ.IsMapType():
				v = cty.MapVal(map[string]cty.Value{"a": cty.StringVal(secret)})
			case (typ.IsListType() || typ.IsSetType()) && typ.ElementType().IsObjectType():
				v = cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{"a": cty.StringVal(secret)})})
			case typ.IsListType() || typ.IsSetType():
				v = cty.ListVal([]cty.Value{cty.StringVal(secret)})
			default:
				continue
			}
			hidden++
			text := clearing{refused: "x"}.explain(r.Schema, attribute, v)
			if strings.Contains(text, secret) || !strings.Contains(text, "a value for "+attribute+". It is not shown") {
				t.Errorf("%s.%s: %s", name, attribute, text)
			}
		}
	}
	if hidden < 1000 {
		t.Errorf("only %d attributes with a text", hidden)
	}
}

func TestHarmlessValue(t *testing.T) {
	words := &schema.Schema{Type: schema.TypeString, ValidateFunc: validation.StringInSlice([]string{"on", "a b", "off"}, false)}
	address := &schema.Schema{Type: schema.TypeString, ValidateFunc: validation.IsIPv4Address}
	number, text := &schema.Schema{Type: schema.TypeInt}, &schema.Schema{Type: schema.TypeString}
	list := func(elem *schema.Schema) *schema.Schema { return &schema.Schema{Type: schema.TypeList, Elem: elem} }
	one := func(v string) cty.Value { return cty.ListVal([]cty.Value{cty.StringVal(v)}) }
	for name, tt := range map[string]struct {
		attr *schema.Schema
		v    cty.Value
		want string // "" is hidden
	}{
		"bool": {&schema.Schema{Type: schema.TypeBool}, cty.True, "true"}, "number": {number, cty.NumberIntVal(-5), ""},

		"word": {words, cty.StringVal("on"), `"on"`}, "words": {words, cty.StringVal("a b"), `"a b"`}, "part of a word": {words, cty.StringVal("a"), ""},
		"no word": {words, cty.StringVal("x"), ""}, "two words": {words, cty.StringVal(`on" "a b`), ""}, "empty": {words, cty.StringVal(""), ""},
		"text": {text, cty.StringVal("on"), ""}, "address": {address, cty.StringVal("192.0.2.1"), ""},
		"list of words": {list(ListElem("on", "off")), one("off"), `["off"]`}, "list of texts": {list(ListElem()), one("off"), ""},
		"list of numbers": {list(number), cty.SetVal([]cty.Value{cty.NumberIntVal(2), cty.NumberIntVal(1)}), ""},
		"map":             {&schema.Schema{Type: schema.TypeMap, Elem: text}, cty.MapVal(map[string]cty.Value{"a": cty.StringVal("on")}), ""},
		"secret":          {&schema.Schema{Type: schema.TypeInt, Sensitive: true}, cty.NumberIntVal(1), ""},
		"null":            {number, cty.NullVal(cty.Number), ""}, "unknown": {number, cty.UnknownVal(cty.Number), ""},
	} {
		if got, ok := harmlessValue(tt.attr, "a", tt.v); ok != (tt.want != "") || ok && got != tt.want {
			t.Errorf("%s: %s, %v, want %s", name, got, ok, tt.want)
		}
	}
	for want, v := range map[string]cty.Value{"-5": cty.NumberIntVal(-5), "10000000": cty.NumberIntVal(10000000), "1.5": cty.NumberFloatVal(1.5)} {
		if got, ok := harmlessValue(number, "mtu", v); !ok || got != want {
			t.Errorf("mtu: %s, %v, want %s", got, ok, want)
		}
	}
	if got, ok := harmlessValue(list(number), "band", cty.SetVal([]cty.Value{cty.NumberIntVal(2), cty.NumberIntVal(1)})); !ok || got != "[1, 2]" {
		t.Errorf("band: %s, %v", got, ok)
	}
}

// Each name of the lists for the errors and the warning is an attribute, and for
// the warning one that a first apply can clear.
func TestNamedAttributesExist(t *testing.T) {
	all, cleared, withDefault := map[string]bool{}, map[string]bool{}, map[string]map[string]bool{}
	for _, r := range testAccProvider.ResourcesMap {
		if _, ok := r.Schema[MetaResourcePath]; !ok {
			continue
		}
		path := r.Schema[MetaResourcePath].Default.(string)
		for name, attr := range r.Schema {
			all[name] = true
			if block, ok := attr.Elem.(*schema.Resource); ok {
				for inner := range block.Schema {
					cleared[path+" "+name+"."+inner] = true
				}
			}
		}
		for name, attr := range r.Schema {
			if attr.Default != nil && !keptWhenLeftOut(r.Schema, name) && !reMetadataFields.MatchString(name) {
				cleared[path+" "+name] = true
				if withDefault[path] == nil {
					withDefault[path] = map[string]bool{}
				}
				withDefault[path][name] = true
			}
		}
		for _, name := range append(shownWhenLeftOut(r.Schema), alwaysManaged[path]...) {
			if _, ok := r.Schema[name]; ok {
				cleared[path+" "+name] = true
			}
		}
		for name := range resetsOf(r.Schema) {
			cleared[path+" "+name] = true
		}
	}
	for _, name := range publicNumbers {
		if !all[name] {
			t.Errorf("publicNumbers: no attribute %s", name)
		}
	}
	for path, names := range protectiveAttributes {
		if _, ok := noMatchers[path]; ok {
			t.Errorf("%s is in both lists", path)
		}
		for _, name := range names {
			if !cleared[path+" "+name] || !protects(path, name) {
				t.Errorf("protectiveAttributes: nothing clears or resets %s of %s", name, path)
			}
		}
	}
	for path, names := range protectiveFalses {
		for _, name := range names {
			if !cleared[path+" "+name] || protects(path, name) {
				t.Errorf("protectiveFalses: nothing clears %s of %s, or it is in both lists", name, path)
			}
		}
	}
	for path, names := range noMatchers {
		for _, name := range names {
			if !cleared[path+" "+name] || protects(path, name) {
				t.Errorf("noMatchers: nothing clears or resets %s of %s", name, path)
			}
		}
		// A matcher with a default would be a rule for more traffic: there is none.
		for name := range withDefault[path] {
			if !slices.Contains(names, name) {
				t.Errorf("%s of %s has a default: it is either in noMatchers, or a matcher that this test has to name", name, path)
			}
		}
		if !protects(path, "src_address") {
			t.Errorf("%s: a matcher does not protect", path)
		}
	}
}

// harmlessHere are the attributes with the name of a protective one in another menu,
// that let in or through no more than before when they are cleared, and why.
var harmlessHere = map[string]map[string][]string{
	"The router only cannot log in elsewhere without it.": {
		"/container/config": {"password"}, "/interface/dot1x/client": {"password"}, "/interface/l2tp-client": {"password"},
		"/interface/ovpn-client": {"password"}, "/ip/ipsec/identity": {"certificate"}, "/tool/e-mail": {"password", "user"},
	},
	"It says what the item does or gives, and not for whom it is.": {
		"/container": {"file", "labels"}, "/interface/ethernet/switch/ingress-vlan-translation": {"protocol"}, "/interface/veth": {"address"},
		"/interface/vxlan": {"interface"}, "/interface/wifi/interworking": {"authentication_types"},
		"/interface/wireless/cap": {"interfaces"}, "/ip/dns/static": {"address", "regexp"}, "/ip/ipsec/mode-config": {"address"},
		"/ip/traffic-flow/target": {"version"}, "/radius": {"service"}, "/routing/bfd/configuration": {"address_list", "interfaces"},
		"/routing/bgp/evpn": {"vrf"}, "/routing/bgp/instance": {"vrf"}, "/routing/rip/instance": {"vrf"}, "/routing/isis/instance": {"vrf"}, "/routing/pimsm/instance": {"vrf"},
		"/caps-man/configuration": {"mode"}, "/interface/wifi/configuration": {"mode"},
	},
	"The provider never clears it.":               {"/user": {"password"}},
	"A new item has the value that lets in less.": {"/ip/settings": {"accept_redirects"}},
	"Each matcher of the rule is in protectiveAttributes by its name.": {
		"/caps-man/access-list": {"action"}, "/caps-man/provisioning": {"action"},
		"/interface/wifi/access-list": {"action"}, "/interface/wifi/provisioning": {"action"},
	},
	"A plan never clears what the rule matches.":                {"/ip/ipsec/policy": {"action"}},
	"It says what to write to a log, and lets nothing through.": {"/system/logging": {"action"}},
}

// A new menu needs a decision: a rule with matchers is in noMatchers, and an attribute
// that protects in another menu does so here, too, or harmlessHere says why not. A
// generated resource has that in its own part (harmless).
func TestProtectiveAttributesOfEveryMenu(t *testing.T) {
	harmless, seen := map[string]bool{}, map[string]bool{}
	for _, menus := range harmlessHere {
		for path, names := range menus {
			for _, name := range names {
				harmless[path+" "+name] = true
			}
		}
	}
	for path, names := range generatedHarmless {
		for name := range names {
			harmless[path+" "+name] = true
		}
	}
	for resource, r := range testAccProvider.ResourcesMap {
		meta := r.Schema[MetaResourcePath]
		if meta == nil {
			continue
		}
		path := meta.Default.(string)
		var clears []string
		for _, name := range append(shownWhenLeftOut(r.Schema), alwaysManaged[path]...) {
			if attr, ok := r.Schema[name]; ok && attr.Optional {
				clears = append(clears, name)
			}
		}
		_, action := r.Schema["action"]
		for _, problem := range UndecidedProtection(path, action, clears, func(name string) bool {
			seen[path+" "+name] = true
			return harmless[path+" "+name]
		}) {
			t.Errorf("%s: %s", resource, problem)
		}
		// So does each attribute that a removed line sets back, whatever its name. The enabled of a service has a warning,
		// and so has the disabled of an item.
		resets := slices.DeleteFunc(slices.Sorted(maps.Keys(resetsOf(r.Schema))), func(name string) bool {
			return name == KeyDisabled || slices.Contains(switches(r.Schema), name)
		})
		for _, problem := range UndecidedResets(path, resets, func(name string) bool {
			seen[path+" "+name] = true
			return harmless[path+" "+name]
		}) {
			t.Errorf("%s: %s", resource, problem)
		}
	}
	for name := range harmless {
		if !seen[name] {
			t.Errorf("harmlessHere: %s is no such attribute, or it protects", name)
		}
	}
}

// The rules that have their matchers in protectiveAttributes by name have all of them there: what is left is no matcher.
func TestProtectiveMatchersByName(t *testing.T) {
	others := map[string][]string{}
	for path := range harmlessHere["Each matcher of the rule is in protectiveAttributes by its name."] {
		for resource, r := range testAccProvider.ResourcesMap {
			if meta := r.Schema[MetaResourcePath]; meta == nil || meta.Default.(string) != path {
				continue
			}
			for _, name := range append(shownWhenLeftOut(r.Schema), alwaysManaged[path]...) {
				if attr, ok := r.Schema[name]; ok && attr.Optional && !protects(path, name) {
					others[resource] = append(others[resource], name)
				}
			}
			slices.Sort(others[resource])
		}
	}
	for resource, want := range map[string][]string{
		"routeros_capsman_access_list":  {"ap_tx_limit", "client_to_client_forwarding", "client_tx_limit", "comment", "place_before", "radius_accounting"},
		"routeros_capsman_provisioning": {"comment", "name_prefix", "slave_configurations"},
		"routeros_wifi_access_list":     {"comment", "place_before", "radius_accounting"},
		"routeros_wifi_provisioning":    {"comment", "master_configuration", "multi_link_mode", "name_format", "slave_configurations"},
	} {
		if got := slices.Compact(others[resource]); !slices.Equal(got, want) {
			t.Errorf("%s: %q do not protect, want only %q", resource, got, want)
		}
		delete(others, resource)
	}
	if len(others) > 0 {
		t.Errorf("%q: add what is no matcher here", others)
	}
}

// The value of a plan can be null or not known, also in a block.
func TestIsDefault(t *testing.T) {
	number, word, none := &schema.Schema{Default: 179}, &schema.Schema{Default: "none"}, &schema.Schema{}
	for _, tt := range []struct {
		attr *schema.Schema
		v    cty.Value
		want bool
	}{
		{number, cty.NumberIntVal(179), true}, {number, cty.Zero, false}, {number, cty.UnknownVal(cty.Number), false}, {number, cty.NullVal(cty.Number), false},
		{word, cty.StringVal("none"), true}, {word, cty.UnknownVal(cty.String), false}, {word, cty.NullVal(cty.DynamicPseudoType), false}, {word, cty.DynamicVal, false},
		{word, cty.EmptyObjectVal, false}, {none, cty.StringVal("<nil>"), false}, {none, cty.UnknownVal(cty.String), false},
	} {
		if got := isDefault(tt.attr, tt.v); got != tt.want {
			t.Errorf("%#v is the default %v: %v, want %v", tt.v, tt.attr.Default, got, tt.want)
		}
	}
	for name, want := range map[string]bool{"routeros_interface_bridge_settings": true, "routeros_system_identity": false, "routeros_wireguard_keys": false} {
		if got := hasDefault(testAccProvider.ResourcesMap[name].Schema); got != want {
			t.Errorf("%s has a default for a setting of the router: %v, want %v", name, got, want)
		}
	}
}

func TestFirstApplyWarning(t *testing.T) {
	const cleared = "Only the router has a value there, and the plan shows it. The first apply after an import or an update of the provider " +
		"clears it on the router. To keep a value, write it into the configuration before."
	reset := func(names string) string {
		return "The provider has a default for " + names + ". The first apply after an import or an update of the provider sets it on the router, " +
			"and the plan shows it as a change. To keep the value of the router, write it into the configuration before."
	}
	protect := func(names string) string {
		return "These protect the router or its clients: " + names + ". Without the values they have now, the router can let through, accept or block other things, " +
			"or leave data without protection. Write them into the configuration before the apply, unless you want that.\n\n"
	}
	if got := (firstApply{path: "/ip/pool"}).warning(); got != nil {
		t.Errorf("a warning about nothing: %v", got)
	}
	for _, tt := range []struct {
		firstApply
		summary, detail string
	}{
		{firstApply{path: "/ip/pool", cleared: []string{"next_pool", "comment"}}, "Not in the configuration, and cleared on the router: comment, next_pool", cleared},
		{firstApply{path: "/interface/lte", stays: []string{"pin", "band"}}, "Not in the configuration, and kept on the router: band, pin",
			"The provider cannot clear band, pin. The router keeps what it has there, and Terraform does not manage it."},
		{firstApply{path: "/ip/hotspot/ip-binding", cleared: []string{"type", "comment", "mac_address"}},
			"Not in the configuration. These protect the router or its clients, and are cleared: mac_address, type. Also cleared on the router: comment",
			"These protect the router or its clients: mac_address, type. Without the values they have now, the router can let through, accept or block other things, or leave data without protection. " +
				"Write them into the configuration before the apply, unless you want that.\n\n" + cleared},
		{firstApply{path: "/ip/ipsec/identity", maybe: []string{"secret", "certificate"}},
			"Not in the configuration. These protect the router or its clients, and are cleared: secret (maybe). Also maybe cleared on the router: certificate",
			"These protect the router or its clients: secret (maybe). Without the values they have now, the router can let through, accept or block other things, or leave data without protection. " +
				"Write them into the configuration before the apply, unless you want that.\n\n" + cleared + "\n\nWhether the provider can clear certificate, secret " +
				"depends on a value that is known only in the apply. If it cannot, the router keeps it."},
		{firstApply{path: "/ip/kid-control", cleared: []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun", "tur_mon"}}, // RouterOS then has 7h-21h.
			"Not in the configuration. These protect the router or its clients, and are cleared: fri, mon, sat, sun, thu, tue, wed. Also cleared on the router: tur_mon",
			"These protect the router or its clients: fri, mon, sat, sun, thu, tue, wed. Without the values they have now, the router can let through, accept or block other things, or leave data without protection. " +
				"Write them into the configuration before the apply, unless you want that.\n\n" + cleared},
		{firstApply{path: "/routing/settings", cleared: []string{"single_process", "dynamic_in_chain", "connected_in_chain"}},
			"Not in the configuration. These protect the router or its clients, and are cleared: connected_in_chain, dynamic_in_chain. Also cleared on the router: single_process",
			protect("connected_in_chain, dynamic_in_chain") + cleared},
		{firstApply{path: "/interface/pptp-client", cleared: []string{"mrru", "allow"}},
			"Not in the configuration. These protect the router or its clients, and are cleared: allow. Also cleared on the router: mrru", protect("allow") + cleared},
		{firstApply{path: "/interface/bonding", defaults: []string{"mtu", "arp"}}, "Not in the configuration, and set to a default of the provider: arp, mtu", reset("arp, mtu")},
		{firstApply{path: "/snmp/community", defaults: []string{"security", "read_access"}},
			"Not in the configuration. These protect the router or its clients, and are set to a default of the provider: read_access, security",
			protect("read_access, security") + reset("read_access, security")},
		{firstApply{path: "/ppp/secret", cleared: []string{"comment", "caller_id"}, stays: []string{"routes"}, defaults: []string{"limit_bytes_in", "service", "a"}},
			"Not in the configuration. These protect the router or its clients, and are cleared: caller_id. These protect them, too, and are set to a default of the " +
				"provider: limit_bytes_in, service. Also cleared on the router: comment; kept on the router: routes. Also set to a default of the provider: a",
			protect("caller_id, limit_bytes_in, service") + cleared + "\n\n" + reset("a, limit_bytes_in, service") +
				"\n\nThe provider cannot clear routes. The router keeps what it has there, and Terraform does not manage it."},
	} {
		if got := tt.warning(); len(got) != 1 || got[0].Summary != tt.summary || got[0].Detail != tt.detail {
			t.Errorf("got %s\nwant %s\n%s", diagText(got), tt.summary, tt.detail)
		}
	}
}

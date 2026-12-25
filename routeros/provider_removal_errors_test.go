package routeros

import (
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
		"a no": {"routeros_ip_firewall_nat", "same_not_by_dst", map[string]cty.Value{"action": cty.StringVal("same")}, cty.False,
			`The router has same_not_by_dst = false. RouterOS cannot clear it while action is "same". Nothing of this resource was changed on the router.

To keep it, put this line back into the resource:
  same_not_by_dst = false

Or change action, too.`},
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
		"bool": {&schema.Schema{Type: schema.TypeBool}, cty.True, "true"}, "number": {number, cty.NumberIntVal(-5), "-5"},
		"large number": {number, cty.NumberIntVal(10000000), "10000000"}, "fraction": {number, cty.NumberFloatVal(1.5), "1.5"},
		"word": {words, cty.StringVal("on"), `"on"`}, "words": {words, cty.StringVal("a b"), `"a b"`}, "part of a word": {words, cty.StringVal("a"), ""},
		"no word": {words, cty.StringVal("x"), ""}, "two words": {words, cty.StringVal(`on" "a b`), ""}, "empty": {words, cty.StringVal(""), ""},
		"text": {text, cty.StringVal("on"), ""}, "address": {address, cty.StringVal("192.0.2.1"), ""},
		"list of words": {list(ListElem("on", "off")), one("off"), `["off"]`}, "list of texts": {list(ListElem()), one("off"), ""},
		"list of numbers": {list(number), cty.SetVal([]cty.Value{cty.NumberIntVal(2), cty.NumberIntVal(1)}), "[1, 2]"},
		"map":             {&schema.Schema{Type: schema.TypeMap, Elem: text}, cty.MapVal(map[string]cty.Value{"a": cty.StringVal("on")}), ""},
		"secret":          {&schema.Schema{Type: schema.TypeInt, Sensitive: true}, cty.NumberIntVal(1), ""},
		"null":            {number, cty.NullVal(cty.Number), ""}, "unknown": {number, cty.UnknownVal(cty.Number), ""},
	} {
		if got, ok := harmlessValue(tt.attr, "a", tt.v); ok != (tt.want != "") || ok && got != tt.want {
			t.Errorf("%s: %s, %v, want %s", name, got, ok, tt.want)
		}
	}
}

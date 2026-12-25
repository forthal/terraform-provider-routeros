package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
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
		"text": {"routeros_ip_firewall_filter", "reject_with", map[string]cty.Value{"action": cty.StringVal("reject")}, cty.StringVal("icmp-admin-prohibited"),
			`The router has reject_with = "icmp-admin-prohibited". RouterOS cannot clear it while action is "reject". Nothing of this resource was changed on the router.

To keep it, put this line back into the resource:
  reject_with = "icmp-admin-prohibited"

Or change action, too.`},
		"another attribute instead": {"routeros_ip_dns_record", "name", nil, cty.StringVal("a"),
			`The router has name = "a". RouterOS cannot clear it while regexp is not set. Nothing of this resource was changed on the router.

To keep it, put this line back into the resource:
  name = "a"

Or set regexp instead.`},
		"a yes": {"routeros_interface_wireless", "hide_ssid", nil, cty.True,
			"The router has hide_ssid = true. " + untested + `

To keep it, put this line back into the resource:
  hide_ssid = true

Or turn it off:
  hide_ssid = false`},
		"a no": {"routeros_interface_wireless", "hide_ssid", nil, cty.False,
			"The router has hide_ssid = false. " + untested + `

To keep it, put this line back into the resource:
  hide_ssid = false`},
		"number": {"routeros_capsman_datapath", "mtu", nil, cty.NumberIntVal(1500),
			`The router has mtu = 1500. RouterOS has no way to clear it. Nothing of this resource was changed on the router.

To keep it, put this line back into the resource:
  mtu = 1500

Or have the resource deleted on the router and created without it: run terraform taint with the address of the resource, then terraform apply.`},
		"list": {"routeros_system_led", "leds", nil, cty.ListVal([]cty.Value{cty.StringVal("led1"), cty.StringVal("led2")}),
			`The router has leds = ["led1", "led2"]. RouterOS has no way to clear it. Nothing of this resource was changed on the router.

To keep it, put this line back into the resource:
  leds = ["led1", "led2"]

Or name other LEDs.`},
		"secret": {"routeros_interface_wireless", "nv2_preshared_key", nil, cty.StringVal("lifecycle-Test-1"),
			"The router has a value for nv2_preshared_key, which is not shown here. " + untested + `

To keep it, put nv2_preshared_key back into the resource, with the value it had.`},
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

// No text has a secret, whatever the rules for the attribute are, nor the value
// of a map or a block, which can have one.
func TestRemovalErrorsHideSecrets(t *testing.T) {
	const secret = "lifecycle-Test-1"
	secrets := 0
	for name, r := range testAccProvider.ResourcesMap {
		if _, ok := r.Schema[MetaResourcePath]; !ok {
			continue
		}
		types := r.CoreConfigSchema().ImpliedType().AttributeTypes()
		for attribute, attr := range r.Schema {
			typ, ok := types[attribute]
			if !ok || reMetadataFields.MatchString(attribute) {
				continue
			}
			hidden := attr.Sensitive || secretField(r.Schema[MetaResourcePath].Default.(string), attributeFields(r.Schema)[attribute])
			var v cty.Value
			switch {
			case typ == cty.String && hidden:
				v = cty.StringVal(secret)
			case typ.IsMapType():
				v = cty.MapVal(map[string]cty.Value{"a": cty.StringVal(secret)})
			case typ.IsListType() && typ.ElementType().IsObjectType():
				v = cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{"a": cty.StringVal(secret)})})
			case typ.IsSetType() && typ.ElementType().IsObjectType():
				v = cty.SetVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{"a": cty.StringVal(secret)})})
			case (typ.IsListType() || typ.IsSetType()) && hidden:
				v = cty.ListVal([]cty.Value{cty.StringVal(secret)})
			default:
				continue
			}
			secrets++
			text := clearing{refused: "x"}.explain(r.Schema, attribute, v)
			if strings.Contains(text, secret) || !strings.Contains(text, "a value for "+attribute+", which is not shown") {
				t.Errorf("%s.%s: %s", name, attribute, text)
			}
		}
	}
	if secrets < 50 {
		t.Errorf("only %d attributes with a secret", secrets)
	}
}

// The line to put back is the same value for Terraform.
func TestConfiguredValue(t *testing.T) {
	for _, want := range []string{"", "a b", `a"b\c`, "a\nb\r\tc", "${a} %{b} $a %c $${d}", "\x01\x7f", "zażółć \u2028 😀"} {
		got, ok := configuredValue(cty.StringVal(want))
		expr, diags := hclsyntax.ParseExpression([]byte(got), "", hcl.InitialPos)
		if !ok || diags.HasErrors() || strings.Contains(got, "\n") {
			t.Errorf("%q: %s, %v", want, got, diags)
			continue
		}
		if v, diags := expr.Value(nil); diags.HasErrors() || v.AsString() != want {
			t.Errorf("%q: %s is %#v, %v", want, got, v, diags)
		}
	}
	for want, v := range map[string]cty.Value{
		"-5": cty.NumberIntVal(-5), "1.5": cty.NumberFloatVal(1.5), "10000000": cty.NumberIntVal(10000000), "true": cty.True,
		"[1, 2]": cty.SetVal([]cty.Value{cty.NumberIntVal(2), cty.NumberIntVal(1)}), "[]": cty.ListValEmpty(cty.String),
	} {
		if got, ok := configuredValue(v); !ok || got != want {
			t.Errorf("%#v: %q, want %q", v, got, want)
		}
	}
}

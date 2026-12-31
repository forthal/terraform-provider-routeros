package routeros

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// minVersionElement is an element for a list or set: of the configuration, of the state, and as the SDK has it.
func minVersionElement(s *schema.Schema) (cty.Value, string, any) {
	if elem, ok := s.Elem.(*schema.Schema); ok && elem.Type == schema.TypeInt {
		return cty.NumberIntVal(1), "1", 1
	}
	return cty.StringVal("x"), "x", "x"
}

// eachMinVersionAttribute runs f for every attribute of minVersionAttributes in
// every resource of the provider that has it, with a value for the
// configuration and the same value as state attributes. An entry that no
// resource has (a misspelt path or attribute) fails the test.
func eachMinVersionAttribute(t *testing.T, f func(t *testing.T, res *schema.Resource, attr, min string, config cty.Value, state map[string]string)) {
	resources := Provider().ResourcesMap
	for path, attrs := range minVersionAttributes {
		for attr, min := range attrs {
			found := false
			for name, res := range resources {
				p, ok := res.Schema[MetaResourcePath]
				if !ok || p.Default.(string) != path || res.Schema[attr] == nil {
					continue
				}
				found = true
				var config cty.Value
				state := map[string]string{"id": "*1"}
				switch typ := res.Schema[attr].Type; typ {
				case schema.TypeString:
					config, state[attr] = cty.StringVal("x"), "x"
				case schema.TypeBool:
					config, state[attr] = cty.True, "true"
				case schema.TypeInt:
					config, state[attr] = cty.NumberIntVal(1), "1"
				case schema.TypeSet:
					element, value, _ := minVersionElement(res.Schema[attr])
					config, state[attr+".#"], state[attr+".1"] = cty.SetVal([]cty.Value{element}), "1", value
				case schema.TypeList:
					element, value, _ := minVersionElement(res.Schema[attr])
					config, state[attr+".#"], state[attr+".0"] = cty.ListVal([]cty.Value{element}), "1", value
				default:
					t.Fatalf("%s.%s: no test value for a %s", name, attr, typ)
				}
				t.Run(name+"."+attr, func(t *testing.T) { f(t, res, attr, min, config, state) })
			}
			if !found {
				t.Errorf("no resource with the path %s has the attribute %s", path, attr)
			}
		}
	}
}

func TestMinVersionAttributes_schema(t *testing.T) {
	eachMinVersionAttribute(t, func(t *testing.T, res *schema.Resource, attr, min string, _ cty.Value, _ map[string]string) {
		s := res.Schema[attr]
		if !s.Optional || s.Default != nil {
			t.Errorf("Optional %v, Default %v: a value nobody configured must not be sent", s.Optional, s.Default)
		}
		if !strings.Contains(s.Description, min) {
			t.Errorf("the description does not name RouterOS %s: %q", min, s.Description)
		}
	})
}

// A configured attribute fails at plan on a release without it, and only there.
func TestMinVersionAttributes_plan(t *testing.T) {
	eachMinVersionAttribute(t, func(t *testing.T, res *schema.Resource, attr, min string, value cty.Value, _ map[string]string) {
		configured := map[string]cty.Value{attr: value}
		for _, tt := range []struct {
			version string
			config  map[string]cty.Value
			fails   bool
		}{
			{"7.24.8", configured, true},
			{"7.25.3", configured, min == "7.26"},
			{"7.24.8", nil, false},
			{"7.24.8", map[string]cty.Value{attr: cty.UnknownVal(value.Type())}, false},
			{min + "rc2", configured, false},
			{min, configured, false},
			{min + ".1", configured, false},
			{"", configured, false}, // not known: RouterOS decides
		} {
			setTestRouterOSVersion(t, tt.version)
			_, err := res.Diff(context.Background(), &terraform.InstanceState{
				ID:         "*1",
				Attributes: map[string]string{"id": "*1"},
				RawConfig:  rawConfigFor(res, tt.config),
			}, terraform.NewResourceConfigRaw(nil), nil)
			fails := err != nil && strings.Contains(err.Error(), attr+" needs RouterOS "+min+" or later")
			if fails != tt.fails || (err != nil && !fails) {
				t.Errorf("version %q, configured %v: got error %v, want an error: %v", tt.version, tt.config != nil, err, tt.fails)
			}
		}
	})
}

// A value the resource already has passes: routeros_version may be older than
// the router, ignore_changes = all puts every value of the state into the
// configuration, and terraform destroy plans too. A new value is refused.
func TestMinVersionAttributes_unchanged(t *testing.T) {
	eachMinVersionAttribute(t, func(t *testing.T, res *schema.Resource, attr, min string, value cty.Value, state map[string]string) {
		setTestRouterOSVersion(t, "7.24")
		for _, tt := range []struct {
			name   string
			before map[string]cty.Value
			attrs  map[string]string
			fails  bool
		}{
			{"unchanged", map[string]cty.Value{attr: value}, state, false},
			{"no value before", nil, map[string]string{"id": "*1"}, true},
		} {
			raw := map[string]interface{}{attr: "x"}
			_, _, element := minVersionElement(res.Schema[attr])
			switch res.Schema[attr].Type {
			case schema.TypeBool:
				raw[attr] = true
			case schema.TypeInt:
				raw[attr] = 1
			case schema.TypeList, schema.TypeSet:
				raw[attr] = []interface{}{element}
			}
			// The hash of an element is not 1, as in state.
			attrs := map[string]string{}
			for k, v := range tt.attrs {
				if k == attr+".1" {
					k = attr + "." + strconv.Itoa(schema.HashSchema(res.Schema[attr].Elem.(*schema.Schema))(element))
				}
				attrs[k] = v
			}
			_, err := res.Diff(context.Background(), &terraform.InstanceState{
				ID:         "*1",
				Attributes: attrs,
				RawState:   rawConfigFor(res, tt.before),
				RawConfig:  rawConfigFor(res, map[string]cty.Value{attr: value}),
			}, terraform.NewResourceConfigRaw(raw), nil)
			if fails := err != nil && strings.Contains(err.Error(), attr+" needs RouterOS "+min); fails != tt.fails {
				t.Errorf("%s: got error %v, want an error: %v", tt.name, err, tt.fails)
			}
		}
	})
}

// A false that the state does not have is a new value too, and so is another
// value than the one of the state.
func TestMinVersionAttributes_newValue(t *testing.T) {
	setTestRouterOSVersion(t, "7.24")
	res := Provider().ResourcesMap["routeros_interface_vlan"]
	const attr = "arp_accept"
	for _, tt := range []struct {
		state  cty.Value
		config bool
		fails  bool
	}{
		{cty.NullVal(cty.Bool), false, true},
		{cty.True, false, true},
		{cty.False, true, true},
		{cty.False, false, false},
	} {
		attrs := map[string]string{"id": "*1"}
		if !tt.state.IsNull() {
			attrs[attr] = strconv.FormatBool(tt.state.True())
		}
		_, err := res.Diff(context.Background(), &terraform.InstanceState{
			ID:         "*1",
			Attributes: attrs,
			RawState:   rawConfigFor(res, map[string]cty.Value{attr: tt.state}),
			RawConfig:  rawConfigFor(res, map[string]cty.Value{attr: cty.BoolVal(tt.config)}),
		}, terraform.NewResourceConfigRaw(map[string]interface{}{attr: tt.config}), nil)
		if (err != nil) != tt.fails {
			t.Errorf("%#v to %v: got error %v, want an error: %v", tt.state, tt.config, err, tt.fails)
		}
	}
}

// The value of the state in another spelling is no new value.
func TestMinVersionAttributes_otherSpelling(t *testing.T) {
	setTestRouterOSVersion(t, "7.24")
	for _, tt := range []struct {
		resource, attr, state, config string
		fails                         bool
	}{
		{"routeros_routing_igmp_proxy_interface", "query_interval", "2m5s", "125s", false},
		{"routeros_routing_igmp_proxy_interface", "query_interval", "2m5s", "130s", true},
		{"routeros_interface_bridge", "mlag_init_delay", "1m", "60s", false},
		{"routeros_interface_bridge", "mlag_init_delay", "1m", "61s", true},
		{"routeros_interface_vlan", "forced_mac_address", "02:00:00:00:0A:01", "02:00:00:00:0a:01", false},
		{"routeros_interface_vlan", "forced_mac_address", "02:00:00:00:0A:01", "02:00:00:00:0a:02", true},
	} {
		res := Provider().ResourcesMap[tt.resource]
		_, err := res.Diff(context.Background(), &terraform.InstanceState{
			ID:         "*1",
			Attributes: map[string]string{"id": "*1", tt.attr: tt.state},
			RawState:   rawConfigFor(res, map[string]cty.Value{tt.attr: cty.StringVal(tt.state)}),
			RawConfig:  rawConfigFor(res, map[string]cty.Value{tt.attr: cty.StringVal(tt.config)}),
		}, terraform.NewResourceConfigRaw(map[string]interface{}{tt.attr: tt.config}), nil)
		if (err != nil) != tt.fails {
			t.Errorf("%s %s to %s: got error %v, want an error: %v", tt.attr, tt.state, tt.config, err, tt.fails)
		}
	}
}

// The error names routeros_version first where the version comes from it.
func TestMinVersionError(t *testing.T) {
	setTestRouterOSVersion(t, "7.24")
	detected := minVersionError("arp_accept", "7.25").Error()
	routerOSVersionSet = true
	pinned := minVersionError("arp_accept", "7.25").Error()

	if strings.Contains(detected, "routeros_version") || !strings.Contains(detected, "the router has 7.24: remove arp_accept") {
		t.Errorf("version of the router: %s", detected)
	}
	fix, remove := strings.Index(pinned, "correct or remove routeros_version"), strings.Index(pinned, "remove arp_accept")
	if fix < 0 || remove < fix {
		t.Errorf("version of the setting: %s", pinned)
	}
	for _, msg := range []string{detected, pinned} {
		if !strings.Contains(msg, "arp_accept needs RouterOS 7.25 or later") ||
			!strings.Contains(msg, "terraform destroy -refresh=false") {
			t.Error(msg)
		}
	}
}

// The value read from the router is not sent back when the attribute is not
// configured: a router downgraded to a release without it would refuse it.
func TestMinVersionAttributes_sent(t *testing.T) {
	eachMinVersionAttribute(t, func(t *testing.T, res *schema.Resource, attr, min string, value cty.Value, state map[string]string) {
		setTestRouterOSVersion(t, min)
		for _, config := range []map[string]cty.Value{nil, {attr: value}} {
			item, _ := TerraformResourceDataToMikrotik(res.Schema, res.Data(&terraform.InstanceState{
				ID:         "*1",
				Attributes: state,
				RawConfig:  rawConfigFor(res, config),
			}))
			if v, sent := item[attributeFields(res.Schema)[attr]]; sent != (config != nil) {
				t.Errorf("configured %v: sent %v (%q)", config != nil, sent, v)
			}
		}
	})
}

// Removing an attribute from the configuration clears it on a release that has
// it, where the attribute works that way, and sends nothing to an older one. A
// routeros_version may be older than the router, so it does not stop that.
func TestMinVersionAttributes_removed(t *testing.T) {
	res := Provider().ResourcesMap["routeros_interface_vlan"]
	const attr = "forced_mac_address"
	for _, tt := range []struct {
		version   string
		set, sent bool
	}{
		{"7.24.8", false, false},
		{"7.24.8", true, true},
		{"7.25.3", false, true},
		{"", false, true},
	} {
		setTestRouterOSVersion(t, tt.version)
		routerOSVersionSet = tt.set
		state := &terraform.InstanceState{
			ID:         "*1",
			Attributes: map[string]string{"id": "*1", attr: "02:00:00:00:09:00"},
			RawConfig:  rawConfigFor(res, nil),
		}
		d, err := schema.InternalMap(res.Schema).Data(state, &terraform.InstanceDiff{
			Attributes: map[string]*terraform.ResourceAttrDiff{attr: {Old: "02:00:00:00:09:00", NewRemoved: true}},
			RawConfig:  rawConfigFor(res, nil),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !d.HasChange(attr) {
			t.Fatal("the test does not remove the attribute")
		}
		item, _ := TerraformResourceDataToMikrotik(res.Schema, d)
		_, set := item["forced-mac-address"]
		_, unset := item["!forced-mac-address"]
		if set || unset != tt.sent {
			t.Errorf("RouterOS %q, set %v: sent %v, want the unset sent: %v", tt.version, tt.set, item, tt.sent)
		}
	}
}

// Every configured attribute is named, and a CustomizeDiff the resource already
// has still runs.
func TestAddMinVersionDiffs(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	res := ResourceToolNetwatch()
	res.CustomizeDiff = func(context.Context, *schema.ResourceDiff, interface{}) error { return errors.New("its own check") }
	addMinVersionDiffs(map[string]*schema.Resource{"routeros_tool_netwatch": res})

	_, err := res.Diff(context.Background(), &terraform.InstanceState{
		ID:         "*1",
		Attributes: map[string]string{"id": "*1"},
		RawConfig: rawConfigFor(res, map[string]cty.Value{
			"sni": cty.StringVal("x"), "http_host": cty.StringVal("x"), "host": cty.StringVal("x"),
		}),
	}, terraform.NewResourceConfigRaw(nil), nil)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"its own check", "http_host needs RouterOS 7.26", "sni needs RouterOS 7.26"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is not in the error: %v", want, err)
		}
	}
}

// The error on a router without the attributes. The attributes themselves are
// tested with their resources.
func TestAccMinVersionAttributes_olderRelease(t *testing.T) {
	for _, tt := range []struct{ attr, min, config string }{
		{"dhcp_snooping_option82_policy", "7.26", `
resource "routeros_interface_bridge" "test" {
	name                          = "min-version"
	dhcp_snooping_option82_policy = "keep"
}`},
		{"lacp_strict", "7.26", `
resource "routeros_interface_bonding" "test" {
	name        = "min-version"
	mode        = "802.3ad"
	slaves      = ["ether3", "ether4"]
	lacp_strict = true
}`},
		{"check_certificate", "7.26", `
resource "routeros_interface_dot1x_client" "test" {
	interface         = "ether3"
	identity          = "min-version"
	eap_methods       = ["eap-peap", "eap-mschapv2"]
	check_certificate = "yes"
}`},
		{"address_lists", "7.26", `
resource "routeros_ipv6_pool" "test" {
	name          = "min-version"
	prefix        = "2001:db8::/56"
	prefix_length = 64
	address_lists = ["min-version"]
}`},
		{"thr_fail_count", "7.26", `
resource "routeros_tool_netwatch" "test" {
	name           = "min-version"
	host           = "127.0.0.1"
	thr_fail_count = 3
}`},
		{"forced_mac_address", "7.25", `
resource "routeros_interface_vlan" "test" {
	name               = "min-version"
	vlan_id            = 901
	interface          = "bridge"
	forced_mac_address = "02:00:00:00:09:01"
}`},
	} {
		for _, name := range testNames {
			t.Run(tt.attr+"/"+name, func(t *testing.T) {
				if testCheckMinVersion(t, tt.min) {
					t.Skipf("RouterOS %s and later have %s", tt.min, tt.attr)
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					Steps: []resource.TestStep{{
						Config:      providerConfig + tt.config,
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(tt.attr + " needs RouterOS " + regexp.QuoteMeta(tt.min)),
					}},
				})
			})
		}
	}
}

// newerMenus are the resources whose menu came with the release. No example of them works before.
var newerMenus = map[string]string{"routeros_interface_xfrm": "7.25"}

// A copied example works on long-term: a resource with an attribute of a newer release comes after another one of its
// kind, under a comment with the release.
func TestExamplesOfNewerAttributes(t *testing.T) {
	files, err := filepath.Glob("../examples/*/*/*.tf")
	if err != nil || len(files) < 250 {
		t.Fatalf("%d examples (%v)", len(files), err)
	}
	newer := 0
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		errs, n := newerInExample(string(b), newerMenus[filepath.Base(filepath.Dir(file))])
		for _, err := range errs {
			t.Errorf("%s: %v", strings.TrimPrefix(file, "../examples/"), err)
		}
		newer += n
	}
	if newer < 3 {
		t.Errorf("only %d resources with a newer attribute", newer)
	}
}

// newerInExample are the resources of an example that long-term refuses without a word about it, and the number of all
// that it refuses. The whole example can be for a newer release.
func newerInExample(example, since string) (errs []error, newer int) {
	f, diags := hclsyntax.ParseConfig([]byte(example), "example.tf", hcl.InitialPos)
	if diags.HasErrors() {
		return []error{diags}, 0
	}
	lines, before := strings.Split(example, "\n"), map[string]bool{}
	for _, b := range f.Body.(*hclsyntax.Body).Blocks {
		if b.Type != "resource" || len(b.Labels) != 2 {
			continue
		}
		name := b.Labels[0]
		res := Provider().ResourcesMap[name]
		if res == nil || res.Schema[MetaResourcePath] == nil {
			continue
		}
		var comment string
		for i := b.TypeRange.Start.Line - 2; i >= 0 && strings.HasPrefix(lines[i], "#"); i-- {
			comment += lines[i] + "\n"
		}
		found := false
		for attr, min := range minVersionAttributes[res.Schema[MetaResourcePath].Default.(string)] {
			if b.Body.Attributes[attr] == nil || min == since {
				continue
			}
			found = true
			if !strings.Contains(comment, "RouterOS "+min+" and later") {
				errs = append(errs, fmt.Errorf("%s.%s: %s needs a comment \"RouterOS %s and later\" above the resource", name, b.Labels[1], attr, min))
			}
			if !before[name] {
				errs = append(errs, fmt.Errorf("%s.%s: %s needs RouterOS %s: show a %s without it first", name, b.Labels[1], attr, min, name))
			}
		}
		if found {
			newer++
		} else {
			before[name] = true
		}
	}
	return errs, newer
}

func TestNewerInExample(t *testing.T) {
	const plain, key = "resource \"routeros_mpls_ldp\" \"a\" {\n}\n\n", "resource \"routeros_mpls_ldp\" \"b\" {\n  tcp_md5_key = \"x\"\n}\n"
	for example, want := range map[string]int{
		plain: 0, plain + "# RouterOS 7.26 and later: a key.\n" + key: 0, plain + "# RouterOS 7.26 and later:\n# a key.\n" + key: 0,
		plain + key: 1, plain + "# RouterOS 7.25 and later\n" + key: 1, plain + "# RouterOS 7.26 and later\n\n" + key: 1,
		"# RouterOS 7.26 and later\n" + key: 1, key: 2, "resource {": 1,
	} {
		if errs, _ := newerInExample(example, "7.25"); len(errs) != want {
			t.Errorf("%d errors, want %d: %v\n%s", len(errs), want, errs, example)
		}
	}
	if errs, _ := newerInExample(key, "7.26"); len(errs) > 0 {
		t.Errorf("an example of a menu that came with the release: %v", errs)
	}
}

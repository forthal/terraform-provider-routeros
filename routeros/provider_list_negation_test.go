package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestNegatable(t *testing.T) {
	for _, c := range []struct {
		values []interface{}
		wire   string
		read   []string // as values when nil
	}{
		{[]interface{}{"a"}, "a", nil},
		{[]interface{}{"a", "b"}, "a,b", nil},
		{[]interface{}{"!a"}, "!a", nil},
		{[]interface{}{"!a", "!b"}, "!a,b", nil},
		{[]interface{}{"tue", "8h-16h", "mon"}, "8h-16h,tue,mon", []string{"8h-16h", "tue", "mon"}},
		{[]interface{}{"!mon", "!8h-16h"}, "!8h-16h,mon", []string{"!8h-16h", "!mon"}},
		{[]interface{}{"!hop", "!dst:contains"}, "!hop,dst:contains", nil},
	} {
		if got := joinNegatable(c.values); got != c.wire {
			t.Errorf("joinNegatable(%q) = %q, want %q", c.values, got, c.wire)
		}
		want := c.read
		if want == nil {
			for _, v := range c.values {
				want = append(want, v.(string))
			}
		}
		if got := splitNegatable(c.wire); !slices.Equal(got, want) {
			t.Errorf("splitNegatable(%q) = %q, want %q", c.wire, got, want)
		}
	}
}

// A rule goes to the router with one "!" and comes back with one per value;
// hotspot keeps the "!" of each value.
func TestNegatedFieldsSerialize(t *testing.T) {
	r := ResourceIPFirewallFilter()
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{})
	d.SetId("*1")
	if diags := MikrotikResourceDataToTerraform(MikrotikItem{".id": "*1", "chain": "forward",
		"connection-state": "!established,related", "dst-port": "80,443", "hotspot": "from-client,!auth"}, r.Schema, d); diags.HasError() {
		t.Fatal(diags)
	}
	for attr, want := range map[string][]string{
		"connection_state": {"!established", "!related"},
		"dst_port":         {"443", "80"},
		"hotspot":          {"!auth", "from-client"},
	} {
		var got []string
		for _, v := range d.Get(attr).(*schema.Set).List() {
			got = append(got, v.(string))
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s read as %q, want %q", attr, got, want)
		}
	}
	d, err := schema.InternalMap(r.Schema).Data(d.State(), &sdkterraform.InstanceDiff{RawConfig: rawConfigFor(r, map[string]cty.Value{
		"connection_state": cty.SetVal([]cty.Value{cty.StringVal("!established"), cty.StringVal("!related")}),
		"hotspot":          cty.SetVal([]cty.Value{cty.StringVal("!auth"), cty.StringVal("from-client")}),
	})})
	if err != nil {
		t.Fatal(err)
	}
	item, _ := TerraformResourceDataToMikrotik(r.Schema, d)
	if v := item["connection-state"]; v != "!established,related" && v != "!related,established" {
		t.Errorf("connection-state sent as %q", v)
	}
	if v := item["hotspot"]; v != "!auth,from-client" && v != "from-client,!auth" {
		t.Errorf("hotspot sent as %q", v)
	}
}

// What RouterOS refuses fails at validate and plan, with the form to write; a
// value that is not known yet is no error.
func TestNegatableListsValidate(t *testing.T) {
	const unknown = "?"
	filter, filter6, queue := "routeros_ip_firewall_filter", "routeros_ipv6_firewall_filter", "routeros_queue_simple"
	for _, c := range []struct {
		resource, attr string
		values         []string // nil: null
		want           string   // in the error; empty: no error
	}{
		{filter, "connection_state", []string{"established", "related"}, ""},
		{filter, "connection_state", []string{"!established", "!related"}, ""},
		{filter, "connection_state", []string{"!established", "related"}, `connection_state = ["!established", "!related"]`},
		{"routeros_ipv6_firewall_nat", "dst_port", []string{"!80", "443"}, "in front of every value"},
		{"routeros_ip_hotspot_walled_garden", "dst_port", []string{"!80", "443"}, "in front of every value"},
		{filter, "hotspot", []string{"!auth", "from-client"}, ""},
		{filter, "dst_port", []string{"!80", unknown}, ""},
		{filter, "dst_port", []string{}, ""},
		{filter, "dst_port", nil, ""},
		{filter, "time", []string{"tue", "8h-16h", "mon"}, ""},
		{filter, "time", []string{"!8h-16h", "!mon"}, ""},
		{filter, "time", []string{}, ""},
		{filter, "time", []string{"!8h-16h", "mon"}, `time = ["!8h-16h", "!mon"]`},
		{filter, "time", []string{"mon", "tue"}, "days without the hours"},
		{filter6, "time", []string{"8h-16h"}, "hours without a day"},
		{queue, "time", []string{"mon"}, "days without the hours"},
		{queue, "time", []string{"8h-16h"}, "hours without a day"},
		{queue, "time", []string{"8h-10h", "12h-14h", "mon"}, "more than one range"},
		{filter, "time", []string{"mon", unknown}, ""},
		{filter, "time", []string{"8h-16h", unknown}, ""},
		{filter, "time", []string{"8h-10h", "12h-14h", unknown}, "more than one range"},
		{filter, "time", []string{"8h-16h", "monday"}, "neither hours"},
		{filter, "time", []string{"8h", "mon"}, "neither hours"},
		{filter6, "headers", []string{"hop", "dst"}, ""},
		{filter6, "headers", []string{"hop", "dst:contains"}, ""},
		{filter6, "headers", []string{"!hop", "!dst:contains"}, ""},
		{filter6, "headers", []string{"!hop", "dst"}, `headers = ["!hop", "!dst"]`},
		{filter6, "headers", []string{"hop:exact", "dst:exact"}, "before the last value"},
		{filter6, "headers", []string{"hop:exact", "dst"}, "before the last value"},
		{filter6, "headers", []string{unknown, "dst:exact"}, ""},
	} {
		t.Run(fmt.Sprintf("%s/%s/%s", c.resource, c.attr, strings.Join(c.values, ",")), func(t *testing.T) {
			r := Provider().ResourcesMap[c.resource]
			ty := r.CoreConfigSchema().ImpliedType()
			value := cty.NullVal(ty.AttributeType(c.attr))
			if c.values != nil {
				elems := make([]cty.Value, len(c.values))
				for i, v := range c.values {
					elems[i] = cty.StringVal(v)
					if v == unknown {
						elems[i] = cty.UnknownVal(cty.String)
					}
				}
				switch isSet := ty.AttributeType(c.attr).IsSetType(); {
				case isSet && len(elems) == 0:
					value = cty.SetValEmpty(cty.String)
				case isSet:
					value = cty.SetVal(elems)
				default:
					value = cty.ListVal(elems)
				}
			}
			config := rawConfigFor(r, map[string]cty.Value{c.attr: value})
			var resp schema.ValidateResourceConfigFuncResponse
			for _, f := range r.ValidateRawResourceConfigFuncs {
				f(context.Background(), schema.ValidateResourceConfigFuncRequest{RawConfig: config}, &resp)
			}
			var got []string
			for _, d := range resp.Diagnostics {
				got = append(got, d.Summary+": "+d.Detail)
			}
			for _, v := range c.values {
				if v == unknown {
					continue
				}
				_, errs := r.Schema[c.attr].Elem.(*schema.Schema).ValidateFunc(v, c.attr)
				for _, err := range errs {
					got = append(got, err.Error())
				}
			}
			all := strings.Join(got, "\n")
			if c.want == "" && all != "" || !strings.Contains(all, c.want) {
				t.Errorf("errors %q, want %q", all, c.want)
			}
		})
	}
	resp := schema.ValidateResourceConfigFuncResponse{}
	r := Provider().ResourcesMap[filter]
	for _, f := range r.ValidateRawResourceConfigFuncs {
		f(context.Background(), schema.ValidateResourceConfigFuncRequest{RawConfig: rawConfigFor(r, map[string]cty.Value{
			"time": cty.UnknownVal(cty.Set(cty.String))})}, &resp)
	}
	if resp.Diagnostics.HasError() {
		t.Errorf("a list that is not known: %v", resp.Diagnostics)
	}
}

// The state "!a,b" of a release becomes ["!a", "!b"]; a hotspot matcher keeps
// the "!" of each value.
func TestNegatedStateUpgrade(t *testing.T) {
	server := schema.NewGRPCProviderServer(Provider())
	for _, c := range []struct {
		resource, attr, state string
		version               int64
		want                  []string
	}{
		{"routeros_ip_firewall_filter", "connection_state", "!established,related", 1, []string{"!established", "!related"}},
		{"routeros_ip_firewall_filter", "connection_state", "!established,related", 0, []string{"!established", "!related"}},
		{"routeros_ip_firewall_filter", "dst_port", "!80", 1, []string{"!80"}},
		{"routeros_ip_firewall_filter", "dst_port", "80,443", 1, []string{"443", "80"}},
		{"routeros_ip_firewall_filter", "hotspot", "!auth,from-client", 1, []string{"!auth", "from-client"}},
		{"routeros_ip_firewall_filter", "time", "!8h-16h,mon", 1, []string{"!8h-16h", "!mon"}},
		{"routeros_ipv6_firewall_filter", "headers", "!hop,dst:contains", 1, []string{"!hop", "!dst:contains"}},
		{"routeros_ip_hotspot_walled_garden", "dst_port", "!443,80", 0, []string{"!443", "!80"}},
		{"routeros_queue_simple", "time", "!8h-16h,mon", 0, []string{"!8h-16h", "!mon"}},
	} {
		t.Run(fmt.Sprintf("%s/%s/v%d/%s", c.resource, c.attr, c.version, c.state), func(t *testing.T) {
			js, _ := json.Marshal(map[string]string{"id": "*1", c.attr: c.state})
			resp, err := server.UpgradeResourceState(context.Background(), &tfprotov5.UpgradeResourceStateRequest{
				TypeName: c.resource, Version: c.version, RawState: &tfprotov5.RawState{JSON: js}})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range resp.Diagnostics {
				t.Fatalf("%s: %s", d.Summary, d.Detail)
			}
			r := Provider().ResourcesMap[c.resource]
			got := upgradedStringList(t, resp.UpgradedState, r.CoreConfigSchema().ImpliedType(), c.attr, "")
			want := slices.Clone(c.want)
			if r.Schema[c.attr].Type == schema.TypeSet {
				slices.Sort(got)
				slices.Sort(want)
			}
			if !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestNormalizeHeaders(t *testing.T) {
	for _, c := range []struct {
		a, b []interface{}
		same bool
	}{
		{[]interface{}{"dst", "hop:exact"}, []interface{}{"hop", "dst:exact"}, true},
		{[]interface{}{"!dst", "!hop:exact"}, []interface{}{"!hop", "!dst:exact"}, true},
		{[]interface{}{"hop", "hop:exact"}, []interface{}{"hop:exact"}, true},
		{[]interface{}{"hop:exact"}, []interface{}{"hop:contains"}, false},
		{[]interface{}{"hop:exact"}, []interface{}{"!hop:exact"}, false},
		{[]interface{}{"hop"}, nil, false},
	} {
		if got := normalizeHeaders(c.a) == normalizeHeaders(c.b); got != c.same {
			t.Errorf("%q and %q: same = %v, want %v", c.a, c.b, got, c.same)
		}
	}
}

// testCheckRouterItemNegated checks a list on the router, in any order, with
// the "!" on every value as in a configuration.
func testCheckRouterItemNegated(address, path, arg string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(address, path, &item)(s); err != nil {
			return err
		}
		got := splitNegatable(item[arg])
		if strings.Contains(strings.TrimPrefix(item[arg], "!"), "!") {
			return fmt.Errorf("%s: %s on the router is %q, with more than one !", address, arg, item[arg])
		}
		slices.Sort(got)
		want = slices.Clone(want)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("%s: %s on the router is %q, want %q", address, arg, item[arg], want)
		}
		return nil
	}
}

// The matchers negated, over the API and REST; the framework plans again
// after each step and fails when that is not empty.
func TestAccFirewallNegatedLists(t *testing.T) {
	for _, r := range []struct{ resource, path, chain, action, more string }{
		{"routeros_ip_firewall_filter", "/ip/firewall/filter", "forward", "accept", `connection_state = ["!related", "!established"]`},
		{"routeros_ip_firewall_mangle", "/ip/firewall/mangle", "prerouting", "passthrough", `connection_state = ["!related", "!established"]`},
		{"routeros_ip_firewall_nat", "/ip/firewall/nat", "dstnat", "accept", ""},
		{"routeros_ip_firewall_raw", "/ip/firewall/raw", "prerouting", "accept", ""},
		{"routeros_ipv6_firewall_filter", "/ipv6/firewall/filter", "forward", "accept", `headers = ["!hop", "!dst:contains"]`},
		{"routeros_ipv6_firewall_mangle", "/ipv6/firewall/mangle", "prerouting", "passthrough", `connection_state = ["!related", "!established"]`},
		{"routeros_ipv6_firewall_nat", "/ipv6/firewall/nat", "dstnat", "accept", ""},
	} {
		for _, name := range testNames {
			t.Run(strings.TrimPrefix(r.resource, "routeros_")+"/"+name, func(t *testing.T) {
				address := r.resource + ".test"
				config := func(attrs string) string {
					return fmt.Sprintf(`%s
resource %q "test" {
	chain    = %q
	action   = %q
	protocol = "tcp"
	comment  = "t046-negated"
	disabled = true
	%s
}
`, providerConfig, r.resource, r.chain, r.action, attrs)
				}
				checks := []resource.TestCheckFunc{
					testCheckRouterItemNegated(address, r.path, "dst-port", "!443", "!1000-2000"),
					testCheckRouterItemNegated(address, r.path, "src-address-type", "!local", "!unicast"),
					testCheckRouterItemNegated(address, r.path, "time", "!8h-16h30m", "!mon", "!sun"),
				}
				if strings.Contains(r.more, "connection_state") {
					checks = append(checks, testCheckRouterItemNegated(address, r.path, "connection-state", "!established", "!related"))
				}
				if strings.Contains(r.more, "headers") {
					checks = append(checks, testCheckRouterItemNegated(address, r.path, "headers", "!hop", "!dst:contains"))
				}
				steps := []resource.TestStep{
					{
						Config: config(`dst_port = ["!443", "!1000-2000"]
	src_address_type = ["!unicast", "!local"]
	time = ["!mon", "!sun", "!08:00:00-16:30:00"]
	` + r.more),
						Check: resource.ComposeAggregateTestCheckFunc(checks...),
					},
					{
						// The days in another order: RouterOS sorts them, and nothing changes.
						Config: config(`dst_port = ["!1000-2000", "!443"]
	src_address_type = ["!local", "!unicast"]
	time = ["!8h-16h30m", "!sun", "!mon"]
	` + r.more),
						PlanOnly: true,
					},
					{
						Config:      config(`time = ["mon", "tue"]`),
						ExpectError: regexp.MustCompile(`days without the hours`),
					},
					{
						Config: config(`dst_port = ["443", "1000-2000"]
	time = ["8h-16h", "mon"]`),
						Check: resource.ComposeAggregateTestCheckFunc(
							testCheckRouterItemNegated(address, r.path, "dst-port", "443", "1000-2000"),
							testCheckRouterItemNegated(address, r.path, "time", "8h-16h", "mon"),
							testCheckRouterNoFields(address, r.path, "src-address-type", "connection-state", "headers"),
						),
					},
				}
				if strings.Contains(r.more, "headers") {
					// RouterOS sorts the names and keeps the mode at the end.
					steps = append(steps, resource.TestStep{
						Config: config(`headers = ["dst", "hop:exact"]`),
						Check:  testCheckRouterItemNegated(address, r.path, "headers", "hop", "dst:exact"),
					})
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProviderFactories: testAccProviderFactories,
					CheckDestroy:      testCheckResourceDestroy(r.path, r.resource),
					Steps:             steps,
				})
			})
		}
	}
}

// A rule the last release created, with strings, plans no change as lists.
func TestAccFirewallListsUpgradeFromRelease(t *testing.T) {
	rule := func(attrs string) string {
		return providerConfig + `
resource "routeros_ip_firewall_filter" "test" {
	chain    = "forward"
	action   = "accept"
	protocol = "tcp"
	disabled = true
	comment  = "t046-upgrade"
	` + attrs + `
}
`
	}
	const address, path = "routeros_ip_firewall_filter.test", "/ip/firewall/filter"
	testAccListUpgradeFromRelease(t, path, "routeros_ip_firewall_filter",
		rule(`connection_state = "!established,related"
	dst_port = "80,443"
	hotspot = "from-client,!auth"
	time = "8h-16h,mon,tue"`),
		rule(`connection_state = ["!established", "!related"]
	dst_port = ["80", "443"]
	hotspot = ["!auth", "from-client"]
	time = ["mon", "tue", "8h-16h"]`),
		rule(`connection_state = ["!established", "!related", "!new"]
	dst_port = ["80"]`),
		resource.ComposeAggregateTestCheckFunc(
			testCheckRouterItemNegated(address, path, "connection-state", "!established", "!new", "!related"),
			testCheckRouterItemNegated(address, path, "dst-port", "80"),
			testCheckRouterNoFields(address, path, "hotspot", "time"),
		))
}

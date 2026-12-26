package routeros

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// leftOut is what the plan does with an attribute removed from the
// configuration.
type leftOut int

const (
	removes  leftOut = iota // removes the value
	keeps                   // keeps the value of the router
	defaults                // sets the Default
)

// comparedValues has pairs (router, configuration) of an attribute that are the
// same and pairs that are not, and what the plan does without the attribute.
type comparedValues struct {
	same, other [][2]string
	leftOut     leftOut
}

// normalisedAttributes has the attributes that RouterOS reads back in another
// form than written, with pairs that are the same and pairs that are not:
// router, configuration. The values of the router in same are what RouterOS
// 7.24.8, 7.25.3 and 7.26rc2 read back (tools/schema_changes/lists).
var normalisedAttributes = map[string]map[string]comparedValues{
	"/container": {
		"layer_dir": {same: containerDirs, other: otherContainerDirs, leftOut: keeps},
		"root_dir":  {same: containerDirs, other: otherContainerDirs, leftOut: keeps}},
	"/container/config": {
		"layer_dir": {same: containerDirs, other: otherContainerDirs},
		"tmpdir":    {same: containerDirs, other: otherContainerDirs}},
	"/interface/ethernet": {"bandwidth": {
		same:    [][2]string{{"10M/unlimited", "10M"}, {"10M/unlimited", "10M/unlimited"}, {"10M/5M", "10M/5M"}},
		other:   [][2]string{{"10M/unlimited", "5M"}, {"10M/unlimited", "10M/5M"}, {"unlimited/unlimited", "10M"}, {"10M/5M", "10M"}},
		leftOut: keeps}},
	"/interface/vxlan/vteps": {"remote_ip": {
		same: [][2]string{{"2001:db8::1", "2001:DB8:0:0:0:0:0:1"}, {"2001:db8::1", "2001:0db8::0001"},
			{"192.0.2.1", "::ffff:192.0.2.1"}, {"192.0.2.1", "192.0.2.1"}},
		other: [][2]string{{"2001:db8::1", "2001:db8::2"}, {"192.0.2.1", "2001:db8::1"}}}},
	"/ip/traffic-flow/target": {
		"dst_address": {same: flowAddresses, other: otherFlowAddresses},
		"src_address": {same: flowAddresses, other: otherFlowAddresses, leftOut: keeps}},
	"/ip/address": {"address": {
		same:  [][2]string{{"192.0.2.1/32", "192.0.2.1"}, {"192.0.2.1/32", "192.0.2.1/32"}, {"192.0.2.1/24", "192.0.2.1/24"}},
		other: [][2]string{{"192.0.2.1/32", "192.0.2.2"}, {"192.0.2.1/32", "192.0.2.1/24"}}}},
	"/ip/hotspot/profile": {
		"html_directory": {
			same: [][2]string{{"flash/hotspot", "hotspot"}, {"hotspot", "hotspot"}, {"flash/hotspot", "flash/hotspot"}},
			other: [][2]string{{"flash/hotspot", "hotspot2"}, {"hotspot", "flash/hotspot"}, {"flash/a/hotspot", "hotspot"},
				{"usb1/hotspot", "hotspot"}},
			leftOut: keeps},
		"html_directory_override": {
			same:  [][2]string{{"flash/hotspot", "hotspot"}, {"usb1/hotspot", "usb1/hotspot"}},
			other: [][2]string{{"flash/hotspot", "usb1/hotspot"}}},
		"http_proxy": {
			same:    [][2]string{{"192.0.2.1:0", "192.0.2.1"}, {"192.0.2.1:8080", "192.0.2.1:8080"}},
			other:   [][2]string{{"192.0.2.1:8080", "192.0.2.1:0"}, {"192.0.2.11:0", "192.0.2.1"}, {"192.0.2.1:0", "192.0.2.2"}, {"192.0.2.1:0", "192.0.2.1:80"}, {"192.0.2.1:8080", "192.0.2.1"}},
			leftOut: keeps}},
	"/ip/smb/shares": {"directory": {
		same:  [][2]string{{"/share", "share"}, {"/share", "/share"}, {"/usb1/share", "usb1/share"}},
		other: [][2]string{{"/share", "share2"}, {"/usb1/share", "share"}, {"/", "share"}}}},
	"/ip/socks/users": {"rate_limit": {
		same: [][2]string{{"64k/64k", "64000"}, {"64k/64k", "64k"}, {"64k/64k", "64k/64k"}, {"64k/64k", "64000/64k"},
			{"64k/32k", "64k/32000"}, {"1M/1M", "1000k"}},
		other: [][2]string{{"64k/32k", "64k"}, {"64k/64k", "64k/32k"}, {"64k/32k", "32k/64k"}, {"64k/64k", "128k"},
			{"64k/64k", "64k/64k 128k/128k"}}}},
	"/ip/settings": {"icmp_rate_mask": {
		same:    [][2]string{{"0x1818", "0x1818"}, {"0x1818", "6168"}, {"0x1", "1"}, {"0xFF", "0xff"}, {"0xA", "010"}},
		other:   [][2]string{{"0x1818", "1818"}, {"0x1", "2"}},
		leftOut: keeps}},
	"/ppp/profile": {"queue_type": {
		same: [][2]string{{"ethernet-default/default-small", "ethernet-default"}, {"a/b", "a/b"},
			{"default-small/default-small", "default-small"}},
		other: [][2]string{{"ethernet-default/ethernet-default", "ethernet-default/default-small"}, {"a/default-small", "b"}, {"a/b", "b/a"}, {"a/b", "a"}}}},
	"/queue/simple": {
		"bucket_size": {
			same:    [][2]string{{"0.2/0.1", "0.2"}, {"0.2/0.3", "0.2/0.3"}},
			other:   [][2]string{{"0.2/0.3", "0.2/0.1"}, {"0.1/0.1", "0.2"}, {"0.2/0.3", "0.2"}},
			leftOut: keeps},
		"burst_limit":     {same: queueRates, other: otherQueueRates, leftOut: keeps},
		"burst_threshold": {same: queueRates, other: otherQueueRates, leftOut: keeps},
		"limit_at":        {same: queueRates, other: otherQueueRates, leftOut: keeps},
		"max_limit":       {same: queueRates, other: otherQueueRates, leftOut: keeps},
		"burst_time": {
			same:    [][2]string{{"10s/0s", "10s"}, {"10s/0s", "10"}, {"1m/1m", "60/60s"}, {"10s/0s", "10/0"}},
			other:   [][2]string{{"10s/10s", "10s/0s"}, {"10s/0s", "20s"}, {"10s/0s", "10s/5s"}, {"10s/10s", "10"}, {"10s/5s", "0s"}},
			leftOut: keeps},
		"priority": {
			same:    [][2]string{{"1/8", "1"}, {"8/8", "8"}, {"1/2", "1/2"}},
			other:   [][2]string{{"1/1", "1/8"}, {"1/1", "1"}, {"8/8", "1"}, {"1/2", "2/1"}},
			leftOut: keeps},
		"queue": {
			same:    [][2]string{{"ethernet-default/default-small", "ethernet-default"}, {"a/b", "a/b"}},
			other:   [][2]string{{"a/a", "a/default-small"}, {"a/a", "a"}, {"a/default-small", "b"}, {"b/a", "a"}},
			leftOut: keeps}},
	"/tool/sniffer": {"streaming_server": {
		same:    [][2]string{{"192.0.2.1:37008", "192.0.2.1"}, {"192.0.2.1:9000", "192.0.2.1:9000"}},
		other:   [][2]string{{"192.0.2.1:9000", "192.0.2.1:37008"}, {"192.0.2.1:9000", "192.0.2.1"}, {"192.0.2.1:37008", "192.0.2.2"}},
		leftOut: keeps}},
	"/zerotier/controller": {"ip6_range": {
		same: [][2]string{{"2001:db8::1-", "2001:db8::1"}, {"2001:db8::1-2001:db8::9", "2001:DB8::1-2001:db8:0::9"}},
		other: [][2]string{{"2001:db8::1-", "2001:db8::2"}, {"2001:db8::1-2001:db8::9", "2001:db8::1"},
			{"2001:db8::1-", "2001:db8::1-2001:db8::9"}}}},
	"/ipv6/nd": {
		"ra_interval": {
			same:    [][2]string{{"3m20s-10m", "200s-600s"}, {"3m20s-10m", "200-600"}, {"20s-1m", "20s-1m"}},
			other:   [][2]string{{"3m20s-10m", "200s-601s"}, {"3m20s-10m", "100s-600s"}, {"3m20s-10m", "200s"}},
			leftOut: defaults},
		"ra_lifetime": {
			same:    [][2]string{{"none", "0s"}, {"none", "0"}, {"none", "none"}, {"30m", "1800"}},
			other:   [][2]string{{"none", "30m"}, {"30m", "0s"}, {"30m", "none"}},
			leftOut: defaults}},
}

var (
	// The probe has only the first form; the others were measured for root-dir and layer-dir.
	containerDirs = [][2]string{{"/usb1/app", "usb1/app"}, {"/usb1/app", "/usb1/app"}, {"/usb1/app", "usb1/app/"},
		{"/usb1/app", "//usb1//app"}}
	otherContainerDirs = [][2]string{{"/usb1/app", "usb1/app2"}, {"/usb1/app", "usb1"}, {"/usb1/app", "/app"}, {"/usb1/app", "/"}}

	flowAddresses = [][2]string{{"2001:db8::1", "2001:DB8:0:0:0:0:0:1"}, {"2001:db8::1", "2001:0db8::0001"},
		{"::ffff:192.0.2.1", "::FFFF:c000:201"}, {"192.0.2.1", "192.0.2.1"}}
	otherFlowAddresses = [][2]string{{"2001:db8::1", "2001:db8::2"}, {"::ffff:192.0.2.1", "192.0.2.1"}, {"192.0.2.1", "2001:db8::1"}}
	queueRates         = [][2]string{{"10000000/0", "10M"}, {"1/0", "1"}, {"10000000/5000000", "10M/5M"}, {"0/0", "0"},
		{"10000000/5000000", "10M,5M"}}
	otherQueueRates = [][2]string{{"10000000/5000000", "10M/0"}, {"10000000/5000000", "10M"}, {"10000000/5000000", "0"}, {"0/5000000", "0"}, {"10000000/0", "5M"}, {"5000000/10000000", "10M"}, {"10000000/0", "10M/5M"}}
)

func TestNormalisedAttributes(t *testing.T) {
	testComparedValues(t, normalisedAttributes)
}

func testComparedValues(t *testing.T, table map[string]map[string]comparedValues) {
	t.Helper()
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	seen := map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		ty := r.CoreConfigSchema().ImpliedType()
		for key, c := range table[path] {
			if r.Schema[key] == nil {
				continue // of another resource of this menu
			}
			seen[path+" "+key] = true
			check := func(router string, config, want cty.Value) {
				t.Helper()
				state := nullAttributes(ty)
				state["id"], state[key] = cty.StringVal("*1"), cty.StringVal(router)
				if got := planAttribute(t, server, name, ty, cty.ObjectVal(state), key, config); !got.RawEquals(want) {
					t.Errorf("%s: %s = %q on the router, configuration %#v: planned %#v, want %#v", name, key, router,
						config, got, want)
				}
			}
			for _, v := range c.same {
				check(v[0], cty.StringVal(v[1]), cty.StringVal(v[0]))
			}
			// The empty value of the router is a change too: a create sends
			// what the plan shows.
			for _, v := range append(c.other, [2]string{"", c.same[0][1]}) {
				check(v[0], cty.StringVal(v[1]), cty.StringVal(v[1]))
			}
			if r.Schema[key].Required {
				continue
			}
			want := map[leftOut]cty.Value{removes: cty.NullVal(cty.String), keeps: cty.StringVal(c.other[0][0])}
			if def, ok := r.Schema[key].Default.(string); ok {
				want[defaults] = cty.StringVal(def)
			}
			check(c.other[0][0], cty.NullVal(cty.String), want[c.leftOut])
		}
	}
	for path, attrs := range table {
		for key := range attrs {
			if !seen[path+" "+key] {
				t.Errorf("no resource has %s %s", path, key)
			}
		}
	}
}

// A value without its second part is sent with the one that a new item gets, on
// a create and on an update: one apply is enough, and both give the same.
func TestShortFormSent(t *testing.T) {
	queue := map[string]string{"name": "q"}
	for _, c := range []struct {
		resource       string
		required       map[string]string
		attr, old, new string
		sent           string
	}{
		{"routeros_queue_simple", queue, "max_limit", "10000000/5000000", "0", "0/0"},
		{"routeros_queue_simple", queue, "max_limit", "10000000/5000000", "10M", "10M/0"},
		{"routeros_queue_simple", queue, "max_limit", "10000000/5000000", "20M/1M", "20M/1M"},
		{"routeros_queue_simple", queue, "max_limit", "10000000/5000000", "20M,1M", "20M,1M"},
		{"routeros_queue_simple", queue, "limit_at", "2/1", "2", "2/0"},
		{"routeros_queue_simple", queue, "burst_limit", "2/1", "2", "2/0"},
		{"routeros_queue_simple", queue, "burst_threshold", "2/1", "2", "2/0"},
		{"routeros_queue_simple", queue, "burst_time", "10s/5s", "10s", "10s/0s"},
		{"routeros_queue_simple", queue, "bucket_size", "0.2/0.3", "0.2", "0.2/0.1"},
		{"routeros_queue_simple", queue, "priority", "1/2", "1", "1/8"},
		{"routeros_queue_simple", queue, "queue", "default/default", "default", "default/default-small"},
		{"routeros_ppp_profile", queue, "queue_type", "default/default", "default", "default/default-small"},
		{"routeros_ip_socks_users", map[string]string{"name": "u", "password": "p"}, "rate_limit", "64k/32k", "64000", "64000/64000"},
		{"routeros_ip_socks_users", map[string]string{"name": "u", "password": "p"}, "rate_limit", "64k/64k", "64k/32k", "64k/32k"},
		{"routeros_ip_hotspot_profile", queue, "http_proxy", "192.0.2.1:8080", "192.0.2.1", "192.0.2.1:0"},
		{"routeros_ip_address", map[string]string{"interface": "ether4"}, "address", "192.0.2.2/32", "192.0.2.1", "192.0.2.1/32"},
		{"routeros_system_routerboard_button_reset", nil, "hold_time", "10s..30s", "10s", "10s..1m"},
		{"routeros_system_routerboard_button_mode", nil, "hold_time", "10s..30s", "10s", "10s..1m"},
		{"routeros_system_routerboard_button_wps", nil, "hold_time", "10s..30s", "10s", "10s..1m"},
		{"routeros_tool_sniffer", nil, "streaming_server", "192.0.2.1:9000", "192.0.2.1", "192.0.2.1:37008"},
		{"routeros_tool_sniffer", nil, "filter_ip_address", "192.0.2.1/24", "192.0.2.1", "192.0.2.1/32"},
		{"routeros_tool_sniffer", nil, "filter_mac_address", "02:00:00:00:01:0A/FF:FF:FF:00:00:00", "02:00:00:00:01:0a", "02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF"},
		{"routeros_tool_sniffer", nil, "filter_src_ip_address", "192.0.2.1/24", "192.0.2.1", "192.0.2.1/32"},
		{"routeros_tool_sniffer", nil, "filter_src_mac_address", "02:00:00:00:01:0A/FF:FF:FF:00:00:00", "02:00:00:00:01:0a", "02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF"},
		{"routeros_tool_sniffer", nil, "filter_dst_ip_address", "192.0.2.1/24", "192.0.2.1", "192.0.2.1/32"},
		{"routeros_tool_sniffer", nil, "filter_dst_mac_address", "02:00:00:00:01:0A/FF:FF:FF:00:00:00", "02:00:00:00:01:0a", "02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF"},
		{"routeros_tool_sniffer", nil, "filter_ip_address", "192.0.2.1/24,192.0.2.7/32", "192.0.2.7,192.0.2.1,198.51.100.0/24", "192.0.2.1/32,192.0.2.7/32,198.51.100.0/24"},
		{"routeros_tool_sniffer", nil, "filter_ip_address", "192.0.2.1/24", "192.0.2.1,192.0.2.1/32", "192.0.2.1/32"},
		{"routeros_tool_sniffer", nil, "filter_mac_address", "02:00:00:00:01:0A/FF:FF:FF:00:00:00", "02:00:00:00:01:0B/FF:FF:FF:00:00:00,02:00:00:00:01:0A", "02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF,02:00:00:00:01:0B/FF:FF:FF:00:00:00"},
		{"routeros_interface_ethernet", map[string]string{"factory_name": "ether4", "name": "ether4"}, "bandwidth", "10M/5M", "10M", "10M/unlimited"},
	} {
		field := SnakeToKebab(c.attr)
		state, config := maps.Clone(c.required), maps.Clone(c.required)
		if state == nil {
			state, config = map[string]string{}, map[string]string{}
		}
		state["id"], state[c.attr], config[c.attr] = "*1", c.old, c.new
		router := MikrotikItem{".id": "*1", field: c.sent}
		for k, v := range c.required {
			router[SnakeToKebab(k)] = v
		}
		for what, prior := range map[string]map[string]string{"create": nil, "update": state} {
			sent, _ := testApplySent(t, c.resource, prior, config, &queueTypeTestClient{item: router})
			entries := strings.Split(sent[field], ",") // a set has no order
			if !strings.HasPrefix(c.attr, "filter_") {
				entries = []string{sent[field]}
			}
			slices.Sort(entries)
			if strings.Join(entries, ",") != c.sent {
				t.Errorf("%s of %s with %s = %q: sent %q, want %q", what, c.resource, c.attr, c.new, sent[field], c.sent)
			}
		}
	}
}

// A short form in the state of an attribute that is left out is not sent: it is
// the value of the router.
func TestShortFormLeftOut(t *testing.T) {
	for _, c := range []struct{ resource, attr, value, other string }{
		{"routeros_ip_hotspot_profile", "http_proxy", "192.0.2.1", "dns_name"},
		{"routeros_system_routerboard_button_reset", "hold_time", "10s", "on_event"},
		{"routeros_tool_sniffer", "streaming_server", "192.0.2.1", "file_name"},
		{"routeros_interface_ethernet", "bandwidth", "10M", KeyComment},
	} {
		config := map[string]string{c.other: "new"}
		switch c.resource {
		case "routeros_ip_hotspot_profile":
			config["name"] = "p"
		case "routeros_interface_ethernet":
			config["name"], config["factory_name"] = "ether4", "ether4"
		}
		prior := maps.Clone(config)
		prior["id"], prior[c.other], prior[c.attr] = "*1", "old", c.value
		router := MikrotikItem{".id": "*1", SnakeToKebab(c.attr): c.value}
		for k, v := range config {
			router[SnakeToKebab(k)] = v
		}
		sent, _ := testApplySent(t, c.resource, prior, config, &queueTypeTestClient{item: router})
		if v, ok := sent[SnakeToKebab(c.attr)]; ok || sent[SnakeToKebab(c.other)] != "new" {
			t.Errorf("%s: %s = %q was sent (%v)", c.resource, c.attr, v, sent)
		}
	}
}

// testPlan plans the configuration for an item with the state prior (nil: a new
// one), as Terraform does. The values are text, and those of prior that the
// configuration leaves out are proposed if they are computed.
func testPlan(t *testing.T, resource string, prior, config map[string]string, client Client) *tfprotov5.PlanResourceChangeResponse {
	t.Helper()
	plan := testPlanValues(t, resource, prior, config, client)
	if len(plan.Diagnostics) > 0 {
		t.Fatal(plan.Diagnostics)
	}
	return plan
}

// testPlanValues is testPlan with the diagnostics left to the caller.
func testPlanValues(t *testing.T, resource string, prior, config map[string]string, client Client) *tfprotov5.PlanResourceChangeResponse {
	t.Helper()
	provider := Provider()
	provider.SetMeta(client)
	proposed := maps.Clone(config)
	for k, v := range prior {
		if value, ok := config[k]; (!ok || value == "") && (k == "id" || provider.ResourcesMap[resource].Schema[k].Computed) {
			proposed[k] = v
		}
	}
	plan, err := schema.NewGRPCProviderServer(provider).PlanResourceChange(t.Context(), &tfprotov5.PlanResourceChangeRequest{
		TypeName: resource, PriorState: testObject(t, resource, prior), ProposedNewState: testObject(t, resource, proposed),
		Config: testObject(t, resource, config)})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// testPlanned returns the attributes of the planned state.
func testPlanned(t *testing.T, resource string, plan *tfprotov5.PlanResourceChangeResponse) map[string]cty.Value {
	t.Helper()
	v, err := msgpack.Unmarshal(plan.PlannedState.MsgPack, Provider().ResourcesMap[resource].CoreConfigSchema().ImpliedType())
	if err != nil {
		t.Fatal(err)
	}
	return v.AsValueMap()
}

// testUnknown is a value that is not known in the plan.
const testUnknown = "(unknown)"

func testObject(t *testing.T, resource string, values map[string]string) *tfprotov5.DynamicValue {
	t.Helper()
	ty := Provider().ResourcesMap[resource].CoreConfigSchema().ImpliedType()
	v := cty.NullVal(ty)
	if values != nil {
		attrs := nullAttributes(ty)
		for k, s := range values {
			attrs[k] = cty.StringVal(s)
			if s == testUnknown {
				attrs[k] = cty.UnknownVal(cty.String)
			}
			if at := ty.AttributeType(k); at.IsSetType() || at.IsListType() {
				var elems []cty.Value
				for _, e := range strings.Split(s, ",") {
					elems = append(elems, cty.StringVal(e))
				}
				if attrs[k] = cty.SetVal(elems); at.IsListType() {
					attrs[k] = cty.ListVal(elems)
				}
			}
		}
		v = cty.ObjectVal(attrs)
	}
	b, err := msgpack.Marshal(v, ty)
	if err != nil {
		t.Fatal(err)
	}
	return &tfprotov5.DynamicValue{MsgPack: b}
}

// testApplySent plans and applies, and returns what was sent and the state
// after it.
func testApplySent(t *testing.T, resource string, prior, config map[string]string, client *queueTypeTestClient) (MikrotikItem, map[string]cty.Value) {
	t.Helper()
	sent, after, diags := testApplyPlan(t, resource, prior, config, testPlan(t, resource, prior, config, client), client)
	if len(diags) > 0 && client.refuse == nil {
		t.Fatal(diags)
	}
	return sent, after
}

// testApplyPlan applies a plan. The configuration may have values that were not
// known in the plan.
func testApplyPlan(t *testing.T, resource string, prior, config map[string]string, plan *tfprotov5.PlanResourceChangeResponse,
	client *queueTypeTestClient) (MikrotikItem, map[string]cty.Value, []*tfprotov5.Diagnostic) {
	t.Helper()
	provider := Provider()
	provider.SetMeta(client)
	client.sent = nil
	res, err := schema.NewGRPCProviderServer(provider).ApplyResourceChange(t.Context(), &tfprotov5.ApplyResourceChangeRequest{
		TypeName: resource, PriorState: testObject(t, resource, prior), PlannedState: plan.PlannedState,
		Config: testObject(t, resource, config), PlannedPrivate: plan.PlannedPrivate})
	if err != nil {
		t.Fatal(err)
	}
	after, err := msgpack.Unmarshal(res.NewState.MsgPack, provider.ResourcesMap[resource].CoreConfigSchema().ImpliedType())
	if err != nil {
		t.Fatal(err)
	}
	return client.sent, after.AsValueMap(), res.Diagnostics
}

// The lists: the plan compares all values at once.
func TestNormalisedLists(t *testing.T) {
	for _, c := range []struct {
		resource, attr string
		router, config []string
		change         bool
	}{
		{"routeros_wifi_interworking", "realms_raw", []string{"0004546574730D00", "0A"}, []string{"0004546574730d00", "0a"}, false},
		{"routeros_wifi_interworking", "realms_raw", []string{"0A", "0B"}, []string{"0b", "0a"}, true},
		{"routeros_wifi_interworking", "realms_raw", []string{"0A"}, nil, true},
		{"routeros_tool_sniffer", "filter_ip_address", []string{"192.0.2.1/32", "192.0.2.0/24"}, []string{"192.0.2.1", "192.0.2.0/24"}, false},
		{"routeros_tool_sniffer", "filter_ip_address", []string{"192.0.2.1/24"}, []string{"192.0.2.1"}, true},
		{"routeros_tool_sniffer", "filter_ip_address", []string{"192.0.2.1/32"}, nil, true},
		{"routeros_tool_sniffer", "filter_dst_ip_address", []string{"192.0.2.1/32"}, []string{"192.0.2.1"}, false},
		{"routeros_tool_sniffer", "filter_src_ip_address", []string{"192.0.2.1/32"}, []string{"192.0.2.1"}, false},
		{"routeros_tool_sniffer", "filter_mac_address", []string{"02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF"}, []string{"02:00:00:00:01:0a"}, false},
		{"routeros_tool_sniffer", "filter_mac_address", []string{"02:00:00:00:01:0A/FF:FF:FF:00:00:00"}, []string{"02:00:00:00:01:0A"}, true},
		{"routeros_tool_sniffer", "filter_mac_address", []string{"!02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF"}, []string{"!02-00-00-00-01-0a"}, false},
		{"routeros_tool_sniffer", "filter_mac_address", []string{"02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF"}, []string{"!02:00:00:00:01:0A"}, true},
		{"routeros_tool_sniffer", "filter_mac_address", []string{"02:00:00:00:01:0A/FF:FF:FF:00:00:00"}, []string{"02-00-00-00-01-0a/ff:ff:ff:00:00:00"}, false},
		{"routeros_tool_sniffer", "filter_dst_mac_address", []string{"02:00:00:00:01:01/FF:FF:FF:FF:FF:FF"}, []string{"02:00:00:00:01:01"}, false},
		{"routeros_tool_sniffer", "filter_src_mac_address", []string{"02:00:00:00:01:01/FF:FF:FF:FF:FF:FF"}, []string{"02:00:00:00:01:02"}, true},
	} {
		if got := listAttributePlans(t, Provider().ResourcesMap[c.resource], c.attr, c.router, c.config); got != c.change {
			t.Errorf("%s: %s = %q on the router, configuration %q: change %v, want %v", c.resource, c.attr, c.router,
				c.config, got, c.change)
		}
	}
}

// RouterOS reads back every policy a group does not have negated (!local). One
// left out of the configuration is no change; one more or one less is.
func TestUserGroupPolicyPlan(t *testing.T) {
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	const name = "routeros_system_user_group"
	ty := Provider().ResourcesMap[name].CoreConfigSchema().ImpliedType()
	set := func(values ...string) cty.Value {
		var elems []cty.Value
		for _, v := range values {
			elems = append(elems, cty.StringVal(v))
		}
		return cty.SetVal(elems)
	}
	for _, c := range []struct {
		router, config cty.Value
		change         bool
	}{
		{set("read", "!local", "!write"), set("read"), false},
		{set("read", "!local", "!write"), set("read", "!write"), false},
		{set("read", "write", "!local"), set("read"), true},
		{set("read", "!local", "!write"), set("read", "write"), true},
	} {
		state := nullAttributes(ty)
		state["id"], state["skin"], state["policy"] = cty.StringVal("*1"), cty.StringVal("default"), c.router
		got := planAttribute(t, server, name, ty, cty.ObjectVal(state), "policy", c.config)
		if got.RawEquals(c.router) == c.change {
			t.Errorf("%#v on the router, configuration %#v: planned %#v, change %v", c.router, c.config, got, c.change)
		}
	}
}

func TestValidateMacFilter(t *testing.T) {
	for v, ok := range map[string]bool{
		"02:00:00:00:01:01": true, "!02:00:00:00:01:01": true, "!02:00:00:00:01:01/FF:FF:FF:00:00:00": true,
		"!!02:00:00:00:01:01": false, "!": false, "02:00:00:00:01:01/!FF:FF:FF:00:00:00": false,
	} {
		if _, errs := validateMacFilter(v, "attr"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
}

// Each address of the filter takes one behind "!".
func TestSnifferMacFilters(t *testing.T) {
	r := Provider().ResourcesMap["routeros_tool_sniffer"]
	for _, attr := range []string{"filter_mac_address", "filter_src_mac_address", "filter_dst_mac_address"} {
		for v, ok := range map[string]bool{"!02:00:00:00:01:0A": true, "02:00:00:00:01:0A": true, "!abc": false} {
			diags := r.Validate(terraform.NewResourceConfigRaw(map[string]any{attr: []any{v}}))
			if diags.HasError() == ok {
				t.Errorf("%s = [%q]: %v", attr, v, diags)
			}
		}
	}
}

func TestParseMac(t *testing.T) {
	for v, want := range map[string]string{
		"2:0:0:0:1:a": "02:00:00:00:01:0a", "02000000010a": "02:00:00:00:01:0a",
		":::": "", "::::": "", "...": "", ":": "", "::": "", ":::::": "", "": "",
	} {
		if got, err := parseMac(v); (err == nil) != (want != "") || got.String() != want {
			t.Errorf("%q is %q, error %v, want %q", v, got, err, want)
		}
	}
}

func TestValidateMacWithMask(t *testing.T) {
	for v, ok := range map[string]bool{
		"02:00:00:00:01:01": true, "02:00:00:00:01:01/FF:FF:FF:00:00:00": true, "02-00-00-00-01-01": true,
		"02:00:00:00:01": false, "02:00:00:00:01:01/24": false, "02:00:00:00:01:01/": false, "": false,
		"2:0:0:0:1:1": true, "020000-000101": true, "0200:0000:0101": true, "2:0:0:0:1:1/ff:ff:ff:0:0:0": true,
		"200:0:101": false, "20000-101": false, "2:0:0:0:1:": false, "2:0:0:0:1:g": false, "2:0-0:0:1:1": false, "2:0:0:0:1": false,
		"02:00:00:00:01:01:00:01": false, "02:00:00:00:01:01/FF:FF:FF:FF:FF:FF:FF:FF": false,
	} {
		if _, errs := validateMacWithMask(v, "attr"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
}

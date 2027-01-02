package routeros

import (
	"maps"
	"reflect"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

var (
	testResource = schema.Resource{
		Schema: map[string]*schema.Schema{
			MetaResourcePath: PropResourcePath("/test/resource"),
			MetaId:           PropId(Id),
			"string": {
				Type: schema.TypeString,
			},
			"float": {
				Type: schema.TypeFloat,
			},
			"int": {
				Type: schema.TypeInt,
			},
			"bool": {
				Type: schema.TypeBool,
			},
			"computed": {
				Type:     schema.TypeBool,
				Computed: true,
			},
		},
	}

	testDatasource = schema.Resource{
		Schema: map[string]*schema.Schema{
			MetaResourcePath: PropResourcePath("/test/resource"),
			MetaId:           PropId(Id),
			"test_name": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"string": {
							Type: schema.TypeString,
						},
						"float": {
							Type: schema.TypeFloat,
						},
						"int": {
							Type: schema.TypeInt,
						},
						"bool": {
							Type: schema.TypeBool,
						},
					},
				},
			},
		},
	}
)

func Test_mikrotikResourceDataToTerraform(t *testing.T) {

	testItem := MikrotikItem{".id": "*39", "string": "string12345", "float": "0.01", "int": "10", "bool": "true"}

	testResourceData := testResource.TestResourceData()
	expectedRes := map[string]interface{}{"string": "string12345", "float": 0.01, "int": 10, "bool": true}

	err := MikrotikResourceDataToTerraform(testItem, testResource.Schema, testResourceData)
	if err != nil {
		t.Errorf("decoding err: %v", err)
	}

	for key, expected := range expectedRes {
		actual := testResourceData.Get(key)

		if !reflect.DeepEqual(actual, expected) {
			t.Fatalf("bad: expected:%#v\nactual:%#v", expected, actual)
		}
	}

}

func Test_terraformResourceDataToMikrotik(t *testing.T) {

	expected := MikrotikItem{"string": "string12345", "float": "0.01", "int": "10", "bool": "yes"}

	testResourceData := testResource.TestResourceData()
	testResourceData.SetId("*39")
	testResourceData.Set("string", "string12345")
	testResourceData.Set("float", 0.01)
	testResourceData.Set("int", 10)
	testResourceData.Set("bool", true)

	actual, _ := TerraformResourceDataToMikrotik(testResource.Schema, testResourceData)

	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("bad: expected:%#v\nactual:%#v", expected, actual)
	}
}

// RouterOS can show a number without a value: it is not set, and the read goes on.
func TestEmptyNumberIsNotSet(t *testing.T) {
	number := map[string]*schema.Schema{
		"int": {Type: schema.TypeInt, Optional: true}, "float": {Type: schema.TypeFloat, Optional: true}, "text": {Type: schema.TypeString, Optional: true}}
	s := maps.Clone(number)
	s[MetaResourcePath], s[MetaId] = PropResourcePath("/test"), PropId(Id)
	s["block"] = &schema.Schema{Type: schema.TypeList, Optional: true, MaxItems: 1, Elem: &schema.Resource{Schema: number}}
	r := &schema.Resource{Schema: s}
	d := r.Data(&terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1", "int": "5", "float": "0.5"}})
	item := MikrotikItem{".id": "*1", "int": "", "float": "", "text": "a", "block.int": "", "block.float": "", "block.text": "b"}
	if diags := MikrotikResourceDataToTerraform(item, s, d); len(diags) > 0 {
		t.Fatal(diags)
	}
	state := d.State().Attributes
	if state["text"] != "a" || state["block.0.text"] != "b" {
		t.Errorf("state %v, want the other values", state)
	}
	for _, name := range []string{"int", "float"} {
		if v, ok := state[name]; ok && v != "0" {
			t.Errorf("%s = %q stays in the state", name, v)
		}
	}

	fields := maps.Clone(number)
	fields[MetaResourcePath], fields[MetaId] = PropResourcePath("/test"), PropId(Id)
	fields["items"] = &schema.Schema{Type: schema.TypeList, Computed: true, Elem: &schema.Resource{Schema: number}}
	data := (&schema.Resource{Schema: fields}).TestResourceData()
	if diags := MikrotikResourceDataToTerraformDatasource(&[]MikrotikItem{{"int": "", "float": "", "text": "a"}}, "items", fields, data); len(diags) > 0 {
		t.Fatal(diags)
	}
	if text := data.Get("items.0.text"); text != "a" {
		t.Errorf("text of the data source: %q", text)
	}
}

// An import has no value for the attribute that picks the item, and reads it. Later the one of the configuration stays.
func TestImportReadsSkippedName(t *testing.T) {
	for name, item := range map[string]MikrotikItem{
		"routeros_ip_hotspot_service_port":                  {".id": "*1", "name": "ftp", "disabled": "false"},
		"routeros_interface_ethernet_switch_port":           {".id": "*1", "name": "ether2"},
		"routeros_interface_ethernet_switch_port_isolation": {".id": "*1", "name": "ether2"},
	} {
		s := Provider().ResourcesMap[name].Schema
		for before, want := range map[string]string{"": item["name"], "of-the-configuration": "of-the-configuration"} {
			d := Provider().ResourcesMap[name].Data(&terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1", "name": before}})
			if diags := MikrotikResourceDataToTerraform(item, s, d); diags.HasError() || d.Get("name") != want {
				t.Errorf("%s: name %q after %q, want %q: %v", name, d.Get("name"), before, want, diags)
			}
		}
	}
}

func Test_mikrotikResourceDataToTerraformDatasource(t *testing.T) {
	testItems := []MikrotikItem{
		{"string": "string12345", "float": "0.01", "int": "10", "bool": "yes"},
		{"string": "12345string", "float": "0.02", "int": "20", "bool": "no"},
	}

	testResourceData := testDatasource.TestResourceData()
	expectedRes := []map[string]interface{}{
		{MetaResourcePath: "", MetaId: 0, "string": "string12345", "float": 0.01, "int": 10, "bool": true},
		{MetaResourcePath: "", MetaId: 0, "string": "12345string", "float": 0.02, "int": 20, "bool": false},
	}

	err := MikrotikResourceDataToTerraformDatasource(&testItems, "test_name", testDatasource.Schema, testResourceData)
	if err != nil {
		t.Errorf("decoding err: %v", err)
	}

	for i, rec := range testResourceData.Get("test_name").([]interface{}) {
		for key, actual := range rec.(map[string]interface{}) {
			if !reflect.DeepEqual(actual, expectedRes[i][key]) {
				t.Fatalf("bad: (key: %v) expected:%#v\tactual:%#v", key, expectedRes[i][key], actual)
			}
		}
	}
}

func Test_loadTransformSet(t *testing.T) {
	testData := []struct {
		s       string
		reverse bool
	}{
		{toQuotedCommaSeparatedString("channel: channel.config", "datapath: datapath.config"), false},
		{toQuotedCommaSeparatedString("mikrotik-field-name : schema-field-name"), false},
		{toQuotedCommaSeparatedString("channel: channel.config", "datapath: datapath.config"), true},
		{toQuotedCommaSeparatedString("mikrotik-field-name:schema-field-name"), true},
	}

	expected := []map[string]string{
		{"channel": "channel.config", "datapath": "datapath.config"},
		{"mikrotik-field-name": "schema-field-name"},
		{"channel.config": "channel", "datapath.config": "datapath"},
		{"schema-field-name": "mikrotik-field-name"},
	}

	for i, actual := range testData {
		if !reflect.DeepEqual(loadTransformSet(actual.s, actual.reverse), expected[i]) {
			t.Fatalf("bad: (item: %v) expected:%#v\tactual:%#v", i, expected[i], loadTransformSet(actual.s, actual.reverse))
		}
	}
}

func Test_loadSkipFields(t *testing.T) {
	testData := []struct {
		s string
	}{
		{toQuotedCommaSeparatedString("name")},
		{toQuotedCommaSeparatedString("name", "rx_1024_1518", "rx_128_255", "rx_1519_max", "rx_256_511", "rx_512_1023", "rx_64")},
	}

	expected := []map[string]struct{}{
		{"name": struct{}{}},
		{"name": struct{}{}, "rx_1024_1518": struct{}{}, "rx_128_255": struct{}{}, "rx_1519_max": struct{}{},
			"rx_256_511": struct{}{}, "rx_512_1023": struct{}{}, "rx_64": struct{}{}},
	}

	for i, actual := range testData {
		if !reflect.DeepEqual(loadSkipFields(actual.s), expected[i]) {
			t.Fatalf("bad: (item: %v) expected:%#v\tactual:%#v", i, expected[i], loadSkipFields(actual.s))
		}
	}
}

// setTestRouterOSVersion sets the global RouterOS version, which serialization consults for attribute
// drift, for the duration of the test.
func setTestRouterOSVersion(t *testing.T, version string) {
	original, originalSet := RouterOSVersion, routerOSVersionSet
	RouterOSVersion, routerOSVersionSet = version, false
	t.Cleanup(func() { RouterOSVersion, routerOSVersionSet = original, originalSet })
}

// rawConfigFor builds a raw configuration object for res with every attribute null except those in attrs.
func rawConfigFor(res *schema.Resource, attrs map[string]cty.Value) cty.Value {
	vals := map[string]cty.Value{}
	for name, ty := range res.CoreConfigSchema().ImpliedType().AttributeTypes() {
		if v, ok := attrs[name]; ok {
			vals[name] = v
			continue
		}
		vals[name] = cty.NullVal(ty)
	}
	return cty.ObjectVal(vals)
}

// Values read back from the router into a map attribute (e.g. a WiFi configuration's inherited security.*
// fields) must not be written back to the device when the user did not configure them, or they become
// inline settings that override the referenced profile.
func Test_terraformResourceDataToMikrotik_mapSendsOnlyConfiguredKeys(t *testing.T) {
	setTestRouterOSVersion(t, "7.24")
	res := ResourceWifiConfiguration()

	state := &terraform.InstanceState{
		ID: "*1",
		Attributes: map[string]string{
			"id":                  "*1",
			"name":                "MNet-5ghz",
			"ssid":                "MNet",
			"security.%":          "3",
			"security.config":     "MNet-5ghz",
			"security.passphrase": "stale-passphrase",
			"security.encryption": "ccmp,ccmp-256",
		},
		RawConfig: rawConfigFor(res, map[string]cty.Value{
			"name": cty.StringVal("MNet-5ghz"),
			"ssid": cty.StringVal("MNet"),
			"security": cty.MapVal(map[string]cty.Value{
				"config": cty.StringVal("MNet-5ghz"),
			}),
		}),
	}

	item, _ := TerraformResourceDataToMikrotik(res.Schema, res.Data(state))

	if got := item["security"]; got != "MNet-5ghz" {
		t.Errorf("security profile reference: expected %q, got %q", "MNet-5ghz", got)
	}
	for _, k := range []string{"security.passphrase", "security.encryption"} {
		if v, ok := item[k]; ok {
			t.Errorf("unconfigured key %q was sent to the device with value %q", k, v)
		}
	}
}

func Test_configuredMapKeys(t *testing.T) {
	ty := cty.Object(map[string]cty.Type{"m": cty.Map(cty.String)})

	tests := []struct {
		name       string
		raw        cty.Value
		wantKeys   []string
		wantFilter bool
	}{
		{"null config", cty.NullVal(ty), nil, false},
		{"unknown config", cty.UnknownVal(ty), nil, false},
		{"attribute missing from schema", cty.EmptyObjectVal, nil, false},
		{"attribute unset", cty.ObjectVal(map[string]cty.Value{"m": cty.NullVal(cty.Map(cty.String))}), []string{}, true},
		{"attribute unknown", cty.ObjectVal(map[string]cty.Value{"m": cty.UnknownVal(cty.Map(cty.String))}), nil, false},
		{"unknown values, known keys", cty.ObjectVal(map[string]cty.Value{"m": cty.MapVal(map[string]cty.Value{
			"a": cty.UnknownVal(cty.String), "b": cty.StringVal("x"),
		})}), []string{"a", "b"}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keys, filter := configuredMapKeys(tt.raw, "m")
			if filter != tt.wantFilter {
				t.Fatalf("filter: expected %v, got %v", tt.wantFilter, filter)
			}
			if !filter {
				return
			}
			want := map[string]struct{}{}
			for _, k := range tt.wantKeys {
				want[k] = struct{}{}
			}
			if !reflect.DeepEqual(keys, want) {
				t.Fatalf("keys: expected %v, got %v", want, keys)
			}
		})
	}
}

// nestedBlockSchema is a TypeList MaxItems:1 block, the same shape as the input/local/output/remote blocks of
// routeros_routing_bgp_connection.
func nestedBlockSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/test/resource"),
		MetaId:           PropId(Id),
		"name": {
			Type:     schema.TypeString,
			Optional: true,
		},
		"output": {
			Type:     schema.TypeList,
			Optional: true,
			MaxItems: 1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"as_override": {
						Type:     schema.TypeBool,
						Optional: true,
					},
					"filter_chain": {
						Type:     schema.TypeString,
						Optional: true,
					},
					"redistribute": {
						Type:     schema.TypeString,
						Optional: true,
					},
					"status": {
						Type:     schema.TypeString,
						Computed: true,
					},
				},
			},
		},
	}
}

// nestedBlockData is the resource data of an update: state, the planned changes and the configuration, whose
// output block is output.
func nestedBlockData(t *testing.T, s map[string]*schema.Schema, state map[string]string,
	diff map[string]*terraform.ResourceAttrDiff, output cty.Value) *schema.ResourceData {
	t.Helper()
	res := &schema.Resource{Schema: s}
	if diff == nil {
		diff = map[string]*terraform.ResourceAttrDiff{}
	}
	d, err := schema.InternalMap(s).Data(
		&terraform.InstanceState{ID: "*39", Attributes: state},
		&terraform.InstanceDiff{
			Attributes: diff,
			RawConfig:  rawConfigFor(res, map[string]cty.Value{"name": cty.StringVal("example"), "output": output}),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

var (
	nestedBlockState = map[string]string{
		"id":                    "*39",
		"name":                  "example",
		"output.#":              "1",
		"output.0.as_override":  "false",
		"output.0.filter_chain": "k8s",
		"output.0.redistribute": "connected,static,bgp",
	}
	nestedBlockRemoved = map[string]*terraform.ResourceAttrDiff{
		"output.#":              {Old: "1", New: "0"},
		"output.0.as_override":  {Old: "false", New: "", NewRemoved: true},
		"output.0.filter_chain": {Old: "k8s", New: "", NewRemoved: true},
		"output.0.redistribute": {Old: "connected,static,bgp", New: "", NewRemoved: true},
	}
)

// A block that the state has but the plan or the configuration leaves empty or null panicked the serializer
// (upstream issue #1010): indexing [0] without a length check.
func Test_terraformResourceDataToMikrotikEmptyNestedBlock(t *testing.T) {
	s := nestedBlockSchema()
	outputType := (&schema.Resource{Schema: s}).CoreConfigSchema().ImpliedType().AttributeType("output")
	nameOnly := MikrotikItem{"name": "example"}

	tests := []struct {
		name     string
		state    map[string]string
		diff     map[string]*terraform.ResourceAttrDiff
		output   cty.Value
		expected MikrotikItem
	}{
		{
			// lifecycle { ignore_changes = [output] }: the plan keeps the block, the configuration has none.
			name:     "state block omitted from config",
			state:    nestedBlockState,
			output:   cty.NullVal(outputType),
			expected: nameOnly,
		},
		{
			name:     "state block removed from config",
			state:    nestedBlockState,
			diff:     nestedBlockRemoved,
			output:   cty.NullVal(outputType),
			expected: nameOnly,
		},
		{
			name:     "config block is an empty list",
			state:    nestedBlockState,
			output:   cty.ListValEmpty(outputType.ElementType()),
			expected: nameOnly,
		},
		{
			name:     "config block is unknown",
			state:    nestedBlockState,
			output:   cty.UnknownVal(outputType),
			expected: nameOnly,
		},
		{
			name:     "nil nested block element",
			state:    map[string]string{"id": "*39", "name": "example", "output.#": "1"},
			diff:     map[string]*terraform.ResourceAttrDiff{"output.0": {New: "", NewRemoved: true}},
			output:   cty.NullVal(outputType),
			expected: nameOnly,
		},
		{
			name:  "configured nested block is serialized",
			state: nestedBlockState,
			output: cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{
				"as_override":  cty.False,
				"filter_chain": cty.StringVal("k8s"),
				"redistribute": cty.StringVal("connected,static,bgp"),
				"status":       cty.NullVal(cty.String),
			})}),
			expected: MikrotikItem{
				"name":                "example",
				"output.as-override":  "no",
				"output.filter-chain": "k8s",
				"output.redistribute": "connected,static,bgp",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := nestedBlockData(t, s, tt.state, tt.diff, tt.output)
			actual, _ := TerraformResourceDataToMikrotik(s, d)
			if !reflect.DeepEqual(actual, tt.expected) {
				t.Fatalf("bad: expected:%#v\nactual:%#v", tt.expected, actual)
			}
		})
	}
}

func Test_removedBlocks(t *testing.T) {
	s := nestedBlockSchema()
	outputType := (&schema.Resource{Schema: s}).CoreConfigSchema().ImpliedType().AttributeType("output")

	tests := []struct {
		name   string
		state  map[string]string
		diff   map[string]*terraform.ResourceAttrDiff
		output cty.Value
		want   []string
	}{
		{"removed from config", nestedBlockState, nestedBlockRemoved, cty.NullVal(outputType), []string{"output"}},
		{"ignore_changes", nestedBlockState, nil, cty.NullVal(outputType), nil},
		{"not in state", map[string]string{"id": "*39", "name": "example"}, nil, cty.NullVal(outputType), nil},
		{"changed, not removed", nestedBlockState, map[string]*terraform.ResourceAttrDiff{
			"output.0.filter_chain": {Old: "k8s", New: "main"},
		}, cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{
			"as_override":  cty.NullVal(cty.Bool),
			"filter_chain": cty.StringVal("main"),
			"redistribute": cty.StringVal("connected,static,bgp"),
			"status":       cty.NullVal(cty.String),
		})}), nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := nestedBlockData(t, s, tt.state, tt.diff, tt.output)
			if got := removedBlocks(s, d); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("removedBlocks() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func Test_removedBlockUnsets(t *testing.T) {
	current := MikrotikItem{
		".id":                  "*39",
		"name":                 "example",
		"output.as-override":   "false", // Reported because it was set, even though it is false.
		"output.filter-chain":  "",
		"output.redistribute":  "connected",
		"output.status":        "established", // Read-only.
		"output.not-in-schema": "x",
		"input.filter":         "x", // Another block.
	}
	want := MikrotikItem{
		"!output.as-override":  "",
		"!output.filter-chain": "",
		"!output.redistribute": "",
	}
	if got := removedBlockUnsets(nestedBlockSchema(), []string{"output"}, current); !reflect.DeepEqual(got, want) {
		t.Errorf("removedBlockUnsets() = %#v, want %#v", got, want)
	}
}

// With ignore_changes, a value that somebody removed on the router stays empty
// in the state and the plan. An update of another attribute must not send it.
func TestRemovedValueIsNotSent(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	for _, tt := range []struct {
		name  string
		res   *schema.Resource
		state map[string]string
		conf  map[string]cty.Value
		sent  map[string]string // field: value
		not   []string
	}{
		{"defaults of a route", ResourceIPRoute(),
			map[string]string{"dst_address": "192.0.2.0/24", "gateway": "192.0.2.1", "distance": "0", "scope": "30"},
			map[string]cty.Value{"dst_address": cty.StringVal("192.0.2.0/24"), "gateway": cty.StringVal("192.0.2.1")},
			map[string]string{"gateway": "192.0.2.1"}, []string{"distance", "!distance", "scope"}},
		{"a value of the configuration", ResourceIPRoute(),
			map[string]string{"dst_address": "192.0.2.0/24", "gateway": "192.0.2.1", "distance": "0"},
			map[string]cty.Value{"dst_address": cty.StringVal("192.0.2.0/24"), "gateway": cty.StringVal("192.0.2.1"),
				"distance": cty.NumberIntVal(5)},
			nil, []string{"distance", "!distance"}},
		{"defaults of a BGP connection", ResourceRoutingBgpConnection(),
			map[string]string{"name": "c", "nexthop_choice": "", "keepalive_time": ""},
			map[string]cty.Value{"name": cty.StringVal("c")},
			map[string]string{"name": "c"}, []string{"nexthop-choice", "keepalive-time", "!keepalive-time"}},
		{"a matcher", ResourceIPFirewallFilter(),
			map[string]string{"action": "drop", "chain": "input", "dst_port": "", "log": "false"},
			map[string]cty.Value{"action": cty.StringVal("drop"), "chain": cty.StringVal("input"),
				"dst_port": cty.StringVal("22"), "log": cty.False},
			map[string]string{"log": "no"}, []string{"dst-port", "!dst-port"}},
		{"empty in the configuration, too", ResourceIPFirewallFilter(),
			map[string]string{"action": "drop", "chain": "input", "dst_port": ""},
			map[string]cty.Value{"action": cty.StringVal("drop"), "chain": cty.StringVal("input"), "dst_port": cty.StringVal("")},
			map[string]string{"!dst-port": ""}, []string{"dst-port"}},
		{"a list and a flag", ResourceIPv6NeighborDiscovery(),
			map[string]string{"interface": "e", "dns.#": "0", "managed_address_configuration": "false"},
			map[string]cty.Value{"interface": cty.StringVal("e"), "managed_address_configuration": cty.True,
				"dns": cty.ListVal([]cty.Value{cty.StringVal("2001:db8::1")})},
			map[string]string{"interface": "e"}, []string{"dns", "!dns", "managed-address-configuration"}},
		{"a list that is empty in the configuration, too", ResourceIPv6NeighborDiscovery(),
			map[string]string{"interface": "e", "dns.#": "0"},
			map[string]cty.Value{"interface": cty.StringVal("e"), "dns": cty.ListValEmpty(cty.String)},
			map[string]string{"interface": "e", "dns": ""}, nil},
		{"fields of a block", &schema.Resource{Schema: nestedBlockSchema()},
			map[string]string{"name": "example", "output.#": "1", "output.0.as_override": "false",
				"output.0.filter_chain": "", "output.0.redistribute": "bgp"},
			map[string]cty.Value{"name": cty.StringVal("example"), "output": cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{
				"as_override": cty.True, "filter_chain": cty.StringVal("k8s"), "redistribute": cty.StringVal("bgp"),
				"status": cty.NullVal(cty.String)})})},
			map[string]string{"output.redistribute": "bgp"}, []string{"output.as-override", "output.filter-chain"}},
		// A 0 and a false of the user are values.
		{"0 and false in the configuration", ResourceIPRoute(),
			map[string]string{"dst_address": "192.0.2.0/24", "gateway": "192.0.2.1", "distance": "0", "disabled": "false"},
			map[string]cty.Value{"dst_address": cty.StringVal("192.0.2.0/24"), "gateway": cty.StringVal("192.0.2.1"),
				"distance": cty.NumberIntVal(0), "disabled": cty.False},
			map[string]string{"distance": "0", "disabled": "no"}, nil},
		// The state has no value yet, and the plan suppresses the one of the configuration.
		{"a new resource", ResourceSNMP(), nil,
			map[string]cty.Value{"src_address": cty.StringVal("::")},
			map[string]string{"src-address": ""}, nil},
		{"the port of a peer, not in the configuration", ResourceInterfaceWireguardPeer(),
			map[string]string{"interface": "w", "public_key": "k", "client_listen_port": "5555"},
			map[string]cty.Value{"interface": cty.StringVal("w"), "public_key": cty.StringVal("k")},
			map[string]string{"client-listen-port": "5555"}, nil},
		{"the port of a peer, removed on the router", ResourceInterfaceWireguardPeer(),
			map[string]string{"interface": "w", "public_key": "k", "client_listen_port": "0"},
			map[string]cty.Value{"interface": cty.StringVal("w"), "public_key": cty.StringVal("k")},
			map[string]string{"interface": "w"}, []string{"client-listen-port", "!client-listen-port"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id := "*1"
			if tt.state == nil {
				id, tt.state = "", map[string]string{}
			}
			tt.state["id"] = id
			d, err := schema.InternalMap(tt.res.Schema).Data(
				&terraform.InstanceState{ID: id, Attributes: tt.state, RawConfig: rawConfigFor(tt.res, tt.conf)},
				&terraform.InstanceDiff{RawConfig: rawConfigFor(tt.res, tt.conf)})
			if err != nil {
				t.Fatal(err)
			}
			item, _ := TerraformResourceDataToMikrotik(tt.res.Schema, d)
			for k, v := range tt.sent {
				if got, ok := item[k]; !ok || got != v {
					t.Errorf("%s: sent %q (%v), want %q", k, got, ok, v)
				}
			}
			for _, k := range tt.not {
				if v, ok := item[k]; ok {
					t.Errorf("%s=%q was sent", k, v)
				}
			}
		})
	}
}

// An update sends what the configuration has and what the plan changes. The
// other attributes are in the state with the values of the router: sent back,
// they would become settings of the item.
func TestLeftOutValueIsNotSent(t *testing.T) {
	block := func(output map[string]cty.Value) cty.Value {
		for name, ty := range map[string]cty.Type{"as_override": cty.Bool, "filter_chain": cty.String,
			"redistribute": cty.String, "status": cty.String} {
			if _, ok := output[name]; !ok {
				output[name] = cty.NullVal(ty)
			}
		}
		return cty.ListVal([]cty.Value{cty.ObjectVal(output)})
	}
	for _, tt := range []struct {
		name  string
		res   *schema.Resource
		state map[string]string
		diff  map[string]*terraform.ResourceAttrDiff
		conf  map[string]cty.Value
		sent  map[string]string
		not   []string
	}{
		// The connection takes these from its template, and follows it only while it has none of its own.
		{"a BGP connection with a template", ResourceRoutingBgpConnection(),
			map[string]string{"name": "c", "as": "65000", "comment": "a", "templates.#": "1", "templates.0": "t",
				"disabled": "true", "hold_time": "2m", "routing_table": "main", "vrf": "main"},
			map[string]*terraform.ResourceAttrDiff{"comment": {Old: "a", New: "b"}},
			map[string]cty.Value{"name": cty.StringVal("c"), "as": cty.StringVal("65000"), "comment": cty.StringVal("b"),
				"templates": cty.SetVal([]cty.Value{cty.StringVal("t")})},
			map[string]string{"name": "c", "as": "65000", "comment": "b"},
			[]string{"disabled", "hold-time", "routing-table", "vrf"}},
		// One that was imported: the defaults of the provider are not in the configuration either.
		{"defaults", ResourceRoutingBgpConnection(),
			map[string]string{"name": "c", "as": "65000", "comment": "a", "keepalive_time": "1m", "listen": "true"},
			map[string]*terraform.ResourceAttrDiff{"comment": {Old: "a", New: "b"}},
			map[string]cty.Value{"name": cty.StringVal("c"), "as": cty.StringVal("65000"), "comment": cty.StringVal("b")},
			map[string]string{"comment": "b"}, []string{"keepalive-time", "listen"}},
		{"removed values with a default", ResourceRoutingBgpConnection(),
			map[string]string{"name": "c", "as": "65000", "connect": "false", "listen": "false"},
			map[string]*terraform.ResourceAttrDiff{"connect": {Old: "false", New: "true"}, "listen": {Old: "false", New: "true"}},
			map[string]cty.Value{"name": cty.StringVal("c"), "as": cty.StringVal("65000")},
			map[string]string{"connect": "yes", "listen": "yes"}, nil},
		// The timeout turns the cookie on again.
		{"a hotspot profile without the cookie", ResourceIpHotspotUserProfile(),
			map[string]string{"name": "p", "add_mac_cookie": "true", "mac_cookie_timeout": "3d"},
			map[string]*terraform.ResourceAttrDiff{"add_mac_cookie": {Old: "true", New: "false"}},
			map[string]cty.Value{"name": cty.StringVal("p"), "add_mac_cookie": cty.False},
			map[string]string{"add-mac-cookie": "no"}, []string{"mac-cookie-timeout"}},
		{"values of the configuration", ResourceIpHotspotUserProfile(),
			map[string]string{"name": "p", "add_mac_cookie": "true", "mac_cookie_timeout": "3d", "idle_timeout": "5m"},
			map[string]*terraform.ResourceAttrDiff{"idle_timeout": {Old: "5m", New: "6m"}},
			map[string]cty.Value{"name": cty.StringVal("p"), "add_mac_cookie": cty.True, "mac_cookie_timeout": cty.StringVal("3d"),
				"idle_timeout": cty.StringVal("6m")},
			map[string]string{"add-mac-cookie": "yes", "mac-cookie-timeout": "3d", "idle-timeout": "6m"}, nil},
		// The plan changes what it removes.
		{"a removed value", ResourceIpHotspotUserProfile(),
			map[string]string{"name": "p", "on_login": "x", "add_mac_cookie": "true"},
			map[string]*terraform.ResourceAttrDiff{"on_login": {Old: "x", New: "", NewRemoved: true},
				"add_mac_cookie": {Old: "true", New: "", NewRemoved: true}},
			map[string]cty.Value{"name": cty.StringVal("p")},
			map[string]string{"on-login": "", "add-mac-cookie": "no"}, nil},
		{"fields of a block", &schema.Resource{Schema: nestedBlockSchema()},
			map[string]string{"name": "a", "output.#": "1", "output.0.as_override": "true", "output.0.filter_chain": "k8s",
				"output.0.redistribute": "bgp"},
			map[string]*terraform.ResourceAttrDiff{"name": {Old: "a", New: "b"}},
			map[string]cty.Value{"name": cty.StringVal("b"), "output": block(map[string]cty.Value{"redistribute": cty.StringVal("bgp")})},
			map[string]string{"name": "b", "output.redistribute": "bgp"}, []string{"output.as-override", "output.filter-chain"}},
		// RouterOS refuses any write without the address while there is no circuit ID.
		{"the address of an L2TP Ethernet interface", ResourceInterfaceL2tpEther(),
			map[string]string{"name": "l", "connect_to": "192.0.2.1", "mtu": "1400", "digest_hash": "md5"},
			map[string]*terraform.ResourceAttrDiff{"mtu": {Old: "1400", New: "1420"}},
			map[string]cty.Value{"name": cty.StringVal("l"), "mtu": cty.StringVal("1420")},
			map[string]string{"mtu": "1420", "connect-to": "192.0.2.1"}, []string{"digest-hash"}},
		// 7.26rc4 replaces the remote end when a write lacks it.
		{"the remote end of an address", ResourceIPAddress(),
			map[string]string{"interface": "l", "address": "192.0.2.1/32", "network": "203.0.113.1", "comment": "a", "disabled": "true"},
			map[string]*terraform.ResourceAttrDiff{"comment": {Old: "a", New: "b"}},
			map[string]cty.Value{"interface": cty.StringVal("l"), "address": cty.StringVal("192.0.2.1/32"), "comment": cty.StringVal("b")},
			map[string]string{"comment": "b", "network": "203.0.113.1"}, []string{"disabled"}},
		// RouterOS keeps the width, and judges both together (TestAccInterfaceWirelessBandAndWidth).
		{"the width of a wireless band", ResourceInterfaceWireless(),
			map[string]string{"name": "w", "band": "2ghz-b/g/n", "channel_width": "20mhz", "country": "etsi"},
			map[string]*terraform.ResourceAttrDiff{"band": {Old: "2ghz-b/g/n", New: "5ghz-a"}},
			map[string]cty.Value{"name": cty.StringVal("w"), "band": cty.StringVal("5ghz-a")},
			map[string]string{"band": "5ghz-a"}, []string{"channel-width", "country"}},
		// RouterOS keeps the other end, and judges both together (TestAccRouterboardReformatHoldButton).
		{"the other end of the time for a reformat", ResourceSystemRouterboardSettings(),
			map[string]string{"reformat_hold_button": "20s", "reformat_hold_button_max": "10m", "boot_device": "nand"},
			map[string]*terraform.ResourceAttrDiff{"reformat_hold_button": {Old: "20s", New: "30s"}},
			map[string]cty.Value{"reformat_hold_button": cty.StringVal("30s")},
			map[string]string{"reformat-hold-button": "30s"}, []string{"reformat-hold-button-max", "boot-device"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.state["id"] = "*1"
			d, err := schema.InternalMap(tt.res.Schema).Data(&terraform.InstanceState{ID: "*1", Attributes: tt.state},
				&terraform.InstanceDiff{Attributes: tt.diff, RawConfig: rawConfigFor(tt.res, tt.conf)})
			if err != nil {
				t.Fatal(err)
			}
			item, _ := TerraformResourceDataToMikrotik(tt.res.Schema, d)
			for k, v := range tt.sent {
				if got, ok := item[k]; !ok || got != v {
					t.Errorf("%s: sent %q (%v), want %q", k, got, ok, v)
				}
			}
			for _, k := range tt.not {
				if v, ok := item[k]; ok {
					t.Errorf("%s=%q was sent", k, v)
				}
			}
		})
	}
}

// A new item gets every default, a false one as well, which looks like no
// change: RouterOS may have another default. Some resources set their ID
// before the first write.
func TestNewItemGetsDefaults(t *testing.T) {
	res := ResourceOpenVPNServer()
	conf := rawConfigFor(res, map[string]cty.Value{})
	for _, id := range []string{"", "*1"} {
		d, err := schema.InternalMap(res.Schema).Data(&terraform.InstanceState{ID: id, Attributes: map[string]string{"id": id}},
			&terraform.InstanceDiff{RawConfig: conf})
		if err != nil {
			t.Fatal(err)
		}
		d.MarkNewResource()
		if item, _ := TerraformResourceDataToMikrotik(res.Schema, d); item["require-client-certificate"] != "no" {
			t.Errorf("ID %q: %v", id, item)
		}
	}
}

// An empty default is nothing to send: password="" of a PPPoE client.
func TestNewItemGetsNoEmptyDefault(t *testing.T) {
	res := ResourceInterfacePPPoEClient()
	d, err := schema.InternalMap(res.Schema).Data(nil, &terraform.InstanceDiff{RawConfig: rawConfigFor(res, map[string]cty.Value{
		"name": cty.StringVal("p"), "interface": cty.StringVal("ether1")})})
	if err != nil {
		t.Fatal(err)
	}
	d.MarkNewResource()
	item, _ := TerraformResourceDataToMikrotik(res.Schema, d)
	for name, s := range res.Schema {
		if v, ok := item[SnakeToKebab(name)]; ok && v == "" && s.Default == "" {
			t.Errorf("%s=%q was sent", name, v)
		}
	}
	if _, ok := item["password"]; ok || res.Schema["password"].Default != "" {
		t.Errorf("password: sent %v, default %v", ok, res.Schema["password"].Default)
	}
}

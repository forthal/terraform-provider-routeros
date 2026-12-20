package routeros

import (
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
	original := RouterOSVersion
	RouterOSVersion = version
	t.Cleanup(func() { RouterOSVersion = original })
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

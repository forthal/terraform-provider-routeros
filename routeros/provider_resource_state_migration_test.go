package routeros

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	ctyjson "github.com/hashicorp/go-cty/cty/json"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestStateMigrationScalarToList(t *testing.T) {
	testCases := []struct {
		name  string
		state map[string]interface{}
		want  map[string]interface{}
	}{
		{
			name:  "comma separated string is split",
			state: map[string]interface{}{"servers": "192.168.1.1,1.1.1.1"},
			want:  map[string]interface{}{"servers": []interface{}{"192.168.1.1", "1.1.1.1"}},
		},
		{
			name:  "single value becomes a one element list",
			state: map[string]interface{}{"servers": "192.168.1.1"},
			want:  map[string]interface{}{"servers": []interface{}{"192.168.1.1"}},
		},
		{
			name:  "surrounding spaces are trimmed",
			state: map[string]interface{}{"servers": "192.168.1.1, 1.1.1.1"},
			want:  map[string]interface{}{"servers": []interface{}{"192.168.1.1", "1.1.1.1"}},
		},
		{
			name:  "empty parts are dropped",
			state: map[string]interface{}{"servers": "192.168.1.1,, 1.1.1.1,"},
			want:  map[string]interface{}{"servers": []interface{}{"192.168.1.1", "1.1.1.1"}},
		},
		{
			name:  "only separators become an empty list",
			state: map[string]interface{}{"servers": " , "},
			want:  map[string]interface{}{"servers": []interface{}{}},
		},
		{
			name:  "empty string becomes an empty list",
			state: map[string]interface{}{"servers": ""},
			want:  map[string]interface{}{"servers": []interface{}{}},
		},
		{
			name:  "absent attribute is left alone",
			state: map[string]interface{}{"other": "x"},
			want:  map[string]interface{}{"other": "x"},
		},
		{
			name:  "already a list is left alone",
			state: map[string]interface{}{"servers": []interface{}{"1.1.1.1"}},
			want:  map[string]interface{}{"servers": []interface{}{"1.1.1.1"}},
		},
		{
			name:  "number is wrapped",
			state: map[string]interface{}{"servers": float64(2112)},
			want:  map[string]interface{}{"servers": []interface{}{float64(2112)}},
		},
		{
			name:  "zero number becomes an empty list",
			state: map[string]interface{}{"servers": float64(0)},
			want:  map[string]interface{}{"servers": []interface{}{}},
		},
		{
			name:  "false becomes an empty list",
			state: map[string]interface{}{"servers": false},
			want:  map[string]interface{}{"servers": []interface{}{}},
		},
		{
			name:  "non string scalar is wrapped",
			state: map[string]interface{}{"servers": 5},
			want:  map[string]interface{}{"servers": []interface{}{5}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := stateMigrationScalarToList("servers")(context.Background(), tc.state, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestStateMigrationScalarToListMultipleKeys(t *testing.T) {
	state := map[string]interface{}{
		"auth":   "sha1,md5",
		"cipher": "aes256",
	}

	got, err := stateMigrationScalarToList("auth", "cipher")(context.Background(), state, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := map[string]interface{}{
		"auth":   []interface{}{"sha1", "md5"},
		"cipher": []interface{}{"aes256"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

// The upgraded state of real resources must hold the old values and fit their current schema: the SDK decodes
// the stored JSON state (numbers as float64), runs the upgrader and converts the result to the current type.
func TestStateMigrationScalarToListResources(t *testing.T) {
	testCases := []struct {
		name     string
		resource *schema.Resource
		version  int
		state    string
		key      string
		want     cty.Value
	}{
		{
			name:     "ip_dns servers",
			resource: ResourceDns(),
			version:  0,
			state:    `{"id":"dns","servers":"192.168.1.1,1.1.1.1"}`,
			key:      "servers",
			want:     cty.ListVal([]cty.Value{cty.StringVal("192.168.1.1"), cty.StringVal("1.1.1.1")}),
		},
		{
			name:     "capsman_channel frequency",
			resource: ResourceCapsManChannel(),
			version:  1,
			state:    `{"id":"*1","name":"channel1","frequency":2112,"secondary_frequency":"disabled"}`,
			key:      "frequency",
			want:     cty.ListVal([]cty.Value{cty.NumberIntVal(2112)}),
		},
		{
			name:     "capsman_channel frequency unset",
			resource: ResourceCapsManChannel(),
			version:  1,
			state:    `{"id":"*1","name":"channel1","frequency":0,"secondary_frequency":""}`,
			key:      "frequency",
			want:     cty.ListValEmpty(cty.Number),
		},
		{
			name:     "system_led interface",
			resource: ResourceSystemLed(),
			version:  0,
			state:    `{"id":"*7","interface":"ether3,ether4,ether3","leds":["led4"],"type":"interface-activity"}`,
			key:      "interface",
			want:     cty.ListVal([]cty.Value{cty.StringVal("ether3"), cty.StringVal("ether4"), cty.StringVal("ether3")}),
		},
		{
			name:     "system_led interface unset",
			resource: ResourceSystemLed(),
			version:  0,
			state:    `{"id":"*7","interface":"","leds":["led4"],"type":"on"}`,
			key:      "interface",
			want:     cty.ListValEmpty(cty.String),
		},
		{
			name:     "interface_wireless secondary_frequency",
			resource: ResourceInterfaceWireless(),
			version:  0,
			state:    `{"id":"*4","name":"wlan2","secondary_frequency":"5775,auto"}`,
			key:      "secondary_frequency",
			want:     cty.ListVal([]cty.Value{cty.StringVal("5775"), cty.StringVal("auto")}),
		},
		{
			name:     "interface_wireless secondary_frequency unset",
			resource: ResourceInterfaceWireless(),
			version:  0,
			state:    `{"id":"*4","name":"wlan2","secondary_frequency":""}`,
			key:      "secondary_frequency",
			want:     cty.ListValEmpty(cty.String),
		},
		{
			name:     "capsman_channel secondary_frequency",
			resource: ResourceCapsManChannel(),
			version:  1,
			state:    `{"id":"*1","name":"channel1","frequency":2112,"secondary_frequency":"disabled"}`,
			key:      "secondary_frequency",
			want:     cty.ListVal([]cty.Value{cty.StringVal("disabled")}),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var upgrade schema.StateUpgradeFunc
			for _, u := range tc.resource.StateUpgraders {
				if u.Version == tc.version {
					upgrade = u.Upgrade
				}
			}
			if upgrade == nil {
				t.Fatalf("no state upgrader for version %d", tc.version)
			}

			var rawState map[string]interface{}
			if err := json.Unmarshal([]byte(tc.state), &rawState); err != nil {
				t.Fatal(err)
			}
			upgraded, err := upgrade(context.Background(), rawState, nil)
			if err != nil {
				t.Fatalf("upgrade: %v", err)
			}

			js, err := json.Marshal(upgraded)
			if err != nil {
				t.Fatal(err)
			}
			v, err := ctyjson.Unmarshal(js, tc.resource.CoreConfigSchema().ImpliedType())
			if err != nil {
				t.Fatalf("upgraded state does not fit the current schema: %v", err)
			}
			if got := v.GetAttr(tc.key); !got.RawEquals(tc.want) {
				t.Errorf("%s: got %#v, want %#v", tc.key, got, tc.want)
			}
		})
	}
}

// advertise_interval of a hotspot user profile was a set: its state, a JSON
// array, decodes as the list it is now, in the order stored.
func TestHotspotAdvertiseIntervalStateAsList(t *testing.T) {
	ty := ResourceIpHotspotUserProfile().CoreConfigSchema().ImpliedType()
	v, err := ctyjson.Unmarshal([]byte(`{"id":"*1","name":"p","advertise_interval":["20s","10s","10s"]}`), ty)
	if err != nil {
		t.Fatal(err)
	}
	want := cty.ListVal([]cty.Value{cty.StringVal("20s"), cty.StringVal("10s"), cty.StringVal("10s")})
	if got := v.GetAttr("advertise_interval"); !got.RawEquals(want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

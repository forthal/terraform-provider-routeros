package routeros

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// secondary_frequency takes what RouterOS's syntax does,
// SecondaryChannel[,SecondaryFrequency] with a channel of auto or
// 0..4294967295, and what a hAP ac3 parses (5775,5795, auto,5795) but not
// what it refuses on the element (5775,abc). The word "integer", the only
// value the old validation took, is not a channel.
func TestInterfaceWirelessSecondaryFrequency(t *testing.T) {
	s := ResourceInterfaceWireless().Schema["secondary_frequency"]
	if s.Type != schema.TypeList {
		t.Fatalf("type %v, want a list", s.Type)
	}
	validate := s.Elem.(*schema.Schema).ValidateFunc
	for v, ok := range map[string]bool{"5775": true, "auto": true, "0": true, "4294967295": true,
		"abc": false, "integer": false, "": false, "5775,5795": false, "-1": false} {
		if _, errs := validate(v, "secondary_frequency.0"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
	// RouterOS reads 5775,5795 back; the list is written back so.
	if got := ListToString([]interface{}{"5775", "5795"}); got != "5775,5795" {
		t.Errorf("written as %q", got)
	}
}

// secondary_frequency is in MetaSetUnsetFields: a list emptied or left out
// sends !secondary-frequency (unset), as the string did before it became a
// list, not secondary-frequency="". A hAP ac3 takes both over REST, but its
// radio stores no value, so nothing shows that "" clears one.
func TestInterfaceWirelessSecondaryFrequencySerialize(t *testing.T) {
	res := ResourceInterfaceWireless()
	state := map[string]string{
		"id": "*4", "name": "wlan2",
		"secondary_frequency.#": "1", "secondary_frequency.0": "5775",
	}
	for name, tc := range map[string]struct {
		config cty.Value
		diff   map[string]*terraform.ResourceAttrDiff
		key    string
		want   string
	}{
		"emptied": {
			config: cty.ListValEmpty(cty.String),
			diff: map[string]*terraform.ResourceAttrDiff{
				"secondary_frequency.#": {Old: "1", New: "0"},
				"secondary_frequency.0": {Old: "5775", New: "", NewRemoved: true},
			},
			key: "!secondary-frequency", want: "",
		},
		"left out": {
			config: cty.NullVal(cty.List(cty.String)),
			diff: map[string]*terraform.ResourceAttrDiff{
				"secondary_frequency.#": {Old: "1", New: "0"},
				"secondary_frequency.0": {Old: "5775", New: "", NewRemoved: true},
			},
			key: "!secondary-frequency", want: "",
		},
		"two channels": {
			config: cty.ListVal([]cty.Value{cty.StringVal("5775"), cty.StringVal("5795")}),
			diff: map[string]*terraform.ResourceAttrDiff{
				"secondary_frequency.#": {Old: "1", New: "2"},
				"secondary_frequency.1": {Old: "", New: "5795"},
			},
			key: "secondary-frequency", want: "5775,5795",
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, err := schema.InternalMap(res.Schema).Data(
				&terraform.InstanceState{ID: "*4", Attributes: state},
				&terraform.InstanceDiff{Attributes: tc.diff, RawConfig: rawConfigFor(res, map[string]cty.Value{
					"name": cty.StringVal("wlan2"), "secondary_frequency": tc.config,
				})},
			)
			if err != nil {
				t.Fatal(err)
			}
			item, _ := TerraformResourceDataToMikrotik(res.Schema, d)
			if got, ok := item[tc.key]; !ok || got != tc.want {
				t.Errorf("%s: got %q (sent: %v), want %q", tc.key, got, ok, tc.want)
			}
			for _, other := range []string{"secondary-frequency", "!secondary-frequency"} {
				if _, ok := item[other]; ok && other != tc.key {
					t.Errorf("%s sent too: %v", other, item)
				}
			}
		})
	}
}

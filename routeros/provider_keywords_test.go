package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestAbbreviatedWords(t *testing.T) {
	for _, tt := range []struct {
		words, v, value, full string // "#" in front of the words: next to numbers
	}{
		{"none", "none", "", ""},
		{"none", "no", "no", "none"},
		{"none", "", "", ""},
		{"none", "None", "None", ""}, // RouterOS tells the case apart
		{"none", "nonesuch", "nonesuch", ""},
		{"none", "10s", "10s", ""},
		{"none-dynamic|none-static", "none", "none", "none-dynamic|none-static"},
		{"#802.2|arp", "80", "80", ""},
		{"#802.2|arp", "!80", "80", ""},
		{"#802.2|arp", "0x80", "0x80", ""},
		{"#802.2|arp", "802.", "802.", "802.2"},
		{"#0x1000|0x2000", "0x1", "0x1", ""},
		{"#0x1000|0x2000", "0x", "0x", ""},
		{"9-SIGKILL|19-SIGSTOP", "9", "9", "9-SIGKILL"},
		{"9-SIGKILL|19-SIGSTOP", "35", "35", ""},
		{"20mhz|20/40mhz", "20", "20", "20mhz|20/40mhz"},
		{"0|0x10", "0", "", ""},
		{"arp|tcp", "!tc", "tc", "tcp"},
		{"arp|tcp", "!tcp", "tcp", ""},
		{"equal|not-equal", "eq:64", "eq", "equal"},
		{"equal|not-equal", "equal:64", "equal", ""},
		{"wpa2-psk|wpa3-psk", "wpa2-psk, wpa3", "wpa3", "wpa3-psk"},
		{"wpa2-psk|wpa3-psk", "wpa2-psk,wpa3-psk", "", ""},
		{"a, b|c", "a", "a", "a, b"},
		{"a, b|c", "a, b", "", ""},
	} {
		words, numbers := strings.CutPrefix(tt.words, "#")
		value, full := Keywords{strings.Split(words, "|"), numbers}.Abbreviated(tt.v)
		if len(full) == 0 && tt.full == "" {
			continue
		}
		if got := strings.Join(full, "|"); value != tt.value || got != tt.full {
			t.Errorf("Abbreviated(%q, %q) = %q, %q, want %q, %q", tt.words, tt.v, value, got, tt.value, tt.full)
		}
	}
}

func TestAbbreviationErrorLongList(t *testing.T) {
	words := []string{"xa", "xb"}
	for c := 'a'; c <= 'z'; c++ {
		words = append(words, "word-"+string(c))
	}
	if got := abbreviationError(Keywords{Words: words}, "x", "attr").Error(); !strings.Contains(got, `start with it: "xa", "xb"`) || strings.Contains(got, "word-") {
		t.Errorf("message %s", got)
	}
	if got := abbreviationError(Keywords{Words: words}, "word", "attr").Error(); !strings.HasSuffix(got, `"word-t", ...`) {
		t.Errorf("message %s", got)
	}
}

// The check reaches a string, the elements of a list, the attribute of a block
// and the key of a map, and keeps the validation the attribute has.
func TestKeywordChecks(t *testing.T) {
	provider := Provider()
	validate := func(name string, config map[string]interface{}) string {
		var msgs []string
		for _, d := range provider.ResourcesMap[name].Validate(terraform.NewResourceConfigRaw(config)) {
			msgs = append(msgs, d.Summary+" "+d.Detail)
		}
		return strings.Join(msgs, "\n")
	}
	for _, tt := range []struct {
		name   string
		config map[string]interface{}
		want   string // "": valid
	}{
		{"routeros_interface_bridge_port", map[string]interface{}{"bridge": "b", "interface": "i", "horizon": "none"}, ""},
		{"routeros_interface_bridge_port", map[string]interface{}{"bridge": "b", "interface": "i", "horizon": "5"}, ""},
		{"routeros_interface_bridge_port", map[string]interface{}{"bridge": "b", "interface": "i", "horizon": "no"},
			`"no" is an abbreviation of "none", and the provider takes only full words: "none"`},
		{"routeros_ip_settings", map[string]interface{}{"rp_filter": "str"}, `"loose", "no", "strict"`},
		{"routeros_wifi_security", map[string]interface{}{"name": "n", "authentication_types": []interface{}{"wpa2-psk"}}, ""},
		{"routeros_wifi_configuration", map[string]interface{}{"name": "n", "security": map[string]interface{}{"wps": "disable"}}, ""},
		{"routeros_wifi_configuration", map[string]interface{}{"name": "n", "security": map[string]interface{}{"wps": "dis"}},
			`security.wps: "dis" is an abbreviation of "disable"`},
		{"routeros_wifi_configuration", map[string]interface{}{"name": "n", "country": "Pol"}, `"Poland"`},
		{"routeros_capsman_interface", map[string]interface{}{"name": "n", "configuration": map[string]interface{}{"multicast_helper": "dis"}},
			`configuration.multicast_helper: "dis" is an abbreviation of "disabled"`},
		// A number is one, too, but not next to the numbers an attribute takes.
		{"routeros_container", map[string]interface{}{"file": "f", "interface": []interface{}{"i"}, "stop_signal": "9"}, `"9" is an abbreviation`},
		{"routeros_container", map[string]interface{}{"file": "f", "interface": []interface{}{"i"}, "stop_signal": "9-SIGKILL"}, ""},
		{"routeros_interface_wireless", map[string]interface{}{"name": "n", "channel_width": "5"}, `"5" is an abbreviation`},
		{"routeros_capsman_configuration", map[string]interface{}{"name": "n", "channel": map[string]interface{}{"control_channel_width": "5"}},
			`"5" is an abbreviation of "5mhz"`},
		{"routeros_wifi", map[string]interface{}{"name": "n", "channel": map[string]interface{}{"width": "2160"}}, `abbreviation of "2160mhz"`},
		{"routeros_system_routerboard_settings", map[string]interface{}{"cpu_frequency": "1200"}, `"1200MHz"`},
		{"routeros_interface_bridge", map[string]interface{}{"name": "n", "priority": "0"}, ""},
		{"routeros_interface_bridge_port", map[string]interface{}{"bridge": "b", "interface": "i", "priority": "0"}, ""},
		{"routeros_interface_bridge_filter", map[string]interface{}{"chain": "forward", "action": "accept", "mac_protocol": "80"}, ""},
		// The validation the attribute has stays.
		{"routeros_interface_ethernet", map[string]interface{}{"name": "n", "factory_name": "ether1", "speed": "auto"}, "Since RouterOS v7.12"},
		{"routeros_ip_firewall_filter", map[string]interface{}{"chain": "in", "action": "accept"}, ""},  // the name of a chain
		{"routeros_queue_interface", map[string]interface{}{"interface": "ether1", "queue": "def"}, ""}, // the name of a queue type
		{"routeros_interface_bridge_nat", map[string]interface{}{"chain": "dst", "action": "jump", "jump_target": "sr", "packet_mark": "no"}, ""},
		{"routeros_interface_bridge_nat", map[string]interface{}{"chain": "dst", "action": "mark-packet", "new_packet_mark": "no"}, ""},
		{"routeros_interface_bridge_nat", map[string]interface{}{"chain": "dstnat", "action": "dst-na"}, `to be one of`},
		{"routeros_ipv6_firewall_raw", map[string]interface{}{"chain": "pre", "action": "jump", "jump_target": "out", "packet_mark": "no"}, ""},
		{"routeros_ipv6_firewall_raw", map[string]interface{}{"chain": "prerouting", "action": "acc"}, `to be one of`},
		{"routeros_ipv6_firewall_raw", map[string]interface{}{"chain": "prerouting", "action": "accept", "hop_limit": "eq:64"},
			`"eq" is an abbreviation of "equal"`},
		{"routeros_ppp_profile", map[string]interface{}{"name": "n", "use_encryption": "req"}, `to be one of`},
	} {
		got := validate(tt.name, tt.config)
		if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
			t.Errorf("%s %v: %q, want %q", tt.name, tt.config, got, tt.want)
		}
	}
}

func TestWithKeywordsElem(t *testing.T) {
	list := withKeywords(&schema.Schema{Type: schema.TypeList, Elem: &schema.Schema{Type: schema.TypeString}}, "l",
		map[string]Keywords{"": {Words: []string{"none"}}})
	if _, errs := list.Elem.(*schema.Schema).ValidateFunc("no", "l.0"); len(errs) != 1 {
		t.Errorf("list: %v", errs)
	}
	shared := &schema.Schema{Type: schema.TypeString}
	block := withKeywords(&schema.Schema{Type: schema.TypeList, Elem: &schema.Resource{Schema: map[string]*schema.Schema{
		"a": shared, "b": shared}}}, "bl", map[string]Keywords{"a": {Words: []string{"none"}}}).Elem.(*schema.Resource)
	if _, errs := block.Schema["a"].ValidateFunc("no", "bl.0.a"); len(errs) != 1 {
		t.Errorf("block: %v", errs)
	}
	if block.Schema["b"].ValidateFunc != nil || shared.ValidateFunc != nil {
		t.Error("the check is on an attribute that shares the schema")
	}
	diagFunc := withKeywords(&schema.Schema{Type: schema.TypeString, ValidateDiagFunc: ValidationMultiValInSlice([]string{"none", "no"}, false, false)},
		"d", map[string]Keywords{"": {Words: []string{"none"}}}).ValidateDiagFunc
	for v, want := range map[string]bool{"none": false, "no": true, "x": true} {
		if got := diagFunc(v, cty.GetAttrPath("d")).HasError(); got != want {
			t.Errorf("ValidateDiagFunc of %q: error %v, want %v", v, got, want)
		}
	}
}

// Each attribute of the table is one of the provider.
func TestKeywordTableAttributes(t *testing.T) {
	schemas := map[string][]map[string]*schema.Schema{}
	for _, r := range Provider().ResourcesMap {
		if p, ok := r.Schema[MetaResourcePath]; ok {
			schemas[p.Default.(string)] = append(schemas[p.Default.(string)], r.Schema)
		}
	}
	for _, set := range keywordTable {
		for _, a := range set.attributes {
			path, attr, _ := strings.Cut(a, " ")
			attr, _, _ = strings.Cut(attr, ".")
			found := false
			for _, s := range schemas[path] {
				found = found || s[attr] != nil
			}
			if !found {
				t.Errorf("no attribute %s", a)
			}
		}
	}
}

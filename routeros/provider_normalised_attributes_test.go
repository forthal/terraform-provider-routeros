package routeros

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// leftOut is what the plan does with an attribute removed from the
// configuration.
type leftOut int

const (
	removes  leftOut = iota // removes the value
	keeps                   // keeps the value of the router
	defaults                // sets the Default
)

// normalisedAttributes has the attributes that RouterOS reads back in another
// form than written, with pairs that are the same and pairs that are not:
// router, configuration. The values of the router in same are what RouterOS
// 7.24.8, 7.25.3 and 7.26rc2 read back (tools/schema_changes/lists).
var normalisedAttributes = map[string]map[string]struct {
	same, other [][2]string
	leftOut     leftOut
}{
	"/interface/ethernet": {"bandwidth": {
		same:    [][2]string{{"10M/unlimited", "10M"}, {"10M/5M", "10M"}, {"10M/unlimited", "10M/unlimited"}, {"10M/5M", "10M/5M"}},
		other:   [][2]string{{"10M/unlimited", "5M"}, {"10M/unlimited", "10M/5M"}, {"unlimited/unlimited", "10M"}},
		leftOut: keeps}},
	"/ip/address": {"address": {
		same:  [][2]string{{"192.0.2.1/32", "192.0.2.1"}, {"192.0.2.1/24", "192.0.2.1"}, {"192.0.2.1/32", "192.0.2.1/32"}, {"192.0.2.1/24", "192.0.2.1/24"}},
		other: [][2]string{{"192.0.2.1/24", "192.0.2.2"}, {"192.0.2.1/32", "192.0.2.2"}, {"192.0.2.1/32", "192.0.2.1/24"}}}},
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
			same:    [][2]string{{"192.0.2.1:0", "192.0.2.1"}, {"192.0.2.1:8080", "192.0.2.1"}, {"192.0.2.1:8080", "192.0.2.1:8080"}},
			other:   [][2]string{{"192.0.2.1:8080", "192.0.2.1:0"}, {"192.0.2.11:0", "192.0.2.1"}, {"192.0.2.1:0", "192.0.2.2"}, {"192.0.2.1:0", "192.0.2.1:80"}},
			leftOut: keeps}},
	"/ip/settings": {"icmp_rate_mask": {
		same:    [][2]string{{"0x1818", "0x1818"}, {"0x1818", "6168"}, {"0x1", "1"}, {"0xFF", "0xff"}, {"0xA", "010"}},
		other:   [][2]string{{"0x1818", "1818"}, {"0x1", "2"}},
		leftOut: keeps}},
	"/ppp/profile": {"queue_type": {
		same: [][2]string{{"ethernet-default/default-small", "ethernet-default"}, {"a/b", "a/b"}, {"a/b", "a"},
			{"default-small/default-small", "default-small"}},
		other: [][2]string{{"ethernet-default/ethernet-default", "ethernet-default/default-small"}, {"a/default-small", "b"}, {"a/b", "b/a"}}}},
	"/queue/simple": {
		"bucket_size": {
			same:    [][2]string{{"0.2/0.1", "0.2"}, {"0.2/0.3", "0.2"}, {"0.2/0.3", "0.2/0.3"}},
			other:   [][2]string{{"0.2/0.3", "0.2/0.1"}, {"0.1/0.1", "0.2"}},
			leftOut: keeps},
		"burst_limit":     {same: queueRates, other: otherQueueRates, leftOut: keeps},
		"burst_threshold": {same: queueRates, other: otherQueueRates, leftOut: keeps},
		"limit_at":        {same: queueRates, other: otherQueueRates, leftOut: keeps},
		"max_limit":       {same: queueRates, other: otherQueueRates, leftOut: keeps},
		"burst_time": {
			same:    [][2]string{{"10s/0s", "10s"}, {"10s/10s", "10"}, {"1m/1m", "60/60s"}, {"10s/0s", "10/0"}},
			other:   [][2]string{{"10s/10s", "10s/0s"}, {"10s/0s", "20s"}, {"10s/0s", "10s/5s"}},
			leftOut: keeps},
		"priority": {
			same:    [][2]string{{"1/8", "1"}, {"1/1", "1"}, {"8/8", "8"}, {"1/2", "1/2"}},
			other:   [][2]string{{"1/1", "1/8"}, {"8/8", "1"}, {"1/2", "2/1"}},
			leftOut: keeps},
		"queue": {
			same:    [][2]string{{"ethernet-default/default-small", "ethernet-default"}, {"a/b", "a/b"}},
			other:   [][2]string{{"a/a", "a/default-small"}, {"a/default-small", "b"}, {"b/a", "a"}},
			leftOut: keeps}},
	"/tool/sniffer": {"streaming_server": {
		same:    [][2]string{{"192.0.2.1:37008", "192.0.2.1"}, {"192.0.2.1:9000", "192.0.2.1"}, {"192.0.2.1:9000", "192.0.2.1:9000"}},
		other:   [][2]string{{"192.0.2.1:9000", "192.0.2.1:37008"}, {"192.0.2.1:37008", "192.0.2.2"}},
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
	queueRates = [][2]string{{"10000000/0", "10M"}, {"1/0", "1"}, {"10000000/5000000", "10M/5M"}, {"10000000/5000000", "10M"}, {"0/0", "0"},
		{"10000000/5000000", "10M,5M"}}
	otherQueueRates = [][2]string{{"10000000/5000000", "10M/0"}, {"10000000/0", "5M"}, {"5000000/10000000", "10M"}, {"10000000/0", "10M/5M"}}
)

func TestNormalisedAttributes(t *testing.T) {
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	seen := map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		ty := r.CoreConfigSchema().ImpliedType()
		for key, c := range normalisedAttributes[path] {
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
	for path, attrs := range normalisedAttributes {
		for key := range attrs {
			if !seen[path+" "+key] {
				t.Errorf("no resource has %s %s", path, key)
			}
		}
	}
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

func TestValidateMacWithMask(t *testing.T) {
	for v, ok := range map[string]bool{
		"02:00:00:00:01:01": true, "02:00:00:00:01:01/FF:FF:FF:00:00:00": true, "02-00-00-00-01-01": true,
		"02:00:00:00:01": false, "02:00:00:00:01:01/24": false, "02:00:00:00:01:01/": false, "": false,
	} {
		if _, errs := validateMacWithMask(v, "attr"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
}

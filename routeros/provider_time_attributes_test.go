package routeros

import (
	"testing"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// timeAttributes has the attributes that showed a change for the same time
// written differently in a release (2.9.0, the ones of a container in 2.13.0), by what leaving them out does.
var timeAttributes = map[string]struct {
	kept     []string // the value of the router stays, without a change in the plan
	removed  []string // the plan removes the value, or sets the Default
	timeLeft []string // as removed, and RouterOS counts the time down
}{
	"/caps-man/aaa":       {kept: []string{"interim_update", "mac_caching"}},
	"/caps-man/interface": {kept: []string{"arp_timeout"}},
	"/container": {kept: []string{"healthcheck_interval", "healthcheck_start_interval", "healthcheck_start_period",
		"healthcheck_timeout", "stop_time"}},
	"/interface/bonding":                    {kept: []string{"arp_timeout"}},
	"/interface/bridge":                     {kept: []string{"arp_timeout", "max_message_age", "mlag_heartbeat"}},
	"/interface/detect-internet":            {kept: []string{"request_interval"}},
	"/interface/eoip":                       {kept: []string{"arp_timeout"}},
	"/interface/ethernet":                   {kept: []string{"arp_timeout", "power_cycle_interval", "power_cycle_ping_timeout"}},
	"/interface/macvlan":                    {kept: []string{"arp_timeout"}},
	"/interface/vlan":                       {kept: []string{"arp_timeout"}},
	"/interface/vrrp":                       {kept: []string{"arp_timeout", "interval"}},
	"/interface/vxlan":                      {kept: []string{"arp_timeout"}},
	"/interface/w60g":                       {kept: []string{"arp_timeout"}},
	"/interface/w60g/station":               {kept: []string{"arp_timeout"}},
	"/interface/wifi":                       {kept: []string{"arp_timeout"}},
	"/interface/wifi/aaa":                   {removed: []string{"interim_update", "mac_caching"}},
	"/interface/wifi/access-list":           {removed: []string{"allow_signal_out_of_range"}},
	"/interface/wireguard/peers":            {kept: []string{"persistent_keepalive"}},
	"/interface/wireless":                   {kept: []string{"arp_timeout", "update_stats_interval"}},
	"/interface/wireless/security-profiles": {kept: []string{"radius_mac_caching"}},
	"/ip/cloud":                             {removed: []string{"ddns_update_interval"}},
	"/ip/dhcp-server": {kept: []string{"bootp_lease_time", "lease_time"},
		removed: []string{"delay_threshold"}},
	"/ip/dhcp-server/lease":     {kept: []string{"lease_time"}},
	"/ip/dns":                   {kept: []string{"address_list_extra_time"}},
	"/ip/firewall/address-list": {timeLeft: []string{"timeout"}},
	"/ip/firewall/connection/tracking": {kept: []string{"generic_timeout", "icmp_timeout", "tcp_close_timeout",
		"tcp_close_wait_timeout", "tcp_established_timeout", "tcp_fin_wait_timeout", "tcp_last_ack_timeout",
		"tcp_max_retrans_timeout", "tcp_syn_received_timeout", "tcp_syn_sent_timeout", "tcp_time_wait_timeout",
		"tcp_unacked_timeout", "udp_stream_timeout", "udp_timeout"}},
	"/ip/firewall/mangle":             {removed: []string{"address_list_timeout"}},
	"/ip/firewall/nat":                {kept: []string{"address_list_timeout"}},
	"/ip/hotspot/user/profile":        {kept: []string{"advertise_timeout", "idle_timeout"}},
	"/ip/neighbor/discovery-settings": {kept: []string{"discover_interval"}},
	"/ipv6/firewall/address-list":     {timeLeft: []string{"timeout"}},
	"/ipv6/firewall/filter":           {kept: []string{"address_list_timeout"}},
	"/ipv6/firewall/mangle":           {kept: []string{"address_list_timeout"}},
	"/ipv6/firewall/nat":              {kept: []string{"address_list_timeout"}},
	"/ipv6/nd": {kept: []string{"reachable_time", "retransmit_interval"},
		removed: []string{"ra_delay", "ra_lifetime"}},
	"/queue/type": {kept: []string{"cake_rtt", "codel_interval", "codel_target", "fq_codel_interval",
		"fq_codel_target"}},
	"/routing/bgp/connection":          {kept: []string{"hold_time"}},
	"/routing/bgp/template":            {kept: []string{"hold_time"}},
	"/system/routerboard/mode-button":  {kept: []string{"hold_time"}},
	"/system/routerboard/reset-button": {kept: []string{"hold_time"}},
	"/system/routerboard/settings":     {kept: []string{"preboot_etherboot"}},
	"/system/routerboard/wps-button":   {kept: []string{"hold_time"}},
	"/system/scheduler":                {kept: []string{"interval"}},
	"/user-manager/limitation":         {removed: []string{"reset_counters_interval"}},
	"/user-manager/profile":            {removed: []string{"validity"}},
	"/zerotier/interface":              {kept: []string{"arp_timeout"}},
}

// The plan of each attribute, through the provider server as in Terraform.
func TestTimeAttributes(t *testing.T) {
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	seen := map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		attrs, ok := timeAttributes[path]
		if !ok {
			continue
		}
		seen[path] = true
		ty := r.CoreConfigSchema().ImpliedType()
		check := func(key, router string, config, want cty.Value) {
			t.Helper()
			state := nullAttributes(ty)
			state["id"], state[key] = cty.StringVal("*1"), cty.StringVal(router)
			if got := planAttribute(t, server, name, ty, cty.ObjectVal(state), key, config); !got.RawEquals(want) {
				t.Errorf("%s: %s = %q on the router, configuration %#v: planned %#v, want %#v", name, key, router,
					config, got, want)
			}
		}
		values := func(key string) {
			t.Helper()
			for _, same := range [][2]string{
				{"1m", "1m"}, {"1m", "60s"}, {"1m", "60"}, {"1m", "00:01:00"}, {"1d", "24h"}, {"1w1d", "8d"},
				{"1m30s", "90s"}, {"1m40s", "100"}, {"100ms", "0.1s"}, {"1s500ms", "1500ms"}, {"0s", "0"}, {"auto", "auto"},
			} {
				check(key, same[0], cty.StringVal(same[1]), cty.StringVal(same[0]))
			}
			for _, other := range [][2]string{
				{"2m", "60s"}, {"1m", "1s"}, {"1m", "60ms"}, {"1m", "none"}, {"none", "1m"}, {"none", "0s"},
				{"none-dynamic", "none-static"},
			} {
				if other == [2]string{"none", "0s"} && (key == "ra_lifetime" || zeroIsNone(path, key)) {
					continue // RouterOS reads 0s back as none.
				}
				check(key, other[0], cty.StringVal(other[1]), cty.StringVal(other[1]))
			}
		}
		removed := func(key string) {
			t.Helper()
			want := cty.NullVal(cty.String)
			if def, ok := r.Schema[key].Default.(string); ok {
				want = cty.StringVal(def)
			}
			check(key, "1m", cty.NullVal(cty.String), want)
		}
		for _, key := range attrs.kept {
			values(key)
			check(key, "1m", cty.StringVal("2m"), cty.StringVal("2m"))
			check(key, "100ms", cty.StringVal("100"), cty.StringVal("100"))
			check(key, "1m", cty.NullVal(cty.String), cty.StringVal("1m"))
			check(key, "auto", cty.NullVal(cty.String), cty.StringVal("auto"))
		}
		for _, key := range attrs.removed {
			values(key)
			check(key, "1m", cty.StringVal("2m"), cty.StringVal("2m"))
			check(key, "100ms", cty.StringVal("100"), cty.StringVal("100"))
			removed(key)
		}
		for _, key := range attrs.timeLeft {
			values(key)
			check(key, "4m59s", cty.StringVal("300s"), cty.StringVal("4m59s"))
			removed(key)
		}
	}
	for path := range timeAttributes {
		if !seen[path] {
			t.Errorf("no resource has the path %s", path)
		}
	}
}

func TestButtonHoldTime(t *testing.T) {
	for _, c := range []struct {
		old, new string
		want     bool
	}{
		{"10s..1m", "10s", true},
		{"10s..1m", "10", true},
		{"10s..1m", "10s..60s", true},
		{"0s..1m", "0s", true},
		{"10s..30s", "10s", false},
		{"10s..1m", "20s", false},
		{"10s..1m", "10s..30s", false},
		{"10s..30s", "10s..1m", false},
		{"", "10s", false},
	} {
		if got := buttonHoldTime.suppress("", c.old, c.new, nil); got != c.want {
			t.Errorf("%q and %q: equal %v, want %v", c.old, c.new, got, c.want)
		}
	}
}

func TestSameTime(t *testing.T) {
	for _, c := range []struct {
		old, new string
		unit     time.Duration
		want     bool
	}{
		{"1m/2m", "60s/120s", time.Second, true},
		{"1m/2m", "60s/60s", time.Second, false},
		{"1m/2m", "60s", time.Second, false},
		{"100ms", "100", time.Millisecond, true},
		{"5s", "00:00:05", time.Millisecond, true},
		{"5ms", "00:00:05", time.Millisecond, false},
		{"100ms", "100", time.Second, false},
		{"1d", "1d 00:00:00", time.Second, true},
		{"10q", "10s", time.Second, false},
		{"10s", "10q", time.Second, false},
		{"", "0s", time.Second, false},
		{"0s", "", time.Second, false},
	} {
		if got := sameTime(c.old, c.new, c.unit); got != c.want {
			t.Errorf("%q and %q: equal %v, want %v", c.old, c.new, got, c.want)
		}
	}
}

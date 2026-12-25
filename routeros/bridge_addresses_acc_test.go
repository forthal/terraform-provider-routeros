package routeros

import (
	"maps"
	"testing"
)

// Which forms of an address does each argument of the bridge firewall take, and how does RouterOS show them? One
// argument at a time: with two, the refusal names only the first. The test fails on purpose, so that the log of the
// job has the answers. Not to be merged.
func TestAccBridgeAddresses(t *testing.T) {
	q := askRouter(t)
	const filter, nat, binding = "/interface/bridge/filter", "/interface/bridge/nat", "/ipv6/dhcp-server/binding"
	v4 := []string{"192.0.2.1", "192.0.2.1/32", "192.0.2.77/24", "192.0.2.0/24", "192.0.2.0/255.255.255.0", "192.0.2.77/255.255.255.0",
		"192.000.002.001/32", "0.0.0.0/0", "192.0.2.77/0"}
	v6 := []string{"2001:db8::1", "2001:db8::77/64", "2001:DB8:0::/64", "::/0"}
	for _, menu := range []string{filter, nat} {
		q.note("== %s", menu)
		for _, f := range []struct {
			field, protocol string
			values          []string
		}{
			{"src-address", "ip", v4}, {"dst-address", "ip", v4}, {"arp-src-address", "arp", v4}, {"arp-dst-address", "arp", v4},
			{"src-address6", "ipv6", v6}, {"dst-address6", "ipv6", v6},
		} {
			rule := MikrotikItem{"chain": "t068", "action": "accept", "disabled": "yes", "mac-protocol": f.protocol}
			// A change may take what an add refuses.
			changed := q.add(menu, rule)
			for _, not := range []string{"", "!"} {
				for _, v := range f.values {
					item := maps.Clone(rule)
					item[f.field] = not + v
					if id := q.add(menu, item); id != "" {
						q.show("added with "+f.field+"="+not+v, menu, id, f.field)
						q.remove(menu, id)
					}
					if changed != "" {
						q.set(menu, changed, MikrotikItem{f.field: not + v}, f.field)
						_, _ = q.api.run([]string{menu + "/unset", "=.id=" + changed, "=value-name=" + f.field})
					}
				}
			}
		}
	}

	q.note("== %s", binding)
	for _, kind := range []string{"pd", "na"} {
		for _, v := range []string{"2001:db8::77/64", "2001:DB8:0:1::/64", "2001:db8::1", "2001:DB8::1/128"} {
			item := MikrotikItem{"duid": "0x00030001020000000168", "iaid": "168", "ia-type": kind, "address": v, "disabled": "yes"}
			if id := q.add(binding, item); id != "" {
				q.show("added with "+kind+" "+v, binding, id, "address")
				q.remove(binding, id)
			}
		}
	}
}

package routeros

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// multicastRange reads a multicast group, or a range of them. RouterOS keeps an address and its range of one apart.
func multicastRange(s string) (p netip.Prefix, one, ok bool) {
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return netip.PrefixFrom(a, a.BitLen()), true, a.IsMulticast()
	}
	p, err := netip.ParsePrefix(s)
	first := map[bool]int{true: 4, false: 8}[p.Addr().Is4()] // 224.0.0.0/4 and ff00::/8 are all groups.
	return p, false, err == nil && p.Addr().IsMulticast() && p.Bits() >= first
}

func validateMulticastRange(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if _, _, ok := multicastRange(v); !ok {
		return nil, []error{fmt.Errorf("%s: %q is not a multicast group or a range of them (within 224.0.0.0/4 or ff00::/8)", k, v)}
	}
	return nil, nil
}

func multicastRangeEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, oneOld, ok := multicastRange(old)
	n, oneNew, okNew := multicastRange(new)
	return ok && okNew && o == n && oneOld == oneNew
}

// addressOnInterface reads an address with its interface: 10.0.0.1%lo.
func addressOnInterface(s string) (a netip.Addr, name string, ok bool) {
	address, name, _ := strings.Cut(s, "%")
	a, err := netip.ParseAddr(address)
	return a, name, err == nil && name != ""
}

func validateAddressOnInterface(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if _, _, ok := addressOnInterface(v); !ok {
		return nil, []error{fmt.Errorf("%s: %q is not an address with its interface, such as 10.0.0.1%%lo", k, v)}
	}
	return nil, nil
}

func addressOnInterfaceEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, on, ok := addressOnInterface(old)
	n, name, okNew := addressOnInterface(new)
	return ok && okNew && o == n && on == name
}

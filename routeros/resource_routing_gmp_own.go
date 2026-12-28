package routeros

import (
	"fmt"
	"net/netip"
)

// validateMulticast takes the address of a multicast group.
func validateMulticast(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if a, err := netip.ParseAddr(v); err != nil || !a.IsMulticast() || a.Zone() != "" {
		return nil, []error{fmt.Errorf("%s: %q is not the address of a multicast group (224.0.0.0/4 or ff00::/8)", k, v)}
	}
	return nil, nil
}

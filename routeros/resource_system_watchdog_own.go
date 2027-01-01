package routeros

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// noInterface is what RouterOS adds to an IPv6 address without an interface: ::1 reads back as ::1%*0 (7.24.8, 7.25.3 and
// 7.26rc4).
const noInterface = "%*0"

func validateWatchAddress(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if v == "none" {
		return nil, nil
	}
	a, err := netip.ParseAddr(v)
	if err != nil {
		return nil, []error{fmt.Errorf("%s: %q is not an IP address, or none", k, v)}
	}
	if a.Is6() && a.IsLinkLocalUnicast() && a.Zone() == "" {
		return nil, []error{fmt.Errorf("%s: the link-local address %s needs an interface: %s%%ether1", k, v, v)}
	}
	return nil, nil
}

func watchAddressEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, err1 := netip.ParseAddr(strings.TrimSuffix(old, noInterface))
	n, err2 := netip.ParseAddr(strings.TrimSuffix(new, noInterface))
	return err1 == nil && err2 == nil && o == n
}

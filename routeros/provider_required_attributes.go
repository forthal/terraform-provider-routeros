package routeros

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// An attribute RouterOS refuses to add an item without is Required (ADR-0005,
// decision 1). It has to take every value an item on a router can have, also
// "" where RouterOS keeps an empty value: a configuration of an imported item
// must be able to write it.
//
// One that RouterOS needs only in some cases, or in some releases, stays
// Optional: see bgpConnectionInstanceNeeded.

// reDnsName is a DNS name, loosely: RouterOS has the last word.
var reDnsName = regexp.MustCompile(`^[0-9A-Za-z_]([0-9A-Za-z_.-]*[0-9A-Za-z_.])?$`)

// validateTunnelRemoteAddress accepts what RouterOS takes as the remote end
// of a tunnel: an IP address (fe80::1%ether1 too) or a DNS name, with @vrf
// behind it as an option.
func validateTunnelRemoteAddress(i interface{}, k string) ([]string, []error) {
	host, vrf, hasVrf := strings.Cut(i.(string), "@")
	_, err := netip.ParseAddr(host)
	if (err != nil && !reDnsName.MatchString(host)) || (hasVrf && vrf == "") {
		return nil, []error{fmt.Errorf("%s: %q is neither an IP address nor a DNS name (optionally with a VRF: "+
			"192.0.2.1@vrf1)", k, i)}
	}
	return nil, nil
}

// tunnelRemoteAddressEqual: RouterOS leaves out the VRF main and writes an
// IPv6 address in its short form.
func tunnelRemoteAddressEqual(_, old, new string, _ *schema.ResourceData) bool {
	normalize := func(s string) string {
		s = strings.TrimSuffix(s, "@main")
		if a, err := netip.ParseAddr(s); err == nil {
			return a.String()
		}
		return s
	}
	return old != "" && normalize(old) == normalize(new)
}

// PropTunnelRemoteAddressRw is the remote address of a tunnel that RouterOS
// does not add without one.
var PropTunnelRemoteAddressRw = &schema.Schema{
	Type:     schema.TypeString,
	Required: true,
	Description: "The remote end of the tunnel: an IP address or a DNS name, optionally with a VRF " +
		"(`192.0.2.1@vrf1`).",
	ValidateFunc:     validateTunnelRemoteAddress,
	DiffSuppressFunc: tunnelRemoteAddressEqual,
}

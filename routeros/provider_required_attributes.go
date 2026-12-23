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

// reDnsName is a DNS name, loosely: RouterOS has the last word. It takes "-x"
// and "ü" too, and the name of an interface only if it passes for a DNS name
// (measured on 7.25.3: "ether1", but not "bridge 1", "wg/home" or "<pppoe-x>").
var reDnsName = regexp.MustCompile(`^[^\s,;:/%@<>"]+$`)

// validateTunnelRemoteAddress accepts what RouterOS takes as the remote end
// of a tunnel: an IP address (fe80::1%ether1 too) or a DNS name, with @vrf
// behind it as an option. An interface behind a DNS name is refused, because
// RouterOS drops it.
func validateTunnelRemoteAddress(i interface{}, k string) ([]string, []error) {
	address, vrf := cutVrf(i.(string))
	_, err := netip.ParseAddr(address)
	if (err != nil && !reDnsName.MatchString(address)) || (vrf == "" && strings.HasSuffix(i.(string), "@")) {
		return nil, []error{fmt.Errorf("%s: %q is neither an IP address nor a DNS name (optionally with a VRF: "+
			"192.0.2.1@vrf1)", k, i)}
	}
	return nil, nil
}

// cutVrf splits an address from the VRF behind it.
func cutVrf(s string) (address, vrf string) {
	if i := strings.LastIndex(s, "@"); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, ""
}

// tunnelRemoteAddressEqual: RouterOS leaves out the VRF main and writes an
// IPv6 address in its short form. It drops an interface behind "::" (measured
// on 7.25.3: "::%ether1" reads as "::" does), so that is no change either.
func tunnelRemoteAddressEqual(_, old, new string, _ *schema.ResourceData) bool {
	normalize := func(s string) [2]string {
		address, vrf := cutVrf(s)
		if vrf == "main" {
			vrf = ""
		}
		if a, err := netip.ParseAddr(address); err == nil {
			if a.WithZone("").IsUnspecified() {
				a = a.WithZone("")
			}
			address = a.String()
		}
		return [2]string{address, vrf}
	}
	return old != "" && normalize(old) == normalize(new)
}

// ipAddressEqual compares IP addresses without a VRF, however they are written.
func ipAddressEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, err1 := netip.ParseAddr(old)
	n, err2 := netip.ParseAddr(new)
	return err1 == nil && err2 == nil && o.Unmap() == n.Unmap()
}

// ipTextEqual compares IP addresses where RouterOS keeps an IPv4 address that is
// mapped to IPv6 (::ffff:192.0.2.1) apart from the IPv4 address.
func ipTextEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, err1 := netip.ParseAddr(old)
	n, err2 := netip.ParseAddr(new)
	return err1 == nil && err2 == nil && o == n
}

// PropTunnelRemoteAddressRw is the remote address of a tunnel that RouterOS
// does not add without one.
var PropTunnelRemoteAddressRw = propTunnelRemoteAddressRw("The remote end of the tunnel: an IP address " +
	"(`0.0.0.0` for any) or a DNS name, optionally with a VRF (`192.0.2.1@vrf1`).")

// propGre6RemoteAddressRw is the same for a GRE6 tunnel.
var propGre6RemoteAddressRw = propTunnelRemoteAddressRw("The remote end of the tunnel: an IPv6 address " +
	"(`::` for any) or a DNS name, optionally with a VRF (`2001:db8::1@vrf1`).")

func propTunnelRemoteAddressRw(description string) *schema.Schema {
	return &schema.Schema{
		Type:             schema.TypeString,
		Required:         true,
		Description:      description,
		ValidateFunc:     validateTunnelRemoteAddress,
		DiffSuppressFunc: tunnelRemoteAddressEqual,
	}
}

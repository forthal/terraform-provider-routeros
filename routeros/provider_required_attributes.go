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

// validateGre6RemoteAddress leaves more to RouterOS: the remote end of a GRE6
// tunnel can also be an interface, whose name can have almost any character,
// and a DNS name can have an interface behind it (peer.example.net%ether1).
func validateGre6RemoteAddress(i interface{}, k string) ([]string, []error) {
	host, vrf := cutVrf(i.(string))
	_, err := netip.ParsePrefix(host)
	if host == "" || err == nil || (vrf == "" && strings.HasSuffix(i.(string), "@")) {
		return nil, []error{fmt.Errorf("%s: %q is neither an IPv6 address nor a DNS name or an interface "+
			"(optionally with a VRF: 2001:db8::1@vrf1); use :: for any address", k, i)}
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
// IPv6 address in its short form.
func tunnelRemoteAddressEqual(_, old, new string, _ *schema.ResourceData) bool {
	normalize := func(s string) [2]string {
		address, vrf := cutVrf(s)
		if vrf == "main" {
			vrf = ""
		}
		if a, err := netip.ParseAddr(address); err == nil {
			address = a.String()
		}
		return [2]string{address, vrf}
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

// propGre6RemoteAddressRw is the same for a GRE6 tunnel.
var propGre6RemoteAddressRw = &schema.Schema{
	Type:     schema.TypeString,
	Required: true,
	Description: "The remote end of the tunnel: an IPv6 address (`::` for any), a DNS name or an interface, " +
		"optionally with an interface and a VRF behind it (`fe80::1%ether1`, `2001:db8::1@vrf1`).",
	ValidateFunc:     validateGre6RemoteAddress,
	DiffSuppressFunc: tunnelRemoteAddressEqual,
}

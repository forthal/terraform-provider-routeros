package routeros

import (
	"context"
	"net/netip"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// reverseProxyAddressDiff replaces a rule that goes from an IPv6 address to an IPv4 one.
// RouterOS takes the IPv4 address in place, and keeps the IPv6 one (measured on 7.24.8, 7.25.3
// and 7.26rc4): the rule would go on with the old server, and every plan would show the change
// again. From IPv4 to IPv6, and within one family, it changes the rule.
func reverseProxyAddressDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if d.Id() == "" || !d.HasChange("ip_address") || !d.NewValueKnown("ip_address") {
		return nil
	}
	o, n := d.GetChange("ip_address")
	from, err1 := netip.ParseAddr(o.(string))
	to, err2 := netip.ParseAddr(n.(string))
	if err1 == nil && err2 == nil && from.Is6() && to.Is4() {
		return d.ForceNew("ip_address")
	}
	return nil
}

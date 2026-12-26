package routeros

import (
	"context"
	"net/netip"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// reverseProxyAddressDiff replaces a rule that goes from an IPv6 address to an IPv4 one.
// RouterOS takes the IPv4 address in place, and keeps the IPv6 one (measured on 7.24.8, 7.25.3
// and 7.26rc4): the rule would go on with the old server, and every plan would show the change
// again. From IPv4 to IPv6, and within one family, it changes the rule. An address that is not
// known yet can be an IPv4 one, and the apply cannot replace what the plan was to change.
func reverseProxyAddressDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if d.Id() == "" || !d.HasChange("ip_address") {
		return nil
	}
	o, n := d.GetChange("ip_address")
	if from, err := netip.ParseAddr(o.(string)); err != nil || !from.Is6() {
		return nil
	}
	if to, err := netip.ParseAddr(n.(string)); !d.NewValueKnown("ip_address") || err == nil && to.Is4() {
		return d.ForceNew("ip_address")
	}
	return nil
}

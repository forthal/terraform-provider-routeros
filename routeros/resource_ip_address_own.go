package routeros

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func ipAddressDiff() schema.CustomizeDiffFunc {
	return func(ctx context.Context, d *schema.ResourceDiff, m interface{}) error {
		if d.Id() != "" {
			old, _ := d.GetChange("address")
			if err := missingPrefixLength(d.GetRawConfig(), old.(string)); err != nil {
				return err
			}
		}
		return unknownWith("network", "address")(ctx, d, m)
	}
}

// missingPrefixLength refuses an address without a prefix length in the
// configuration of an item that is no /32 on the router. Terraform took it for
// a change that never went away before, so there are such configurations, and a
// /32 can cut the user off from the router. An address that is not known in the
// plan is refused in the apply.
func missingPrefixLength(config cty.Value, old string) error {
	if config.IsNull() {
		return nil
	}
	address := config.GetAttr("address")
	if address.IsNull() || !address.IsKnown() || strings.Contains(address.AsString(), "/") {
		return nil
	}
	_, length, found := strings.Cut(old, "/")
	if !found || length == "32" {
		return nil
	}
	return fmt.Errorf("address %[1]q has no prefix length and the router has /%[2]s: write \"%[1]s/%[2]s\" to keep it, or \"%[1]s/32\"",
		address.AsString(), length)
}

// ipAddressUpdate sends the network that belongs to a new address when the
// configuration leaves it out: RouterOS 7.25 keeps the old network of a /32,
// also when it is not sent. The network somebody has set for a point-to-point
// link stays as long as the address is a /32: it goes with every update
// (sentWithEveryUpdate).
func ipAddressUpdate(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		networkOf := func(address interface{}) (network string, isHost bool) {
			p, err := netip.ParsePrefix(normalizePrefix(address.(string)))
			if err != nil {
				return "", true
			}
			return p.Masked().Addr().String(), p.IsSingleIP()
		}
		config := d.GetRawConfig()
		old, new := d.GetChange("address")
		if err := missingPrefixLength(config, old.(string)); err != nil {
			d.Partial(true) // nothing was sent
			return diag.FromErr(err)
		}
		oldNetwork, _ := networkOf(old)
		network, isHost := networkOf(new)
		if !config.IsNull() && isLeftOut(config.GetAttr("network")) && (d.Get("network").(string) == oldNetwork || !isHost) {
			if err := d.Set("network", network); err != nil {
				return diag.FromErr(err)
			}
		}
		return ResourceUpdate(ctx, s, d, m)
	}
}

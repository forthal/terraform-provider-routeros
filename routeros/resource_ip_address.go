package routeros

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*2",
    "actual-interface": "vlan2",
    "address": "10.0.0.1/24",
    "disabled": "false",
    "dynamic": "false",
    "interface": "vlan15",
    "invalid": "false",
    "network": "10.0.0.0"
  },
*/

// ResourceIPAddress https://wiki.mikrotik.com/wiki/Manual:IP/Address
func ResourceIPAddress() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/address"),
		MetaId:           PropId(Id),

		"address": {
			Type:     schema.TypeString,
			Required: true,
			Description: "IP address with a prefix length, such as `192.0.2.1/24`. Without one a new address is a /32, and " +
				"an existing one that is not a /32 is refused.",
			ValidateFunc:     validation.All(validation.StringIsNotEmpty, ValidationIpAddress),
			DiffSuppressFunc: addressForm.suppress,
		},
		"actual_interface": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Name of the actual interface the logical one is bound to.",
		},
		KeyComment:   PropCommentRw,
		KeyDisabled:  PropDisabledRw,
		KeyDynamic:   PropDynamicRo,
		KeyInterface: PropInterfaceRw,
		KeyInvalid:   PropInvalidRo,
		"network": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true,
			Description: "IP address for the network. For point-to-point links it should be the address of the " +
				"remote end. Starting from v5RC6 this parameter is configurable only for addresses with /32 netmask " +
				"(point to point links). Left out, it follows the address, except for a /32 whose network is another " +
				"address: that is taken for the remote end of a point-to-point link and stays as long as the address is a /32.",
			ValidateFunc: validation.IsIPAddress,
		},
		"slave": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether address belongs to an interface which is a slave port to some other master interface",
		},
		KeyVrf: {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The VRF table of the interface the address is on.",
		},
	}
	return &schema.Resource{
		CreateContext: sendFull(map[string]shortForm{"address": addressForm}, DefaultCreate(resSchema)),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: sendFull(map[string]shortForm{"address": addressForm}, ipAddressUpdate(resSchema)),
		CustomizeDiff: func(ctx context.Context, d *schema.ResourceDiff, m interface{}) error {
			if d.Id() != "" {
				old, _ := d.GetChange("address")
				if err := missingPrefixLength(d.GetRawConfig(), old.(string)); err != nil {
					return err
				}
			}
			return unknownWith("network", "address")(ctx, d, m)
		},
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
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

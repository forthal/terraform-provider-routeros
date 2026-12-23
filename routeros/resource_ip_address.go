package routeros

import (
	"context"
	"net/netip"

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
			Type:             schema.TypeString,
			Required:         true,
			Description:      "IP address. Without a prefix length it is a /32.",
			ValidateFunc:     ValidationIpAddress,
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
				"(point to point links). Left out, it follows the address.",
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
		CustomizeDiff: unknownWith("network", "address"),
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}

// ipAddressUpdate sends the network that belongs to a new address when the
// configuration leaves it out: RouterOS keeps the old network of a /32, also
// when it is not sent (measured on 7.25.3). The network somebody has set for a
// point-to-point link stays.
func ipAddressUpdate(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		networkOf := func(address interface{}) string {
			p, err := netip.ParsePrefix(normalizePrefix(address.(string)))
			if err != nil {
				return ""
			}
			return p.Masked().Addr().String()
		}
		config := d.GetRawConfig()
		old, new := d.GetChange("address")
		if !config.IsNull() && isLeftOut(config.GetAttr("network")) && d.Get("network").(string) == networkOf(old) {
			if err := d.Set("network", networkOf(new)); err != nil {
				return diag.FromErr(err)
			}
		}
		return ResourceUpdate(ctx, s, d, m)
	}
}

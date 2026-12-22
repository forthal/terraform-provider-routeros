package routeros

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*5",
    "disabled": "false",
    "invalid": "false",
    "name": "sip",
    "ports": "5060,5061",
    "sip-direct-media": "true",
    "sip-timeout": "1h"
  }
*/

// ResourceIpFirewallServicePort https://help.mikrotik.com/docs/spaces/ROS/pages/130220087/NAT
func ResourceIpFirewallServicePort() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/firewall/service-port"),
		// By name: a RouterOS release with another helper may number them anew.
		MetaId: PropId(Name),

		KeyDisabled: PropDisabledRw,
		KeyInvalid:  PropInvalidRo,
		KeyName: {
			Type:     schema.TypeString,
			Required: true,
			Description: "Name of the helper: `dccp`, `ftp`, `h323`, `irc`, `pptp`, `rtsp`, `sctp`, `sip`, `tftp` or " +
				"`udplite`. RouterOS has a fixed set of them, which cannot be added or removed.",
			// The other helper is another item. Delete only removes this one from the state.
			ForceNew: true,
		},
		"ports": {
			// RouterOS keeps the order, which means nothing here.
			Type:     schema.TypeSet,
			Optional: true,
			Elem: &schema.Schema{
				Type:         schema.TypeInt,
				ValidateFunc: validation.IntBetween(0, 65535),
			},
			Description: "Ports the helper watches. `[]` removes them; leaving the attribute out does not change them " +
				"on the router.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"sip_direct_media": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Whether the media of a SIP call may go directly between the two ends, not through the " +
				"router. Only for `sip`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"sip_timeout": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Timeout of SIP connections. Only for `sip`.",
			ValidateFunc:     ValidationTime,
			DiffSuppressFunc: TimeEqual,
		},
	}

	// RouterOS leaves out the ports when there are none.
	read := readAnew(resSchema, DefaultRead(resSchema), "ports")
	createUpdate := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, metadata := TerraformResourceDataToMikrotik(resSchema, d)
		// The name picks the item; it is not an argument of set.
		name := item[KeyName]
		delete(item, KeyName)

		res, err := ReadItems(&ItemId{Name, name}, metadata.Path, m.(Client))
		if err != nil {
			return diag.FromErr(err)
		}
		if len(*res) == 0 {
			return diag.Errorf("RouterOS has no %v item with the name %q", metadata.Path, name)
		}
		if len(item) > 0 {
			if _, err = UpdateItem(&ItemId{Id, (*res)[0].GetID(Id)}, metadata.Path, item, m.(Client)); err != nil {
				return diag.FromErr(err)
			}
		}
		d.SetId(name)
		return nil
	}

	return &schema.Resource{
		Description: "A connection tracking helper of the firewall (`/ip/firewall/service-port`), also known as an " +
			"application layer gateway. Destroying the resource leaves the helper on the router as it is.",

		CreateContext: thenRead(resSchema, createUpdate, read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, createUpdate, read),
		DeleteContext: DefaultSystemDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: importStatic(resSchema),
		},

		Schema: resSchema,
	}
}

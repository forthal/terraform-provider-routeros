package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".about": "main vrf not suitable for export",
    ".id": "*1",
    "disabled": "false",
    "inactive": "false",
    "label-allocation-policy": "per-prefix",
    "name": "bgp-mpls-vpn-1",
    "route-distinguisher": "123",
    "vrf": "main"
  }
*/

// https://help.mikrotik.com/docs/spaces/ROS/pages/331612228/routing+bgp#id-/routing/bgp-/routing/bgp/vpn
func ResourceRoutingBgpVpn() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/routing/bgp/vpn"),
		MetaId:           PropId(Id),

		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		"export": {
			Type:     schema.TypeList,
			Optional: true,
			Description: "A group of parameters associated with the route export. " +
				"Leaving the block out of the configuration clears its fields on the router.",
			MaxItems: 1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"filter_chain": {
						Type:        schema.TypeString,
						Optional:    true,
						Description: "The name of the routing filter chain that is used to filter prefixes before exporting.",
					},
					"filter_select": {
						Type:        schema.TypeString,
						Optional:    true,
						Description: "The name of the select filter chain that is used to select prefixes to be exported exporting.",
					},
					"redistribute": {
						Type:        schema.TypeSet,
						Optional:    true,
						Elem:        ListElem("bgp", "connected", "dhcp", "fantasy", "isis", "modem", "ospf", "rip", "slaac", "static", "vpn"),
						Description: "Enable redistribution of specified route types from VRF to VPNv4.",
					},
					"route_targets": {
						Type:     schema.TypeSet,
						Optional: true,
						Elem: &schema.Schema{
							Type: schema.TypeString,
						},
						Description: "List of route targets added when exporting VPNv4 routes. The accepted RT format is similar " +
							"to the one for Route Distinguishers.",
					},
				},
			},
		},
		"import": {
			Type:     schema.TypeList,
			Optional: true,
			Description: "A group of parameters associated with the route import. " +
				"Leaving the block out of the configuration clears its fields on the router.",
			MaxItems: 1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"filter_chain": {
						Type:        schema.TypeString,
						Optional:    true,
						Description: "The name of the routing filter chain that is used to filter prefixes during import.",
					},
					"route_targets": {
						Type:     schema.TypeSet,
						Optional: true,
						Elem: &schema.Schema{
							Type: schema.TypeString,
						},
						Description: "List of route targets that will be used to import VPNv4 routes. The accepted RT format is " +
							"similar to the one for Route Distinguishers.",
					},
				},
			},
		},
		KeyInactive: PropInactiveRo,
		"instance": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Name of the instance this VPN is assigned to.",
		},
		"label_allocation_policy": {
			Type:         schema.TypeString,
			Required:     true,
			Description:  "Label allocationpolicy.",
			ValidateFunc: validation.StringInSlice([]string{"per-prefix", "per-vrf"}, false),
		},
		KeyName: PropName("VPN instance name."),
		"route_distinguisher": {
			Type:     schema.TypeString,
			Required: true,
			Description: "Helps to distinguish between overlapping routes from multiple VRFs. Should be unique " +
				"per VRF. Accepts 3 types of formats.",
		},
		KeyVrf: {
			Type:        schema.TypeString,
			Required:    true,
			Description: PropVrfRw.Description,
		},
	}

	return upgradeStringsToLists(&schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}, "export.redistribute")
}

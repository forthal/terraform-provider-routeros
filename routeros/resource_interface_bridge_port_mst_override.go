package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*1",
    "disabled": "false",
    "dynamic": "false",
    "identifier": "1",
    "interface": "ether3",
    "internal-path-cost": "100",
    "priority": "0x20"
  }
*/

// ResourceInterfaceBridgePortMstOverride https://help.mikrotik.com/docs/spaces/ROS/pages/21725254/Spanning+Tree+Protocol
func ResourceInterfaceBridgePortMstOverride() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/bridge/port/mst-override"),
		MetaId:           PropId(Id),
		MetaSkipFields:   PropSkipFields("debug_info"),

		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"identifier": {
			Type:         schema.TypeInt,
			Required:     true,
			Description:  "Number of the MST instance, from 1 to 31, as in `routeros_interface_bridge_msti`.",
			ValidateFunc: validation.IntBetween(1, 31),
		},
		KeyInterface: {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Port of a bridge that runs MSTP.",
		},
		"internal_path_cost": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "Path cost of the port in the instance, from 1 to 200000000. Without one, RouterOS takes the " +
				"cost from the speed of the interface.",
			ValidateFunc:     validation.IntBetween(1, 200000000),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"priority": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Priority of the port in the instance, in steps of 16: `0x00`, `0x10` to `0xf0`. RouterOS " +
				"does not take a decimal number here.",
			ValidateFunc: validation.StringInSlice([]string{"0x00", "0x10", "0x20", "0x30", "0x40", "0x50", "0x60",
				"0x70", "0x80", "0x90", "0xa0", "0xb0", "0xc0", "0xd0", "0xe0", "0xf0"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	// RouterOS reports internal-path-cost only while it is set.
	read := readAnew(resSchema, DefaultRead(resSchema), "internal_path_cost")

	return &schema.Resource{
		Description: "Priority and path cost of a bridge port in one MST instance " +
			"(`/interface/bridge/port/mst-override`).",

		CreateContext: thenRead(resSchema, DefaultCreate(resSchema), read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, DefaultUpdate(resSchema), read),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: importStatic(resSchema),
		},

		Schema: resSchema,
	}
}

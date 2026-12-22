package routeros

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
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
				"cost from the speed of the interface. Removing it from the configuration does not change it on the " +
				"router; replace the resource to go back to the automatic cost.",
			ValidateFunc:     validation.IntBetween(1, 200000000),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"priority": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Priority of the port in the instance, in steps of 16: `0x00`, `0x10` to `0xf0`, or the " +
				"same as a decimal number. Removing it from the configuration does not change it on the router.",
			ValidateFunc:     validateMstPortPriority,
			DiffSuppressFunc: HexEqual,
		},
	}

	// RouterOS reports internal-path-cost only while it is set.
	read := readAnew(resSchema, DefaultRead(resSchema), "internal_path_cost")

	return &schema.Resource{
		Description: "Priority and path cost of a bridge port in one MST instance " +
			"(`/interface/bridge/port/mst-override`). A change can block ports for a moment, while the spanning tree settles.",

		CreateContext: thenRead(resSchema, mstPortPriority(DefaultCreate(resSchema)), read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, mstPortPriority(DefaultUpdate(resSchema)), read),
		DeleteContext: deleteStatic(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: importStatic(resSchema),
		},

		Schema: resSchema,
	}
}

func validateMstPortPriority(i interface{}, k string) ([]string, []error) {
	v := i.(string)
	if n, err := strconv.ParseUint(v, 0, 8); err != nil || n%0x10 != 0 || !reMstPriority.MatchString(v) {
		return nil, []error{fmt.Errorf("expected %s to be a multiple of 16 (0x10) from 0 to 240 (0xf0), got %q", k, v)}
	}
	return nil, nil
}

// mstPortPriority sends the priority as RouterOS lists it: it takes 0x20 and
// 0xf0 here, but neither 32 nor 0xF0.
func mstPortPriority(change crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if v := d.Get("priority").(string); v != "" {
			n, err := strconv.ParseUint(v, 0, 8)
			if err != nil {
				return diag.FromErr(err)
			}
			if err := d.Set("priority", fmt.Sprintf("0x%02x", n)); err != nil {
				return diag.FromErr(err)
			}
		}
		return change(ctx, d, m)
	}
}

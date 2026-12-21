package routeros

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
[
  {
    ".id": "*1",
    "bridge": "bridge",
    "comment": "Management",
    "current-tagged": "bridge,ether2,ether3",
    "current-untagged": "",
    "disabled": "false",
    "dynamic": "false",
    "tagged": "ether2,ether4,ether5,bridge,ether3",
    "untagged": "",
    "vlan-ids": "2"
  },
  {...}
]
*/

// ResourceInterfaceBridgeVlan https://wiki.mikrotik.com/wiki/Manual:Interface/Bridge#Bridge_VLAN_Filtering
func ResourceInterfaceBridgeVlan() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/bridge/vlan"),
		MetaId:           PropId(Id),
		MetaSkipFields:   PropSkipFields("debug_info"),

		"bridge": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "The bridge interface which the respective VLAN entry is intended for.",
		},
		KeyComment: PropCommentRw,
		"current_tagged": {
			Type:     schema.TypeList,
			Computed: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "Ports currently tagged in this VLAN, sorted by name.",
		},
		"current_untagged": {
			Type:     schema.TypeList,
			Computed: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "Ports currently untagged in this VLAN, sorted by name.",
		},
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"managed": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Read-only `managed` value RouterOS reports.",
		},
		"mvrp_forbidden": {
			Type:     schema.TypeList,
			Optional: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description:      "Ports that ignore all MRP messages and remains Not Registered (MT), as well as disables applicant from declaring specific VLAN ID (available since RouterOS 7.15).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"tagged": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "Interface list with a VLAN tag adding action in egress. This setting accepts comma " +
				"separated values. E.g. tagged=ether1,ether2.",
		},
		"untagged": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "Interface list with a VLAN tag removing action in egress. This setting accepts comma " +
				"separated values. E.g. untagged=ether3,ether4",
		},
		"vlan_ids": {
			Type:     schema.TypeSet,
			Required: true,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Description: "The list of VLAN IDs for certain port configuration. This setting accepts VLAN ID range " +
				"as well as comma separated values. E.g. `vlan-ids=[\"100-115\",\"120\",\"122\",\"128-130\"]`.",
		},
	}

	return &schema.Resource{
		CreateContext: bridgeVlanSortCurrent(DefaultCreate(resSchema)),
		ReadContext:   bridgeVlanSortCurrent(DefaultRead(resSchema)),
		UpdateContext: bridgeVlanSortCurrent(DefaultUpdate(resSchema)),
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema:        resSchema,
		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    ResourceInterfaceBridgeVlanV0().CoreConfigSchema().ImpliedType(),
				Upgrade: stateMigrationScalarToList("vlan_ids"),
				Version: 0,
			},
		},
	}
}

// bridgeVlanSortCurrent sorts current_tagged and current_untagged. RouterOS
// lists the ports in the order their links came up, so a port that goes down
// and up again would reorder the list without any change to the VLAN.
func bridgeVlanSortCurrent(f func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics,
) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		diags := f(ctx, d, m)
		if diags.HasError() || d.Id() == "" {
			return diags
		}

		for _, key := range []string{"current_tagged", "current_untagged"} {
			ports := d.Get(key).([]interface{})
			sorted := make([]string, len(ports))
			for i, port := range ports {
				sorted[i], _ = port.(string)
			}
			sort.Strings(sorted)
			if err := d.Set(key, sorted); err != nil {
				diags = append(diags, diag.FromErr(err)...)
			}
		}

		return diags
	}
}

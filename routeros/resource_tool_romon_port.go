package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*2",
    "comment": "uplink",
    "cost": "200",
    "disabled": "false",
    "dynamic": "false",
    "forbid": "false",
    "interface": "ether2",
    "secrets": "first,second"
  }
*/

// ResourceToolRomonPort https://help.mikrotik.com/docs/spaces/ROS/pages/8978569/RoMON
func ResourceToolRomonPort() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/tool/romon/port"),
		MetaId:           PropId(Id),

		KeyComment: PropCommentRw,
		"cost": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "Cost of the port, from `0` to `4294967295`. An entry for one interface has priority over " +
				"the entry for `all`.",
			ValidateFunc:     validation.IntAtLeast(0),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyDefault:  PropDefaultRo,
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"forbid": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Whether the interface is kept out of the RoMON network.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyInterface: {
			Type:     schema.TypeString,
			Required: true,
			Description: "Interface that takes part in the RoMON network, or an interface list. RouterOS has an entry " +
				"for `all` from the start, which cannot be added again, removed, or disabled: import it to change its " +
				"`cost`, `forbid` or `secrets`.",
		},
		"secrets": romonSecrets("Secrets that hash the RoMON messages on this port, in place of those of " +
			"`routeros_tool_romon`. " + romonSecretsDescription),
	}

	return &schema.Resource{
		Description: "A port of the RoMON (Router Management Overlay Network) service. The service itself is " +
			"`routeros_tool_romon`.",

		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}

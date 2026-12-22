package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
  {
    ".id": "*AD",
    "comment": "comment",
    "disabled": "false",
    "name": "pppoe-in1",
    "running": "false",
    "service": "",
    "user": ""
  }
*/

// A static PPPoE server interface: binds the session of one user (and service) to a named
// interface. The server itself is routeros_pppoe_server.
// https://help.mikrotik.com/docs/spaces/ROS/pages/2031625/PPPoE#PPPoE-PPPoEServer
func ResourceInterfacePppoeServer() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/pppoe-server"),
		MetaId:           PropId(Id),

		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		KeyInterface: {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Interface the client is connected through, while the session is up.",
		},
		KeyName:    PropName(""),
		KeyRunning: PropRunningRo,
		"service": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "This attribute is required in the ROS 7 version.",
		},
		"user": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "This attribute is required in the ROS 7 version.",
		},
	}

	return &schema.Resource{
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

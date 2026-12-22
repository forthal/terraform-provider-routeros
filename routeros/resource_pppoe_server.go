package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*1",
    "accept-empty-service": "true",
    "accept-untagged": "true",
    "authentication": "pap,chap,mschap1,mschap2",
    "default-profile": "default",
    "disabled": "false",
    "interface": "ether2",
    "invalid": "false",
    "keepalive-timeout": "10",
    "max-mru": "auto",
    "max-mtu": "auto",
    "max-sessions": "unlimited",
    "mrru": "disabled",
    "one-session-per-host": "false",
    "pado-delay": "0",
    "pppoe-over-vlan-range": "",
    "service-name": "service1"
  }
*/

// https://help.mikrotik.com/docs/spaces/ROS/pages/2031625/PPPoE#PPPoE-PPPoEServer
func ResourcePppoeServer() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/pppoe-server/server"),
		MetaId:           PropId(Id),

		"accept_empty_service": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Whether to accept clients whose PADI message has no service name, as well as those " +
				"asking for `service_name`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"accept_untagged": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Whether to accept untagged packets when `pppoe_over_vlan_range` is set; untagged packets " +
				"are always accepted otherwise.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"authentication": {
			Type:        schema.TypeSet,
			Optional:    true,
			Computed:    true,
			Description: "Authentication methods the server accepts.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.StringInSlice([]string{"mschap2", "mschap1", "chap", "pap"}, false),
			},
		},
		KeyComment: PropCommentRw,
		"default_profile": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "PPP profile for the sessions, unless the user's profile says otherwise.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyDisabled: PropDisabledRw,
		KeyInterface: {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Interface that the clients are connected to.",
		},
		KeyInvalid: PropInvalidRo,
		"keepalive_timeout": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Time after which the router starts to send keepalive packets every second. A client that " +
				"sends no traffic and no keepalive response for twice this time is disconnected. `disabled` " +
				"turns keepalive off.",
			DiffSuppressFunc: TimeEqual,
		},
		"max_mru": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Maximum Receive Unit, or `auto`. The optimal value is the MTU of the interface the tunnel " +
				"runs over minus 20 (1480 on a 1500-byte Ethernet link).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"max_mtu": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Maximum Transmission Unit, or `auto`. The optimal value is the MTU of the interface the " +
				"tunnel runs over minus 20 (1480 on a 1500-byte Ethernet link).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"max_sessions": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Maximum number of clients the server serves, or `unlimited`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"mrru": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Maximum packet size that can be received on the link, or `disabled`. A packet bigger " +
				"than the tunnel MTU is split into several, so full-size IP or Ethernet packets can be sent over " +
				"the tunnel.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"one_session_per_host": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Allow only one session per host (by MAC address): a new session from the same host closes " +
				"the old one.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"pado_delay": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Delay before the server answers a PADI message, to let other servers answer first.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
			ValidateFunc:     ValidationNumber(0, 10000),
		},
		"pppoe_over_vlan_range": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     ListElem(),
			Description: "VLAN IDs on which the server also accepts 802.1Q tagged packets from clients and replies " +
				"on the same VLAN, as single IDs and ranges, for example `[\"100-115\", \"120\"]`.",
		},
		"service_name": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "The PPPoE service name. The server accepts clients whose PADI message asks for this " +
				"service name, or for none.",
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
	}, "pppoe_over_vlan_range")
}

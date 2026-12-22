package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*1",
    "area": "backbone",
    "cost": "1",
    "dead-interval": "40s",
    "dynamic": "false",
    "hello-interval": "10s",
    "inactive": "true",
    "instance-id": "0",
    "priority": "128",
    "retransmit-interval": "5s",
    "transmit-delay": "1s",
    "type": "virtual-link",
    "use-bfd": "false",
    "vlink-neighbor-id": "10.0.0.2",
    "vlink-transit-area": "area1"
  }
*/

// ResourceRoutingOspfInterface https://help.mikrotik.com/docs/spaces/ROS/pages/9863229/OSPF
func ResourceRoutingOspfInterface() *schema.Resource {
	timeRw := func(description string) *schema.Schema {
		return &schema.Schema{
			Type:             schema.TypeString,
			Optional:         true,
			Description:      description,
			ValidateFunc:     ValidationTime,
			DiffSuppressFunc: TimeEqual,
		}
	}
	// A string RouterOS does not report while it is not set: "" unsets it.
	unsettableRw := func(description string, validate schema.SchemaValidateFunc) *schema.Schema {
		if validate != nil {
			validate = validation.Any(validation.StringIsEmpty, validate)
		}
		return &schema.Schema{
			Type:             schema.TypeString,
			Optional:         true,
			Description:      description + " An empty string removes the value.",
			ValidateFunc:     validate,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		}
	}
	authKey := unsettableRw("Key of the authentication, the same on all routers of the network segment. RouterOS hides it "+
		"from a user without the policy `sensitive`: a change made on the router is then not detected. Leaving the "+
		"attribute out does not change the key on the router.", nil)
	authKey.Sensitive = true

	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/routing/ospf/interface"),
		MetaId:           PropId(Id),
		// "passive" is a flag: RouterOS takes passive=no for set, too.
		MetaSetUnsetFields: PropSetUnsetFields("address", "auth", "auth_key", "interface", "passive",
			"vlink_neighbor_id", "vlink_transit_area"),

		"address": unsettableRw("Address of the OSPF interface: an IP address, an interface, or both "+
			"(`fe80::1%ether1`).", nil),
		"area": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "OSPF area the interface belongs to. For a virtual link it is the backbone area.",
		},
		"auth": unsettableRw("Authentication of the OSPF messages: `simple`, `md5`, `sha1`, `sha256`, `sha384` or "+
			"`sha512`.", validation.StringInSlice([]string{"simple", "md5", "sha1", "sha256", "sha384", "sha512"}, false)),
		"auth_id": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "ID of the key, used with MD5 and SHA authentication.",
			ValidateFunc:     validation.IntBetween(0, 255),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"auth_key": authKey,
		"bdr": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Backup designated router of the network segment.",
		},
		KeyComment: PropCommentRw,
		"cost": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Cost of the interface as a link state metric.",
			ValidateFunc:     validation.IntBetween(1, 65535),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"dead_interval": timeRw("Time without HELLO messages after which a neighbor is declared dead."),
		KeyDisabled:     PropDisabledRw,
		"dr": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Designated router of the network segment.",
		},
		KeyDynamic:       PropDynamicRo,
		"hello_interval": timeRw("Time between the HELLO messages the router sends."),
		KeyInactive:      PropInactiveRo,
		"instance_id": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Instance ID of OSPFv3.",
			ValidateFunc:     validation.IntBetween(0, 255),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyInterface: unsettableRw("Interface OSPF runs on.", nil),
		"passive": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Whether the router neither sends nor receives OSPF messages on the interface.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"priority": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Priority of the router in the election of the designated router.",
			ValidateFunc:     validation.IntBetween(0, 255),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"retransmit_interval": timeRw("Time after which a lost link state advertisement is sent again."),
		"state": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "State of the interface, such as `down`, `dr` or `ptp`.",
		},
		"transmit_delay": timeRw("Estimated time to send a link state update on the interface."),
		"type": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Network type of the interface: `broadcast`, `nbma`, `ptmp`, `ptmp-broadcast`, `ptp`, " +
				"`ptp-unnumbered` or `virtual-link`.",
			ValidateFunc: validation.StringInSlice([]string{"broadcast", "nbma", "ptmp", "ptmp-broadcast", "ptp",
				"ptp-unnumbered", "virtual-link"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"use_bfd": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Whether to use BFD to detect the loss of a neighbor faster.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"vlink_neighbor_id": unsettableRw("Router ID of the neighbor at the other end of the virtual link.",
			validation.IsIPv4Address),
		"vlink_remote_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Address of the neighbor at the other end of the virtual link.",
		},
		"vlink_transit_area": unsettableRw("Area, other than the backbone, that both routers of the virtual link "+
			"belong to.", nil),
	}

	read := readAnew(resSchema, DefaultRead(resSchema), "auth_id", "use_bfd")

	return &schema.Resource{
		Description: "A static OSPF interface (`/routing/ospf/interface`), such as a virtual link. Interfaces that " +
			"are matched by a template are in `routeros_routing_ospf_interface_template`.",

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

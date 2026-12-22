package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*2",
    "address": "192.0.2.10",
    "comment": "static",
    "complete": "false",
    "dhcp": "false",
    "disabled": "false",
    "dynamic": "false",
    "interface": "ether2",
    "invalid": "true",
    "mac-address": "02:00:00:00:00:10",
    "published": "false",
    "vrf": "main"
  }
*/

// ResourceIpArp https://help.mikrotik.com/docs/spaces/ROS/pages/100892687/ARP
func ResourceIpArp() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/arp"),
		MetaId:           PropId(Id),

		"address": {
			Type:         schema.TypeString,
			Required:     true,
			Description:  "IP address to be mapped.",
			ValidateFunc: validation.IsIPv4Address,
		},
		KeyComment: PropCommentRw,
		"complete": {
			Type:     schema.TypeBool,
			Computed: true,
			Description: "Whether the entry is complete: RouterOS shows it while the ARP status is permanent, " +
				"reachable, stale, probe or delay.",
		},
		"dhcp": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether the entry was added by a DHCP server.",
		},
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		KeyInterface: {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Interface the IP address is reached through.",
		},
		KeyInvalid:    PropInvalidRo,
		KeyMacAddress: PropMacAddressRw("MAC address the IP address is mapped to. RouterOS uses `00:00:00:00:00:00` when it is left out.", false),
		"published": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Static proxy-ARP entry for this IP address: when an ARP query for it is received, the " +
				"router answers with its own MAC address. The router answers only while it has an active route " +
				"towards the address.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"status": {
			Type:     schema.TypeString,
			Computed: true,
			Description: "State of the ARP entry: `delay`, `failed`, `incomplete`, `permanent`, `probe`, " +
				"`reachable` or `stale`.",
		},
		KeyVrf: {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "VRF of the interface.",
		},
	}

	read := readAnew(resSchema, DefaultRead(resSchema))

	return &schema.Resource{
		Description: "A static entry of the ARP table (`/ip/arp`).",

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

package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*5",
    "bridge": "bridge",
    "disabled": "false",
    "dynamic": "false",
    "external": "false",
    "interface": "ether3",
    "invalid": "false",
    "local": "false",
    "mac-address": "02:00:00:00:00:20",
    "on-interface": "ether3",
    "vid": "10"
  }
*/

// ResourceInterfaceBridgeHost https://help.mikrotik.com/docs/spaces/ROS/pages/328068/Bridging+and+Switching
func ResourceInterfaceBridgeHost() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/bridge/host"),
		MetaId:           PropId(Id),
		// Counts down.
		MetaSkipFields: PropSkipFields("dhcpv4_expires_after"),

		"aged": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether the entry has expired on this side of an MLAG bond.",
		},
		"aged_peer": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether the entry has expired on the other side of an MLAG bond.",
		},
		"bridge": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Bridge the entry belongs to.",
		},
		KeyComment: PropCommentRw,
		"dhcpv4_ip": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "IPv4 address of the MAC address in the DHCP snooping table.",
		},
		"dhcpv4_server_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "DHCP server that gave the address.",
		},
		"dhcpv4_status": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "State of the entry in the DHCP snooping table.",
		},
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"external": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether the entry comes from another table, such as that of a switch chip.",
		},
		KeyInterface: {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Bridge port to send the packets for the MAC address to.",
		},
		KeyInvalid: PropInvalidRo,
		"local": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether the entry is of the bridge itself.",
		},
		KeyMacAddress: PropMacAddressRw("MAC address of the host.", true),
		"on_interface": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Bridge port the host is on.",
		},
		"remote_ip": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Remote end of the VXLAN tunnel the host is behind.",
		},
		"vid": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "VLAN ID the entry is for, from 1 to 4094. It has an effect only on a bridge with " +
				"`vlan_filtering = true`. Removing it from the configuration does not change it on the router; replace " +
				"the resource for an entry without one.",
			ValidateFunc:     validation.IntBetween(1, 4094),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	// RouterOS leaves out a VLAN ID that is not set.
	read := readAnew(resSchema, DefaultRead(resSchema), "vid")

	return &schema.Resource{
		Description: "A static entry of the MAC address table of a bridge (`/interface/bridge/host`). It ties the MAC " +
			"address to one port: behind another one the host is not reached, the computer you manage the router from " +
			"included.",

		CreateContext: thenRead(resSchema, DefaultCreate(resSchema), read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, DefaultUpdate(resSchema), read),
		DeleteContext: deleteStatic(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: importStatic(resSchema),
		},

		Schema: resSchema,
	}
}

package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// ResourceInterfaceVlan https://help.mikrotik.com/docs/spaces/ROS/pages/88014957/VLAN
func ResourceInterfaceVlan() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/vlan"),
		MetaId:           PropId(Id),
		// RouterOS rejects an empty forced-mac-address: removing it from the configuration unsets it.
		MetaSetUnsetFields: PropSetUnsetFields("forced_mac_address"),

		KeyArp:        PropArpRw,
		KeyArpAccept:  PropArpAcceptRw,
		KeyArpTimeout: PropArpTimeoutRw,
		KeyComment:    PropCommentRw,
		KeyDisabled:   PropDisabledRw,
		"forced_mac_address": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Static MAC address of the VLAN interface, instead of the MAC address of its parent " +
				"interface. RouterOS 7.25+.",
			ValidateFunc:     validation.IsMACAddress,
			DiffSuppressFunc: MacAddressEqual,
		},
		KeyInterface: PropInterfaceRw,
		KeyL2Mtu:     PropL2MtuRo,
		"l3_hw_offloading": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Layer 3 hardware offloading of the VLAN interface, on switch chips that support it (for " +
				"example CRS3xx). RouterOS reports it only on such devices.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyLoopProtect:             PropLoopProtectRw,
		KeyLoopProtectDisableTime:  PropLoopProtectDisableTimeRw,
		KeyLoopProtectSendInterval: PropLoopProtectSendIntervalRw,
		KeyLoopProtectStatus:       PropLoopProtectStatusRo,
		KeyMacAddress:              PropMacAddressRo,
		KeyMtu:                     PropMtuRw(),
		"mvrp": {
			Type:     schema.TypeBool,
			Optional: true,
			//Default:  false,
			Description: "Specifies whether this VLAN should declare its attributes through Multiple VLAN Registration Protocol (MVRP) as an applicant (available since RouterOS 7.15). " +
				"It can be used to register the VLAN with connected bridges that support MVRP. " +
				"This property only has an effect when use-service-tag is disabled.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyName:    PropNameForceNewRw,
		KeyRunning: PropRunningRo,
		"use_service_tag": {
			Type:     schema.TypeBool,
			Optional: true,
		},
		KeyHwOffloaded: PropHwOffloadedRo,
		KeyVlanId:      PropVlanIdRw("Virtual LAN identifier or tag that is used to distinguish VLANs. Must be equal for all computers that belong to the same VLAN.", false),
	}

	return &schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    ResourceInterfaceVlanV0().CoreConfigSchema().ImpliedType(),
				Upgrade: stateMigrationNameToId(resSchema[MetaResourcePath].Default.(string)),
				Version: 0,
			},
		},

		Schema: resSchema,
	}
}

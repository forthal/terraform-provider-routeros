package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
{
    ".id": "*1",
    "action": "create-enabled",
    "address-ranges": "192.168.88.1-192.168.88.100,192.168.100.1-192.168.100.100",
    "common-name-regexp": "test",
    "disabled": "false",
    "identity-regexp": "test",
    "master-configuration": "cfg1",
    "name-format": "cap1:",
    "radio-mac": "00:00:00:00:00:00",
    "slave-configurations": "cfg1",
    "supported-bands": "2ghz-n,2ghz-g"
}
*/

// https://help.mikrotik.com/docs/display/ROS/WiFi#WiFi-CAPsMANProvisioning
func ResourceWifiProvisioning() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/wifi/provisioning"),
		MetaId:           PropId(Id),

		"action": {
			Type:        schema.TypeString,
			Optional:    true,
			Default:     "none",
			Description: "Provisioning action.",
			ValidateFunc: validation.StringInSlice([]string{"create-disabled", "create-enabled",
				"create-dynamic-enabled", "none", "use-network-config"}, false),
		},
		"address_ranges": {
			Type:        schema.TypeList,
			Optional:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: "Match CAPs by IPs within configured address ranges.",
		},
		KeyComment: PropCommentRw,
		"common_name_regexp": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Regular expression to match radios by common name.",
		},
		KeyDisabled: PropDisabledRw,
		"identity_regexp": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Regular expression to match radios by router identity.",
		},
		"master_configuration": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "If action specifies to create interfaces, then a new master interface with its configuration " +
				"set to this configuration profile will be created.",
		},
		"multi_link_mode": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Multi-link operation (MLO) of Wi-Fi 7 radios: with `auto` and `all` the master and the slave " +
				"interfaces become links of MLD interfaces, with `master` only the master interface, with `disabled` none. " +
				"The provider is tested without a Wi-Fi 7 radio.",
			ValidateFunc: validation.StringInSlice([]string{"all", "auto", "disabled", "master"}, false),
		},
		"name_format": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Specify the format of the CAP interface name creation.",
		},
		"radio_mac": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "MAC address of radio to be matched, empty MAC means match all MAC addresses. `00:00:00:00:00:00` is not considered empty MAC-address.",
			ValidateFunc:     validateMac,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"slave_configurations": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     &schema.Schema{Type: schema.TypeString},
			Description: "If action specifies to create interfaces, then a new slave interface for each configuration " +
				"profile in this list is created.",
		},
		"slave_name_format": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "The name format of the slave CAP interfaces. This option is available in RouterOS starting from version 7.16.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"supported_bands": {
			Type:     schema.TypeList,
			Optional: true,
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.StringInSlice(wifiBands, false),
			},
			Description: "Match CAPs by supported modes.",
		},
		"supported_hw_caps": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem: ListElem("beacon-protection", "channel-switch", "hw-protection-mode", "meshpoint", "mld-station", "mlo",
				"qos-classifier-dscp", "sniffer", "spectral"),
			Description: "Match radios that have all of these capabilities (`hw-caps` in `/interface/wifi/radio`): " +
				"`beacon-protection`, `channel-switch`, `hw-protection-mode`, `meshpoint`, `mld-station` (RouterOS 7.26+), " +
				"`mlo`, `qos-classifier-dscp`, `sniffer`, `spectral`.",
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

package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
{
    ".about": "mode: AP, SSID: wlan, channel: 2462/n",
    ".id": "*1",
    "arp": "enabled",
    "arp-timeout": "auto",
    "bound": "true",
    "configuration": "cfg1",
    "configuration.manager": "capsman",
    "configuration.mode": "ap",
    "default-name": "wifi1",
    "disabled": "false",
    "inactive": "false",
    "l2mtu": "1560",
    "mac-address": "00:00:00:00:00:00",
    "master": "true",
    "name": "wifi1",
    "radio-mac": "00:00:00:00:00:00",
    "running": "true",
    "security.connect-priority": "0"
}
*/

// https://help.mikrotik.com/docs/display/ROS/WiFi#WiFi-Miscellaneousproperties
// https://help.mikrotik.com/docs/display/ROS/WiFi#WiFi-Read-onlyproperties
func ResourceWifi() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/wifi"),
		MetaId:           PropId(Id),
		MetaTransformSet: PropTransformSet("aaa.config: aaa", "channel.config: channel", "configuration.config: configuration",
			"datapath.config: datapath", "interworking.config: interworking", "security.config: security", "steering.config: steering"),

		"aaa": {
			Type:             schema.TypeMap,
			Optional:         true,
			Elem:             &schema.Schema{Type: schema.TypeString},
			Description:      "AAA inline settings.",
			ValidateDiagFunc: ValidationMapKeyNames,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyArp:        PropArpRw,
		KeyArpTimeout: PropArpTimeoutRw,
		"bound": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "A flag whether the interface is currently available for the WiFi manager.",
		},
		"channel": {
			Type:             schema.TypeMap,
			Optional:         true,
			Elem:             &schema.Schema{Type: schema.TypeString},
			Description:      "Channel inline settings.",
			ValidateDiagFunc: ValidationMapKeyNames,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"configuration": {
			Type:             schema.TypeMap,
			Optional:         true,
			Elem:             &schema.Schema{Type: schema.TypeString},
			Description:      "Configuration inline settings.",
			ValidateDiagFunc: ValidationMapKeyNames,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"datapath": {
			Type:             schema.TypeMap,
			Optional:         true,
			Elem:             &schema.Schema{Type: schema.TypeString},
			Description:      "Datapath inline settings.",
			ValidateDiagFunc: ValidationMapKeyNames,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyComment:     PropCommentRw,
		KeyDefaultName: PropDefaultNameRo("The interface's default name."),
		KeyDisabled:    PropDisabledRw,
		"disable_running_check": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "An option to set the running property to true if it is not disabled.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"inactive": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "A flag whether the interface is currently inactive.",
		},
		"interworking": {
			Type:             schema.TypeMap,
			Optional:         true,
			Elem:             &schema.Schema{Type: schema.TypeString},
			Description:      "Interworking inline settings.",
			ValidateDiagFunc: ValidationMapKeyNames,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyL2Mtu: PropL2MtuRw,
		"mac_address": {
			Type:             schema.TypeString,
			Description:      "MAC address (BSSID) to use for the interface.",
			Optional:         true,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"master": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "A flag whether the interface is not a virtual one.",
		},
		"master_interface": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "The corresponding master interface of the virtual one.",
		},
		"mld_interface": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Name of the MLD interface (Wi-Fi 7 multi-link) that this interface is a link of: one with `mld_name`. " +
				"Both need the same SSID and the same security settings. The provider is tested without a Wi-Fi 7 radio.",
		},
		"mld_name": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Makes the interface an MLD interface (Wi-Fi 7 multi-link), with this name of the multi-link device. " +
				"Other interfaces become its links with `mld_interface`. Such an interface has no `master_interface`. " +
				"RouterOS cannot clear it, and an interface needs it or a `master_interface`: to make it a virtual access point, " +
				"write `master_interface` in place of this line and run `terraform taint` for the resource first. Otherwise " +
				"remove the resource. The provider is tested without a Wi-Fi 7 radio.",
		},
		"mtu": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Layer3 maximum transmission unit",
			ValidateFunc:     validation.IntBetween(32, 2290),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyName: PropName("Name of the interface."),
		"cap": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Identity of the CAP that provides this interface, for interfaces a CAPsMAN manages.",
		},
		"radio_mac": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The MAC address of the associated radio.",
		},
		"running": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "A flag whether the interface has established a link to another device.",
		},
		"security": {
			Type:      schema.TypeMap,
			Optional:  true,
			Sensitive: true,
			Elem:      &schema.Schema{Type: schema.TypeString},
			Description: "Security inline settings. Terraform hides the whole map, as it may hold a passphrase. To see the " +
				"changes of the other settings in a plan, put them into a `routeros_wifi_security` and only its name here " +
				"(`config`).",
			ValidateDiagFunc: ValidationMapKeyNames,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"steering": {
			Type:             schema.TypeMap,
			Optional:         true,
			Elem:             &schema.Schema{Type: schema.TypeString},
			Description:      "Steering inline settings.",
			ValidateDiagFunc: ValidationMapKeyNames,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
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

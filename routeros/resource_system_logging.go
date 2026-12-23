package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
{
    ".id": "*4",
    "action": "echo",
    "default": "true",
    "disabled": "false",
    "invalid": "false",
    "prefix": "",
    "topics": "critical"
}
*/

var validTopics = []string{
	"account", "acme-client", "amt", "async", "backup", "bfd", "bgp", "bridge", "calc", "caps", "certificate",
	"clock", "cmr", "cmrclnt", "container", "critical", "ddns", "debug", "dhcp", "discover", "disk", "dns", "dot1x",
	"dude", "e-mail", "error", "event", "evpn", "fetch", "firewall", "gps", "gsm", "health", "hotspot", "igmp-proxy",
	"info", "interface", "ipsec", "iscsi", "isdn", "isis", "kvm", "l2tp", "ldp", "lora", "lte", "manager", "mme",
	"mpls", "mqtt", "mvrp", "natpmp", "netinstall", "netwatch", "ntp", "ospf", "ovpn", "packet", "pim", "poe-in",
	"poe-out", "pon", "ppp", "pppoe", "pptp", "ptp", "queue", "radius", "radvd", "raw", "read", "rip", "route",
	"rpki", "rproxy", "rsvp", "script", "sertcp", "simulator", "smb", "snmp", "socksify", "ssh", "ssld", "sstp",
	"state", "store", "stp", "synce", "system", "telephony", "tftp", "timer", "tr069", "update", "upnp", "ups", "usb",
	"vpls", "vrrp", "warning", "watchdog", "web-proxy", "wiliot", "wireguard", "wireless", "write", "zerotier",
}

// ResourceSystemLogging defines the resource for configuring logging rules
// https://help.mikrotik.com/docs/display/ROS/Log
func ResourceSystemLogging() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/system/logging"),
		MetaId:           PropId(Id),

		"action": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "specifies one of the system default actions or user specified action listed in actions menu. Left out, RouterOS takes `memory`.",
		},
		KeyComment:  PropCommentRw,
		KeyDefault:  PropDefaultRo,
		KeyDisabled: PropDisabledRw,
		KeyInvalid:  PropInvalidRo,
		"managed": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Read-only `managed` value RouterOS reports.",
		},
		"prefix": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "prefix added at the beginning of log messages",
			Default:     "",
		},
		"regex": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Regex which will be used in order to match or not match message. If the regex is not matched, " +
				"then even if topic is configured to be logged, but log message does not match regex, action will not " +
				"be performed.",
		},
		"topics": {
			Type: schema.TypeSet,
			Elem: &schema.Schema{
				Type:             schema.TypeString,
				ValidateDiagFunc: ValidationValInSlice(validTopics, false, true),
			},
			Optional: true,
			Description: `log all messages that falls into specified topic or list of topics.
						  '!' character can be used before topic to exclude messages falling under this topic. For example, we want to log NTP debug info without too much details:
						  /system logging add topics=ntp,debug,!packet`,
		},
	}

	return &schema.Resource{
		CreateContext: createWithoutEmpty(resSchema, "action"),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}

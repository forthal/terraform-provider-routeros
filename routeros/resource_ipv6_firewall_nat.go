package routeros

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
 {
    ".id": "*2",
    "action": "masquerade",
    "bytes": "0",
    "chain": "srcnat",
    "disabled": "false",
    "dynamic": "false",
    "invalid": "false",
    "log": "false",
    "log-prefix": "",
    "out-interface": "all-wireless",
    "packets": "0",
    "src-address-list": "LAN"
  }
*/

// ResourceIPv6FirewallNat https://help.mikrotik.com/docs/display/ROS/NAT
func ResourceIPv6FirewallNat() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ipv6/firewall/nat"),
		MetaId:           PropId(Id),
		MetaSkipFields:   PropSkipFields("bytes", "packets"),
		"action": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Action to take if a packet is matched by the rule",
			ValidateFunc: validation.StringInSlice([]string{
				"accept", "add-dst-to-address-list", "add-src-to-address-list", "dst-nat", "endpoint-independent-nat",
				"jump", "log", "masquerade", "netmap", "passthrough", "redirect", "return", "same", "src-nat",
			}, false),
		},
		"address_list": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Name of the address list to be used. Applicable if action is add-dst-to-address-list or " +
				"add-src-to-address-list.",
		},
		"address_list_timeout": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Time interval after which the address will be removed from the address list specified by " +
				"address-list parameter. Used in conjunction with add-dst-to-address-list or add-src-to-address-list " +
				"actions.",
			DiffSuppressFunc: NotUserProvidedOr(timeOrWordEqual("none-dynamic")),
		},
		"chain": {
			Type:     schema.TypeString,
			Required: true,
			Description: "Specifies to which chain rule will be added. If the input does not match the name of an " +
				"already defined chain, a new chain will be created.",
		},
		KeyComment: PropCommentRw,
		"connection_bytes": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches packets only if a given amount of bytes has been transfered through the particular " +
				"connection.",
		},
		"connection_limit": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches connections per address or address block after given value is reached. Should be " +
				"used together with connection-state=new and/or with tcp-flags=syn because matcher is very resource " +
				"intensive.",
		},
		"connection_mark": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches packets marked via mangle facility with particular connection mark. If no-mark is " +
				"set, rule will match any unmarked connection.",
		},
		// See comment for the "path_cost" field in resource_interface_bridge_port.go file.
		"connection_rate": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Connection Rate is a firewall matcher that allow to capture traffic based on present speed " +
				"of the connection (0..4294967295).",
		},
		"connection_type": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches packets from related connections based on information from their connection " +
				"tracking helpers.",
			ValidateDiagFunc: ValidationMultiValInSlice([]string{
				"ftp", "h323", "irc", "pptp", "quake3", "sip", "tftp",
			}, false, true),
		},
		"content": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Match packets that contain specified text.",
		},
		KeyDisabled: PropDisabledRw,
		"dscp": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches DSCP IP header field." +
				" A number from 0 to 63; with `!` in front, all others.",
			ValidateFunc:     bridgeFilterNumber(63).Validate,
			DiffSuppressFunc: bridgeFilterNumber(63).Equal,
		},
		"dst_address": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Matches packets which destination is equal to specified IP or falls into specified IP range.",
			DiffSuppressFunc: ImplicitSingleHostCIDR6,
		},
		"dst_address_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches destination address of a packet against user-defined address list.",
		},
		"dst_address_type": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     NegatableListElem("unicast", "local", "multicast", "anycast", "unreachable"),
			Description: "Matches destination address type." +
				negationNote,
		},
		"dst_limit": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches packets until a given rate is exceeded.",
		},
		"dst_port": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     PortListElem(0),
			Description: "List of destination port numbers or port number ranges." +
				negationNote,
		},
		KeyDynamic: PropDynamicRo,
		// fragment, hotspot.
		"icmp_options": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches ICMP type: code fields.",
		},
		"in_bridge_port": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Actual interface the packet has entered the router if the incoming interface is a bridge. " +
				"Works only if use-ip-firewall is enabled in bridge settings.",
		},
		"in_bridge_port_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Set of interfaces defined in interface list. Works the same as in-bridge-port.",
		},
		"in_interface": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Interface the packet has entered the router.",
		},
		"in_interface_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Set of interfaces defined in interface list. Works the same as in-interface.",
		},
		"ingress_priority": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches the priority of an ingress packet. Priority may be derived from VLAN, WMM, DSCP, " +
				"or MPLS EXP bit." +
				" A number from 0 to 63; with `!` in front, all others.",
			ValidateFunc:     bridgeFilterNumber(63).Validate,
			DiffSuppressFunc: bridgeFilterNumber(63).Equal,
		},
		"invalid": {
			Type:     schema.TypeBool,
			Computed: true,
		},
		"ipsec_policy": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches the policy used by IPsec. Value is written in the following format: direction, policy.",
			ValidateFunc: validation.StringMatch(regexp.MustCompile(`^(in|out)\s?,\s?(ipsec|none)$`),
				"Value must be written in the following format: direction, policy."),
		},
		"jump_target": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Name of the target chain to jump to. Applicable only if action=jump.",
		},
		// No layer7 protocol
		"limit": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches packets up to a limited rate (packet rate or bit rate). A rule using this matcher " +
				"will match until this limit is reached. Parameters are written in the following format: " +
				"rate[/time],burst:mode.",
		},
		"log": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Add a message to the system log. `false` keeps it off. Without the attribute, a log that " +
				"somebody turned on by hand on the router stays on.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"log_prefix": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Adds specified text at the beginning of every log message. Applicable if action=log or " +
				"log=yes configured.",
		},
		"nth": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches every nth packet: nth=2,1 rule will match every first packet of 2, hence, 50% of " +
				"all the traffic that is matched by the rule",
		},
		"out_bridge_port": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Actual interface the packet is leaving the router if the outgoing interface is a bridge. " +
				"Works only if use-ip-firewall is enabled in bridge settings.",
		},
		"out_bridge_port_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Set of interfaces defined in interface list. Works the same as out-bridge-port.",
		},
		"out_interface": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Interface the packet is leaving the router.",
		},
		"out_interface_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Set of interfaces defined in interface list. Works the same as out-interface.",
		},
		"packet_mark": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches packets marked via mangle facility with particular packet mark. If no-mark is set, " +
				"the rule will match any unmarked packet.",
		},
		"packet_size": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches packets of specified size or size range in bytes.",
		},
		KeyPlaceBefore: PropPlaceBefore,
		"port": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     PortListElem(0),
			Description: "Matches if any (source or destination) port matches the specified list of ports or port " +
				"ranges. Applicable only if protocol is TCP or UDP." +
				negationNote,
		},
		"priority": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches the packet's priority after a new priority has been set. Priority may be derived from " +
				"VLAN, WMM, DSCP, MPLS EXP bit, or from the priority that has been set using the set-priority action." +
				" A number from 0 to 63; with `!` in front, all others.",
			ValidateFunc:     bridgeFilterNumber(63).Validate,
			DiffSuppressFunc: bridgeFilterNumber(63).Equal,
		},
		"protocol": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches particular IP protocol specified by protocol name or number.",
		},
		// No psd
		"random": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Matches packets randomly with a given probability.",
			ValidateFunc: firewallRuleIntBetween(1, 99),
		},
		"routing_mark": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches packets marked by mangle facility with particular routing mark.",
		},
		"src_address": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Matches packets which source is equal to specified IP or falls into a specified IP range.",
			DiffSuppressFunc: ImplicitSingleHostCIDR6,
		},
		"src_address_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches source address of a packet against user-defined address list.",
		},
		"src_address_type": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     NegatableListElem("unicast", "local", "multicast", "anycast", "unreachable"),
			Description: "Matches source address type." +
				negationNote,
		},
		"src_port": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     PortListElem(0),
			Description: "List of source ports and ranges of source ports. Applicable only if a protocol is TCP or UDP." +
				negationNote,
		},
		"src_mac_address": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Matches source MAC address of the packet.",
			ValidateFunc: ValidationMacAddress,
		},
		"tcp_mss": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches TCP MSS value of an IP packet.",
		},
		"time": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     TimeMatcherElem(),
			Description: "Allows to create a filter based on the packets' arrival time and date or, for locally " +
				"generated packets, departure time and date." +
				" The hours, then the days they apply to: `[\"8h-16h\", \"mon\", \"tue\"]`." +
				negationNote,
			DiffSuppressFunc: TimeMatcherEqual,
		},
		"to_address": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Replace original address with specified one. Applicable if action is dst-nat, netmap, " +
				"same, src-nat.",
		},
		"to_ports": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Replace the original port with the specified one. Applicable if action is dst-nat, " +
				"redirect, masquerade, netmap, same, src-nat.",
		},
		"hop_limit": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Matches the packet's hop limit, e.g. `equal:64`, `less-than:10`, `greater-than:1`.",
		},
	}
	resSchema[MetaSetUnsetFields] = firewallRuleSetUnsetFields(resSchema)

	return firewallRule(&schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdateSkipPlaceBefore(resSchema),
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema:        resSchema,
		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    firewallRuleSchemaV0(resSchema),
				Upgrade: firewallRuleStateUpgradeV0,
				Version: 0,
			},
		},
	})
}

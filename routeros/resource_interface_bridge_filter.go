package routeros

import (
	"context"
	"math"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
{
  ".id": "*3C",
  "action": "drop",
  "arp-dst-mac-address": "00:00:00:00:00:00/FF:FF:FF:FF:FF:FF",
  "arp-gratuitous": "false",
  "arp-hardware-type": "0",
  "arp-opcode": "0",
  "arp-packet-type": "0",
  "arp-src-mac-address": "00:00:00:00:00:00/FF:FF:FF:FF:FF:FF",
  "bytes": "0",
  "chain": "vpn_to_hsia_bridge",
  "comment": "Explicit block",
  "disabled": "false",
  "dst-mac-address": "00:00:00:00:00:00/FF:FF:FF:FF:FF:FF",
  "dynamic": "false",
  "in-bridge": "bridge_cast",
  "in-bridge-list": "dynamic",
  "ingress-priority": "0",
  "invalid": "false",
  "limit": "1,5",
  "log": "true",
  "log-prefix": "HSIA -> VPN Blocked ",
  "mac-protocol": "arp",
  "out-bridge": "bridge_cast",
  "out-bridge-list": "static",
  "packet-mark": "mdns_to_be_dropped",
  "packet-type": "broadcast",
  "packets": "0",
  "src-mac-address": "00:00:00:00:00:00/FF:FF:FF:FF:FF:FF"
}

*/

const macWithMaskNote = " A MAC address with a mask, `02:00:00:00:00:01/FF:FF:FF:FF:FF:FF` for one address, also with " +
	"a `!` in front."

// What RouterOS 7.24.8, 7.25.3 and 7.26rc4 take as an IPv4 address.
const (
	singleIPv4Note = " A single address needs its length, `192.0.2.1/32`. A netmask can stand in the place of the length."
	firstIPv4Note  = singleIPv4Note + " A network starts with its first address: `192.0.2.0/24`, not `192.0.2.77/24`."
)

// ResourceIPFirewallFilter https://help.mikrotik.com/docs/spaces/ROS/pages/328068/Bridging+and+Switching#BridgingandSwitching-BridgeFirewall
func ResourceInterfaceBridgeFilter() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/bridge/filter"),
		MetaId:           PropId(Id),
		MetaSkipFields:   PropSkipFields("bytes", "packets", "invalid"),
		MetaSetUnsetFields: PropSetUnsetFields("arp_dst_mac_address", "arp_gratuitous", "arp_hardware_type",
			"arp_opcode", "arp_packet_type", "arp_src_address", "arp_src_mac_address", "dst_address", "dst_mac_address",
			"dst_port", "in_bridge", "in_bridge_list", "in_interface", "in_interface_list", "ingress_priority",
			"ip_protocol", "limit", "mac_protocol", "new_packet_mark", "new_priority", "out_bridge", "out_bridge_list",
			"out_interface", "out_interface_list", "packet_mark", "packet_type", "src_address", "src_mac_address",
			"src_port", "stp_flags", "stp_forward_delay", "stp_hello_time", "stp_max_age", "stp_root_address",
			"stp_port", "stp_root_cost", "stp_root_priority", "stp_sender_address", "stp_sender_priority", "stp_type",
			"tls_host", "vlan_encap", "vlan_id", "vlan_priority"),

		"action": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Action to take if a packet is matched by the rule",
			ValidateFunc: validation.StringInSlice([]string{
				"accept", "drop", "mark-packet", "jump", "log", "passthrough", "set-priority", "return",
			}, false),
		},
		"arp_dst_mac_address": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "ARP destination MAC address." + macWithMaskNote,
			ValidateFunc: ValidationMacAddressWithMask,
		},
		// A matcher with three states is a string, as fragment of the firewall rules (provider_bool_attributes.go).
		"arp_gratuitous": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches gratuitous ARP packets (`true`) or all other ARP packets (`false`). Without it the rule " +
				"matches both, and removing it from the configuration unsets it. `yes` and `no` also work. Needs " +
				"`mac_protocol = \"arp\"`.",
			ValidateFunc:     firewallRuleBoolValidate,
			DiffSuppressFunc: firewallRuleBoolSuppress,
		},
		"arp_hardware_type": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "ARP hardware type: a number from 0 to 65535, also with a `!` in front. This is normally " +
				"Ethernet (Type 1).",
			ValidateFunc:     bridgeFilterNumber(math.MaxUint16).Validate,
			DiffSuppressFunc: bridgeFilterNumber(math.MaxUint16).Equal,
		},
		"arp_opcode": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Action to take if a packet is matched by the rule",
			ValidateFunc:     arpOpcodes.Validate,
			DiffSuppressFunc: arpOpcodes.Equal,
		},
		"arp_packet_type": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "ARP Packet Type",
			ValidateFunc:     arpPacketTypes.Validate,
			DiffSuppressFunc: arpPacketTypes.Equal,
		},
		"arp_src_address": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "ARP source IP address." + singleIPv4Note,
			ValidateFunc:     ipv4Network{}.Validate,
			DiffSuppressFunc: singleHostEqual,
		},
		"arp_src_mac_address": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "ARP source MAC address." + macWithMaskNote,
			ValidateFunc: ValidationMacAddressWithMask,
		},
		"chain": {
			Type:     schema.TypeString,
			Required: true,
			Description: "Specifies to which chain rule will be added. If the input does not match the name of an " +
				"already defined chain, a new chain will be created.",
		},
		KeyComment: PropCommentRw,
		"dst_address": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Destination IP address (only if MAC protocol is set to IP)." + firstIPv4Note,
			ValidateFunc:     ipv4Network{first: true}.Validate,
			DiffSuppressFunc: singleHostEqual,
		},
		"dst_mac_address": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Destination MAC address." + macWithMaskNote,
			ValidateFunc: ValidationMacAddressWithMask,
		},
		"dst_port": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "List of destination port numbers or port number ranges.",
		},
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"in_bridge": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Bridge interface through which the packet is coming in.",
		},
		"in_bridge_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Set of bridge interfaces defined in interface list. Works the same as in-bridge.",
		},
		"in_interface": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Physical interface (i.e., bridge port) through which the packet is coming in.",
		},
		"in_interface_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Set of interfaces defined in interface list. Works the same as in-interface.",
		},
		"ingress_priority": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches the priority of an ingress packet: a number from 0 to 63, also with a `!` in front. " +
				"Priority may be derived from VLAN, WMM, DSCP or MPLS EXP bit.",
			ValidateFunc:     bridgeFilterNumber(63).Validate,
			DiffSuppressFunc: bridgeFilterNumber(63).Equal,
		},
		"ip_protocol": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "IP protocol (only if MAC protocol is set to IPv4)",
			ValidateFunc:     ipProtocols.Validate,
			DiffSuppressFunc: ipProtocols.Equal,
		},
		"jump_target": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Name of the target chain to jump to. Applicable only if action=jump.",
		},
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
		"mac_protocol": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Ethernet payload type (MAC-level protocol). To match protocol type for VLAN encapsulated " +
				"frames (0x8100 or 0x88a8), a vlan-encap property should be used.",
			ValidateFunc:     macProtocols.Validate,
			DiffSuppressFunc: macProtocols.Equal,
		},
		"new_packet_mark": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Sets a new packet-mark value.",
		},
		"new_priority": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Sets a new priority for a packet. This can be the VLAN, WMM or MPLS EXP priority. A " +
				"number from 0 to 7 or `from-ingress`.",
			ValidateFunc:     newPriorities.Validate,
			DiffSuppressFunc: NotUserProvidedOr(newPriorities.Equal),
		},
		"out_bridge": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Bridge interface through which the packet going out.",
		},
		"out_bridge_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Set of bridge interfaces defined in interface list. Works the same as out-bridge.",
		},
		"out_interface": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Interface the packet has entered the router.",
		},
		"out_interface_list": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Set of interfaces defined in interface list. Works the same as out-interface.",
		},
		"packet_mark": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Match packets with a certain packet mark.",
		},
		"packet_type": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Match packets with a certain packet mark.",
			ValidateFunc: validation.StringInSlice([]string{"broadcast", "host", "multicast", "other-host"}, true),
		},
		"passthrough": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Whether to let the packet to pass further (like action passthrough) into the " +
				"filter or not (property only valid some actions). Its removal from the configuration sets it to `true`. " +
				"RouterOS ignores `false` for `mark-packet` (seen on 7.24 to 7.26): the packet goes on to the next rule. It does " +
				"not show the value there, but keeps it for a later action. An import of such a rule does not have the value " +
				"either: write `passthrough = true` before you change the action, or a `no` that was set by hand takes effect. " +
				"To end the chain for the packet, add a rule with the action `accept` after this one that matches the same " +
				"packets, for example by the new `packet_mark`.",
		},
		KeyPlaceBefore: PropPlaceBefore,
		"src_address": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Source IP address (only if MAC protocol is set to IP)." + firstIPv4Note,
			ValidateFunc:     ipv4Network{first: true}.Validate,
			DiffSuppressFunc: singleHostEqual,
		},
		"src_mac_address": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Source MAC address." + macWithMaskNote,
			ValidateFunc: ValidationMacAddressWithMask,
		},
		"src_port": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "List of source port numbers or port number ranges.",
		},
		"stp_flags": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Match packets with a certain packet mark.",
			ValidateFunc:     stpFlags.Validate,
			DiffSuppressFunc: stpFlags.Equal,
		},
		"stp_forward_delay": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Forward delay timer. A number, a range (`5-9`) or either with a `!` in front.",
			ValidateFunc:     numberRange{negated: true}.Validate,
			DiffSuppressFunc: numberRange{negated: true}.Equal,
		},
		"stp_hello_time": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "STP hello packets time. A number, a range (`5-9`) or either with a `!` in front.",
			ValidateFunc:     numberRange{negated: true}.Validate,
			DiffSuppressFunc: numberRange{negated: true}.Equal,
		},
		"stp_max_age": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Maximal STP message age. A number, a range (`5-9`) or either with a `!` in front.",
			ValidateFunc:     numberRange{negated: true}.Validate,
			DiffSuppressFunc: numberRange{negated: true}.Equal,
		},
		"stp_root_address": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Root bridge MAC address." + macWithMaskNote,
			ValidateFunc: ValidationMacAddressWithMask,
		},
		"stp_port": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "STP port identifier. A number, a range (`5-9`) or either with a `!` in front.",
			ValidateFunc:     numberRange{negated: true}.Validate,
			DiffSuppressFunc: numberRange{negated: true}.Equal,
		},
		"stp_root_cost": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Root bridge cost. A number, a range (`5-9`) or either with a `!` in front.",
			ValidateFunc:     numberRange{negated: true}.Validate,
			DiffSuppressFunc: numberRange{negated: true}.Equal,
		},

		"stp_root_priority": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Root bridge priority. A number, a range (`5-9`) or either with a `!` in front.",
			ValidateFunc:     numberRange{negated: true}.Validate,
			DiffSuppressFunc: numberRange{negated: true}.Equal,
		},
		"stp_sender_address": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "STP message sender MAC address." + macWithMaskNote,
			ValidateFunc: ValidationMacAddressWithMask,
		},
		"stp_sender_priority": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "STP sender priority. A number, a range (`5-9`) or either with a `!` in front.",
			ValidateFunc:     numberRange{negated: true}.Validate,
			DiffSuppressFunc: numberRange{negated: true}.Equal,
		},
		"stp_type": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "The BPDU type: config - configuration BPDU OR tcn - topology change notification",
			ValidateFunc:     stpTypes.Validate,
			DiffSuppressFunc: stpTypes.Equal,
		},
		"tls_host": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Allows matching https traffic based on TLS SNI hostname. Accepts GLOB syntax for wildcard matching",
		},
		"vlan_encap": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Matches the MAC protocol type encapsulated in the VLAN frame.",
			ValidateFunc:     macProtocols.Validate,
			DiffSuppressFunc: macProtocols.Equal,
		},
		// Not PropVlanIdRw: it hides the removal, and the rule would keep matching the VLAN.
		KeyVlanId: {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches the VLAN identifier field: a number from 0 to 4095, also with a `!` in front. Needs " +
				"`mac_protocol` `vlan` or `service-vlan`.",
			ValidateFunc:     bridgeFilterNumber(4095).Validate,
			DiffSuppressFunc: bridgeFilterNumber(4095).Equal,
		},
		"vlan_priority": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Matches the VLAN priority: a number from 0 to 7, also with a `!` in front. Needs " +
				"`mac_protocol` `vlan` or `service-vlan`.",
			ValidateFunc:     bridgeFilterNumber(7).Validate,
			DiffSuppressFunc: bridgeFilterNumber(7).Equal,
		},
	}
	r := upgradeToStrings(upgradeNumbersToStrings(upgradeNumbersToStrings(&schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdateSkipPlaceBefore(resSchema),
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}, "arp_packet_type", "vlan_encap"), "new_priority", "stp_forward_delay", "stp_hello_time", "stp_max_age",
		"stp_port", "stp_root_cost", "stp_root_priority", "stp_sender_priority"), schema.TypeBool, "arp_gratuitous")
	last := &r.StateUpgraders[len(r.StateUpgraders)-1]
	last.Upgrade = arpGratuitousStateUpgrade(last.Upgrade)
	r.ValidateRawResourceConfigFuncs = append(r.ValidateRawResourceConfigFuncs, warnIgnoredPassthrough)
	return upgradeNumbersToStrings(r, "arp_hardware_type", "ingress_priority", KeyVlanId, "vlan_priority")
}

// warnIgnoredPassthrough warns about a false that RouterOS takes and does not
// follow: TestAccBridgeFilterMarkPacket, on 7.24.8, 7.25.3 and 7.26rc4. It is no
// error, as configurations have it.
func warnIgnoredPassthrough(_ context.Context, req schema.ValidateResourceConfigFuncRequest, resp *schema.ValidateResourceConfigFuncResponse) {
	if req.RawConfig.IsNull() || !req.RawConfig.IsKnown() {
		return
	}
	action, passthrough := req.RawConfig.GetAttr("action"), req.RawConfig.GetAttr("passthrough")
	if action.IsNull() || !action.IsKnown() || action.AsString() != "mark-packet" ||
		passthrough.IsNull() || !passthrough.IsKnown() || passthrough.True() {
		return
	}
	resp.Diagnostics = append(resp.Diagnostics, diag.Diagnostic{
		Severity: diag.Warning,
		Summary:  "RouterOS ignores passthrough = false with action = \"mark-packet\"",
		Detail: "It takes the value, but the packet still goes on to the next rule. Remove passthrough. To end the chain for the " +
			"packet, add a rule with action = \"accept\" after this one that matches the same packets, for example by the new packet_mark.",
		AttributePath: cty.GetAttrPath("passthrough"),
	})
}

// bridgeFilterNumber is a number to match. The attribute is a string, as a
// number cannot tell 0 from not set: 0 alone would show no change, and 0 on the
// router would stay when the attribute is removed.
func bridgeFilterNumber(maximum uint64) numberNames {
	return numberNames{max: maximum, notEmpty: true}
}

// arpGratuitousStateUpgrade turns false into no value before next, as
// firewallRuleStateUpgradeV0 does: up to 2.12.0 false never reached the router,
// and a rule that has it there reads it back on the next refresh.
func arpGratuitousStateUpgrade(next schema.StateUpgradeFunc) schema.StateUpgradeFunc {
	return func(ctx context.Context, rawState map[string]interface{}, meta interface{}) (map[string]interface{}, error) {
		if rawState["arp_gratuitous"] == false {
			rawState["arp_gratuitous"] = ""
		}
		return next(ctx, rawState, meta)
	}
}

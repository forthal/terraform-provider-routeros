package routeros

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
{
  "file-limit": "1000",
  "file-name": "",
  "filter-cpu": "",
  "filter-direction": "any",
  "filter-dst-ip-address": "",
  "filter-dst-ipv6-address": "",
  "filter-dst-mac-address": "",
  "filter-dst-port": "",
  "filter-interface": "",
  "filter-ip-address": "",
  "filter-ip-protocol": "",
  "filter-ipv6-address": "",
  "filter-mac-address": "",
  "filter-mac-protocol": "",
  "filter-operator-between-entries": "or",
  "filter-port": "",
  "filter-size": "",
  "filter-src-ip-address": "",
  "filter-src-ipv6-address": "",
  "filter-src-mac-address": "",
  "filter-src-port": "",
  "filter-stream": "false",
  "filter-vlan": "",
  "memory-limit": "100",
  "memory-scroll": "true",
  "only-headers": "false",
  "quick-rows": "20",
  "quick-show-frame": "false",
  "running": "false",
  "streaming-enabled": "false",
  "streaming-server": "0.0.0.0:37008"
}
*/

// https://help.mikrotik.com/docs/display/ROS/Packet+Sniffer
func ResourceToolSniffer() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath(snifferPath),
		MetaId:           PropId(Id),
		MetaSkipFields:   PropSkipFields("quick_rows", "quick_show_frame", "show_frame", "enabled"),

		"enabled": {
			Type:     schema.TypeBool,
			Optional: true,
			Default:  true,
			Description: "Start packet capture. A capture that runs is stopped before a change of the settings. To start or stop " +
				"it, the login needs the policies `sniff` and `test`; without them the apply fails, and so does " +
				"a destroy while the sniffer runs.",
		},
		"file_limit": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "File size limit. Sniffer will stop when a limit is reached.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"file_name": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Name of the file where sniffed packets will be saved.",
		},
		"filter_cpu": {
			Type:        schema.TypeSet,
			Optional:    true,
			Elem:        ListElem(),
			Description: "CPU cores used as a filter; `!0` leaves out core 0.",
		},
		"filter_direction": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Specifies which direction filtering will be applied.",
			ValidateFunc:     validation.StringInSlice([]string{"any", "rx", "tx"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"filter_dst_mac_address": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 MAC destination addresses and MAC address masks used as a filter. " +
				"Without a mask it is the full one (`/FF:FF:FF:FF:FF:FF`). `!` in front of an address negates it.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validateMacFilter,
			},
			MaxItems:         16,
			DiffSuppressFunc: macMaskEqual,
		},
		"filter_dst_ip_address": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 IP destination addresses used as a filter. " +
				"Without a prefix length it is a `/32`.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.Any(validation.IsCIDR, validation.IsIPv4Address),
			},
			MaxItems:         16,
			DiffSuppressFunc: PrefixListEqual,
		},
		"filter_dst_ipv6_address": {
			Type:        schema.TypeSet,
			Optional:    true,
			Description: "Up to 16 IPv6 destination addresses used as a filter.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.IsCIDR,
			},
			MaxItems: 16,
		},
		"filter_dst_port": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 destination ports used as a filter. A list of predefined port names " +
				"is also available, like ssh and telnet.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			MaxItems: 16,
		},
		"filter_interface": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Interface name on which sniffer will be running. all indicates that the sniffer will sniff " +
				"packets on all interfaces.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			MaxItems: 16,
		},
		"filter_ip_address": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 IP addresses used as a filter. " +
				"Without a prefix length it is a `/32`.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.Any(validation.IsCIDR, validation.IsIPv4Address),
			},
			MaxItems:         16,
			DiffSuppressFunc: PrefixListEqual,
		},
		"filter_ipv6_address": {
			Type:        schema.TypeSet,
			Optional:    true,
			Description: "Up to 16 IPv6 addresses used as a filter.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.IsCIDR,
			},
			MaxItems: 16,
		},
		"filter_ip_protocol": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 IP/IPv6 protocols used as a filter. IP protocols (instead of protocol " +
				"names, protocol numbers can be used):" +
				"\n  * ipsec-ah - IPsec AH protocol" +
				"\n  * ipsec-esp - IPsec ESP protocol" +
				"\n  * ddp - datagram delivery protocol" +
				"\n  * egp - exterior gateway protocol" +
				"\n  * ggp - gateway-gateway protocol" +
				"\n  * gre - general routing encapsulation" +
				"\n  * hmp - host monitoring protocol" +
				"\n  * idpr-cmtp - idpr control message transport" +
				"\n  * icmp - internet control message protocol" +
				"\n  * icmpv6 - internet control message protocol v6" +
				"\n  * igmp - internet group management protocol" +
				"\n  * ipencap - ip encapsulated in ip" +
				"\n  * ipip - ip encapsulation" +
				"\n  * encap - ip encapsulation" +
				"\n  * iso-tp4 - iso transport protocol class 4" +
				"\n  * ospf - open shortest path first" +
				"\n  * pup - parc universal packet protocol" +
				"\n  * pim - protocol independent multicast" +
				"\n  * rspf - radio shortest path first" +
				"\n  * rdp - reliable datagram protocol" +
				"\n  * st - st datagram mode" +
				"\n  * tcp - transmission control protocol" +
				"\n  * udp - user datagram protocol" +
				"\n  * vmtp versatile message transport" +
				"\n  * vrrp - virtual router redundancy protocol" +
				"\n  * xns-idp - xerox xns idp" +
				"\n  * xtp - xpress transfer protocol",
			Elem:             ListElemFunc(ipProtocols.Validate),
			DiffSuppressFunc: ListEqual(ipProtocols.normalize),
			MaxItems:         16,
		},
		"filter_mac_address": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 MAC addresses and MAC address masks used as a filter. " +
				"Without a mask it is the full one (`/FF:FF:FF:FF:FF:FF`). `!` in front of an address negates it.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validateMacFilter,
			},
			MaxItems:         16,
			DiffSuppressFunc: macMaskEqual,
		},
		"filter_mac_protocol": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 entries used as a filter. Mac protocols (instead of protocol names, " +
				"protocol number can be used):" +
				"\n  * 802.2 - 802.2 Frames (0x0004)" +
				"\n  * arp - Address Resolution Protocol (0x0806)" +
				"\n  * homeplug-av - HomePlug AV MME (0x88E1)" +
				"\n  * ip - Internet Protocol version 4 (0x0800)" +
				"\n  * ipv6 - Internet Protocol Version 6 (0x86DD)" +
				"\n  * ipx - Internetwork Packet Exchange (0x8137)" +
				"\n  * lldp - Link Layer Discovery Protocol (0x88CC)" +
				"\n  * loop-protect - Loop Protect Protocol (0x9003)" +
				"\n  * mpls-multicast - MPLS multicast (0x8848)" +
				"\n  * mpls-unicast - MPLS unicast (0x8847)" +
				"\n  * packing-compr - Encapsulated packets with compressed IP packing (0x9001)" +
				"\n  * packing-simple - Encapsulated packets with simple IP packing (0x9000)" +
				"\n  * pppoe - PPPoE Session Stage (0x8864)" +
				"\n  * pppoe-discovery - PPPoE Discovery Stage (0x8863)" +
				"\n  * rarp - Reverse Address Resolution Protocol (0x8035)" +
				"\n  * service-vlan - Provider Bridging (IEEE 802.1ad) & Shortest Path Bridging IEEE 802.1aq (0x88A8)" +
				"\n  * vlan - VLAN-tagged frame (IEEE 802.1Q) and Shortest Path Bridging IEEE 802.1aq with NNI compatibility (0x8100)",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			MaxItems: 16,
		},
		"filter_operator_between_entries": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Changes the logic for filters with multiple entries.",
			ValidateFunc:     validation.StringInSlice([]string{"and", "or"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"filter_port": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 ports used as a filter. A list of predefined port names is also available, " +
				"like ssh and telnet.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			MaxItems: 16,
		},
		// Type attribute string instead of number because MT returns an empty string value.
		"filter_size": {
			Type:        schema.TypeSet,
			Optional:    true,
			Elem:        ListElem(),
			Description: "Filters packets of the specified sizes or size ranges in bytes.",
		},
		"filter_src_mac_address": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 MAC source addresses and MAC address masks used as a filter. " +
				"Without a mask it is the full one (`/FF:FF:FF:FF:FF:FF`). `!` in front of an address negates it.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validateMacFilter,
			},
			MaxItems:         16,
			DiffSuppressFunc: macMaskEqual,
		},
		"filter_src_ip_address": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 IP source addresses used as a filter. " +
				"Without a prefix length it is a `/32`.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.Any(validation.IsCIDR, validation.IsIPv4Address),
			},
			MaxItems:         16,
			DiffSuppressFunc: PrefixListEqual,
		},
		"filter_src_ipv6_address": {
			Type:        schema.TypeSet,
			Optional:    true,
			Description: "Up to 16 IPv6 source addresses used as a filter.",
			Elem: &schema.Schema{
				Type:         schema.TypeString,
				ValidateFunc: validation.IsCIDR,
			},
			MaxItems: 16,
		},
		"filter_src_port": {
			Type:     schema.TypeSet,
			Optional: true,
			Description: "Up to 16 source ports used as a filter. A list of predefined port names is " +
				"also available, like ssh and telnet.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			MaxItems: 16,
		},
		"filter_stream": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Sniffed packets that are devised for the sniffer server are ignored.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"filter_vlan": {
			Type:        schema.TypeSet,
			Optional:    true,
			Description: "Up to 16 VLAN IDs used as a filter.",
			Elem: &schema.Schema{
				Type:         schema.TypeInt,
				ValidateFunc: validation.IntBetween(0, 4095),
			},
		},
		"max_packet_size": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"memory_limit": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Memory amount used to store sniffed data.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"memory_scroll": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Whether to rewrite older sniffed data when the memory limit is reached.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"only_headers": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Save in the memory only the packet's headers, not the whole packet.",
		},
		KeyRunning: PropRunningRo,
		"streaming_enabled": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Defines whether to send sniffed packets to the streaming server.",
		},
		"streaming_server": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Tazmen Sniffer Protocol (TZSP) stream receiver. Without a port, it is port 37008.",
			DiffSuppressFunc: NotUserProvidedOr(snifferServer.suppress),
		},
	}

	forms := map[string]shortForm{
		"filter_dst_ip_address":  addressForm,
		"filter_dst_mac_address": macForm,
		"filter_ip_address":      addressForm,
		"filter_mac_address":     macForm,
		"filter_src_ip_address":  addressForm,
		"filter_src_mac_address": macForm,
		"streaming_server":       snifferServer,
	}

	return upgradeStringsToLists(&schema.Resource{
		CreateContext: sendFull(forms, writeSniffer(resSchema)),

		ReadContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			if d := SystemResourceRead(ctx, resSchema, d, m); d.HasError() {
				return d
			}
			d.Set("enabled", d.Get(KeyRunning).(bool))

			return nil
		},

		UpdateContext: undoFailed(sendFull(forms, writeSniffer(resSchema))),

		DeleteContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			if err := stopSniffer(m.(Client)); err != nil {
				return diag.FromErr(err)
			}

			return SystemResourceDelete(ctx, resSchema, d, m)
		},

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: resSchema,
	}, "filter_cpu", "filter_size")
}

const snifferPath = "/tool/sniffer"

// writeSniffer stops the sniffer, writes the settings, and starts it if it is
// enabled.
func writeSniffer(s map[string]*schema.Schema) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		create := d.Id() == ""
		if err := stopSniffer(m.(Client)); err != nil {
			return diag.FromErr(err)
		}
		if diags := SystemResourceCreateUpdate(ctx, s, d, m); diags.HasError() {
			return diags
		}
		if d.Get("enabled").(bool) {
			if err := snifferCommand(m.(Client), crudStart, "start"); err != nil {
				if create {
					// Not a tainted resource, which prevent_destroy would block: the menu is always there,
					// and the next apply writes it again.
					d.SetId("")
				}
				return diag.Errorf("RouterOS has the settings of the sniffer, but did not start it: %v", err)
			}
		}
		return SystemResourceRead(ctx, s, d, m)
	}
}

// stopSniffer stops the sniffer if it runs. RouterOS refuses the command to a
// login without the policies sniff and test also when there is nothing to stop.
func stopSniffer(c Client) error {
	res := MikrotikItem{}
	if err := c.SendRequest(crudRead, &URL{Path: snifferPath}, nil, &res); err != nil {
		return err
	}
	if !BoolFromMikrotikJSON(res[KeyRunning]) {
		return nil
	}
	if err := snifferCommand(c, crudStop, "stop"); err != nil {
		return fmt.Errorf("the sniffer runs, and RouterOS did not stop it: %w", err)
	}
	return nil
}

// snifferCommand sends start or stop.
func snifferCommand(c Client, method crudMethod, command string) error {
	url := &URL{Path: snifferPath}
	if c.GetTransport() == TransportREST {
		url.Path += "/" + command
	}
	err := c.SendRequest(method, url, MikrotikItem{}, nil)
	if err != nil && strings.Contains(err.Error(), "not enough permissions") {
		return fmt.Errorf("the login needs the policies sniff and test: %w", err)
	}
	return err
}

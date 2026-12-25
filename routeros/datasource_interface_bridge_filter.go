package routeros

// Script generated from sampled device MikroTik 7.11.2 (stable) on CHR AMD-x86_64

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func DatasourceInterfaceBridgeFilter() *schema.Resource {
	return &schema.Resource{
		ReadContext: datasourceInterfaceBridgeFiltersRead,
		Schema: map[string]*schema.Schema{
			MetaResourcePath: PropResourcePath("/interface/bridge/filter"),
			MetaId:           PropId(Id),

			KeyFilter: PropFilterRw,
			"filters": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"id": { // Sample = .id: "*1"
							Type:     schema.TypeString,
							Computed: true,
						},
						"action": { // Sample = action: "drop"
							Type:     schema.TypeString,
							Computed: true,
						},
						"arp_dst_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"arp_dst_mac_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"arp_gratuitous": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"arp_hardware_type": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"arp_opcode": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"arp_packet_type": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"arp_src_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"arp_src_mac_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"bytes": { // Sample = bytes: "0"
							Type:     schema.TypeInt,
							Computed: true,
						},
						"disabled": {
							Type:     schema.TypeBool,
							Computed: true,
						},
						"dst_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"dst_address6": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"dst_mac_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"dst_port": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"in_bridge": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"in_bridge_list": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"in_interface": { // Sample = chain: "ether1"
							Type:     schema.TypeString,
							Computed: true,
						},
						"chain": { // Sample = chain: "forward"
							Type:     schema.TypeString,
							Computed: true,
						},
						"comment": { // Sample = comment: "Drop data between cast ports"
							Type:     schema.TypeString,
							Computed: true,
						},
						"dynamic": { // Sample = dynamic: "false"
							Type:     schema.TypeBool,
							Computed: true,
						},
						"in_interface_list": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"ingress_priority": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"invalid": { // Sample = invalid: "false"
							Type:     schema.TypeBool,
							Computed: true,
						},
						"ip_protocol": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"jump_target": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"limit": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"log": {
							Type:     schema.TypeBool,
							Computed: true,
						},
						"log_prefix": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"new_packet_mark": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"new_priority": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"out_bridge": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"out_bridge_list": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"out_interface": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"out_interface_list": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"packet_mark": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"packet_type": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"packets": { // Sample = packets: "0"
							Type:     schema.TypeInt,
							Computed: true,
						},
						"mac_protocol": { // Sample = mac_protocol: "0x890D"
							Type:     schema.TypeString,
							Computed: true,
						},
						"passthrough": {
							Type:     schema.TypeBool,
							Computed: true,
							Description: "Whether a packet goes on to the next rule after `mark-packet` or `set-priority`. " +
								"It is `false` for the other actions, which do not have it.",
						},
						"src_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"src_address6": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"src_mac_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"src_port": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_flags": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_forward_delay": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_hello_time": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_max_age": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_msg_age": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_port": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_root_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_root_cost": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_root_priority": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_sender_address": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_sender_priority": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"stp_type": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"tls_host": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"vlan_encap": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"vlan_id": {
							Type:     schema.TypeString,
							Computed: true,
						},
						"vlan_priority": {
							Type:     schema.TypeString,
							Computed: true,
						},
					},
				},
			},
		},
	}
}

func datasourceInterfaceBridgeFiltersRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	s := DatasourceInterfaceBridgeFilter().Schema
	path := s[MetaResourcePath].Default.(string)

	res, err := readDatasourceItems(d.Get(KeyFilter), d.Get(KeyMatch), s["filters"], path, m.(Client))
	if err != nil {
		return diag.FromErr(err)
	}
	showBridgeFilterPassthrough(*res)

	return MikrotikResourceDataToTerraformDatasource(res, "filters", s, d)
}

// showBridgeFilterPassthrough adds the default of passthrough, which RouterOS
// leaves out, to the rules with an action that has it.
func showBridgeFilterPassthrough(rules []MikrotikItem) {
	for _, rule := range rules {
		if _, ok := rule["passthrough"]; !ok && (rule["action"] == "mark-packet" || rule["action"] == "set-priority") {
			rule["passthrough"] = "true"
		}
	}
}

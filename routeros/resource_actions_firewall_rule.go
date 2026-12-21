package routeros

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// firewallRuleMatchers are the string matchers (and NAT targets) of the
// firewall rules. A matcher removed from the configuration has to be unset:
// RouterOS rejects most of them empty ("invalid value", "ambiguous value") and
// keeps others as an empty matcher or even with their value (routing-mark,
// tcp-flags).
var firewallRuleMatchers = []string{
	"connection_bytes", "connection_limit", "connection_mark", "connection_nat_state", "connection_rate",
	"connection_state", "connection_type", "content", "dst_address", "dst_address_list", "dst_address_type",
	"dst_limit", "dst_port", "headers", "hop_limit", "hotspot", "icmp_options", "in_bridge_port",
	"in_bridge_port_list", "in_interface", "in_interface_list", "ipsec_policy", "ipv4_options",
	"layer7_protocol", "limit", "nth", "out_bridge_port", "out_bridge_port_list", "out_interface",
	"out_interface_list", "packet_mark", "packet_size", "per_connection_classifier", "port", "protocol", "psd",
	"routing_mark", "src_address", "src_address_list", "src_address_type", "src_mac_address", "src_port",
	"tcp_flags", "tcp_mss", "time", "tls_host", "to_address", "to_addresses", "to_ports", "ttl",
}

// firewallRuleNumberMatchers are the bool and number matchers of the firewall
// rules. The serializer sends a removed one as its zero value (fragment=no,
// dscp=0), which is a different matcher; firewallRuleUpdate unsets them.
var firewallRuleNumberMatchers = []string{"dscp", "fragment", "ingress_priority", "priority", "random"}

// firewallRuleSetUnsetFields lists the string matchers of the schema in
// MetaSetUnsetFields.
func firewallRuleSetUnsetFields(s map[string]*schema.Schema) *schema.Schema {
	var fields []string
	for _, f := range firewallRuleMatchers {
		if p, ok := s[f]; ok && p.Type == schema.TypeString && p.Optional && !p.Computed {
			fields = append(fields, f)
		}
	}
	return PropSetUnsetFields(fields...)
}

// firewallRuleUpdate updates a firewall rule without place_before (see
// DefaultUpdateSkipPlaceBefore). A bool or number matcher removed from the
// configuration is left out of the update and unset after it.
func firewallRuleUpdate(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		removed := removedFirewallRuleNumberMatchers(s, d)

		diags := ResourceUpdate(ctx, schemaWithSkipFields(s, append([]string{KeyPlaceBefore}, removed...)...), d, m)
		if diags.HasError() || len(removed) == 0 {
			return diags
		}

		item := MikrotikItem{}
		for _, f := range removed {
			item["!"+SnakeToKebab(f)] = ""
		}
		if _, err := UpdateItem(&ItemId{Id, d.Id()}, GetMetadata(s).Path, item, m.(Client)); err != nil {
			return append(diags, diag.FromErr(err)...)
		}
		return diags
	}
}

// removedFirewallRuleNumberMatchers returns the bool and number matchers of
// the schema that the configuration no longer sets and the state had.
func removedFirewallRuleNumberMatchers(s map[string]*schema.Schema, d *schema.ResourceData) []string {
	var removed []string
	raw := d.GetRawConfig()
	for _, f := range firewallRuleNumberMatchers {
		if _, ok := s[f]; !ok {
			continue
		}
		if raw.IsNull() || !raw.Type().HasAttribute(f) || !raw.GetAttr(f).IsNull() {
			continue
		}
		if d.HasChange(f) {
			removed = append(removed, f)
		}
	}
	return removed
}

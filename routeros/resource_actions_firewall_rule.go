package routeros

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// firewallRuleMatchers are the matchers (and NAT targets) of the firewall
// rules. A matcher removed from the configuration has to be unset: RouterOS
// rejects most of them empty ("invalid value", "ambiguous value") and keeps
// others as an empty matcher or even with their value (routing-mark,
// tcp-flags).
var firewallRuleMatchers = append([]string{
	"connection_bytes", "connection_limit", "connection_mark", "connection_nat_state", "connection_rate",
	"connection_state", "connection_type", "content", "dst_address", "dst_address_list", "dst_address_type",
	"dst_limit", "dst_port", "headers", "hop_limit", "hotspot", "icmp_options", "in_bridge_port",
	"in_bridge_port_list", "in_interface", "in_interface_list", "ipsec_policy", "ipv4_options",
	"layer7_protocol", "limit", "nth", "out_bridge_port", "out_bridge_port_list", "out_interface",
	"out_interface_list", "packet_mark", "packet_size", "per_connection_classifier", "port", "protocol", "psd",
	"routing_mark", "src_address", "src_address_list", "src_address_type", "src_mac_address", "src_port",
	"tcp_flags", "tcp_mss", "time", "tls_host", "to_address", "to_addresses", "to_ports", "ttl",
}, firewallRuleNumberMatchers...)

// firewallRuleNumberMatchers were a number (dscp, ingress_priority, priority,
// random) and a bool (fragment) before schema version 1. Terraform shows no
// change when a number or bool set to its zero value is removed from the
// configuration, so a rule kept matching dscp=0 or fragment=no. As strings,
// a removed one shows a change and is unset.
var firewallRuleNumberMatchers = []string{"dscp", "fragment", "ingress_priority", "priority", "random"}

// firewallRuleSetUnsetFields lists the matchers of the schema in
// MetaSetUnsetFields.
func firewallRuleSetUnsetFields(s map[string]*schema.Schema) *schema.Schema {
	types := []schema.ValueType{schema.TypeString, schema.TypeList, schema.TypeSet}
	var fields []string
	for _, f := range firewallRuleMatchers {
		if p, ok := s[f]; ok && slices.Contains(types, p.Type) && p.Optional && !p.Computed {
			fields = append(fields, f)
		}
	}
	return PropSetUnsetFields(fields...)
}

// firewallRuleLists are the matchers that take several values and one "!" for
// all of them. They were strings before schema version 2, as was hotspot,
// where each value has its own "!".
var firewallRuleLists = []string{"connection_nat_state", "connection_state", "dst_address_type", "dst_port", "headers",
	"port", "src_address_type", "src_port", "time"}

// firewallRule adds the list matchers of the schema to the resource r of a
// firewall rule: their checks and the state upgrader.
func firewallRule(r *schema.Resource) *schema.Resource {
	r = newFirewallRule(r)
	lists := sortedFields(r.Schema[MetaNegatedFields])
	if _, ok := r.Schema["hotspot"]; ok {
		lists = append(slices.Clone(lists), "hotspot")
	}
	return upgradeStringsToLists(r, lists...)
}

// newFirewallRule is firewallRule for a resource that never had a list as a string.
func newFirewallRule(r *schema.Resource) *schema.Resource {
	var negated []string
	for _, f := range firewallRuleLists {
		if _, ok := r.Schema[f]; ok {
			negated = append(negated, f)
		}
	}
	r.Schema[MetaNegatedFields] = PropNegatedFields(negated...)
	// An empty list in a new rule sends no matcher: RouterOS keeps an empty one that it is sent.
	if _, ok := r.Schema[MetaSetUnsetFields]; !ok {
		r.Schema[MetaSetUnsetFields] = firewallRuleSetUnsetFields(r.Schema)
	}
	if _, ok := r.Schema["headers"]; ok {
		validateHeaders(r)
	}
	if p, ok := r.Schema["icmp_options"]; ok {
		p.DiffSuppressFunc = icmpType.suppress
		p.Description = strings.TrimSuffix(p.Description, ".") + ". A type without a code, such as `3`, matches every code. " +
			"On a rule that is there already the provider writes it as `3:0-255`, which means the same: RouterOS would " +
			"keep the code that the rule has had."
		r.UpdateContext = sendFull(map[string]shortForm{"icmp_options": icmpType}, r.UpdateContext)
	}
	describeKeptArguments(r.Schema)
	return validateTimeMatcher(NegatableLists(r))
}

// withKeptArguments is describeKeptArguments for a rule that is no newFirewallRule.
func withKeptArguments(r *schema.Resource) *schema.Resource {
	describeKeptArguments(r.Schema)
	return r
}

// describeKeptArguments says in the description of action which arguments come
// back with it: RouterOS hides them after a change of the action, but keeps them.
func describeKeptArguments(s map[string]*schema.Schema) {
	var kept []string
	fields := attributeFields(s)
	for f, n := range neededWith[s[MetaResourcePath].Default.(string)] {
		for name, field := range fields {
			if field == f && n.field == "action" {
				kept = append(kept, "`"+name+"` (`"+n.values[0]+"`)")
			}
		}
	}
	if len(kept) == 0 {
		return
	}
	slices.Sort(kept)
	s["action"].Description = strings.TrimSuffix(s["action"].Description, ".") + ". RouterOS keeps the argument of an action when " +
		"the action changes, and uses it again when the action comes back, without a change in the plan. So write it then, or " +
		"create the rule again with `terraform apply -replace`. This is so for " + strings.Join(kept, ", ") + "."
}

// firewallRuleIntBetween validates a number matcher kept as a string.
func firewallRuleIntBetween(min, max int) schema.SchemaValidateFunc {
	return func(i interface{}, k string) ([]string, []error) {
		v, ok := i.(string)
		if !ok {
			return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, []error{fmt.Errorf("expected %s to be a number, got %q", k, v)}
		}
		return validation.IntBetween(min, max)(n, k)
	}
}

// fragment takes true or false, as before, and yes or no as RouterOS writes
// it.
var firewallRuleBoolValidate = validation.StringInSlice([]string{"true", "false", "yes", "no"}, false)

// propFirewallFragmentRw is a yes/no matcher with a third state: a rule without
// it matches both. So it is a string and not a TypeBool, see
// provider_bool_attributes.go.
var propFirewallFragmentRw = &schema.Schema{
	Type:     schema.TypeString,
	Optional: true,
	Description: "Matches fragmented packets: `true` the second and later fragments of a packet, `false` " +
		"everything else, as the first fragment does not count. Without it the rule matches both, and removing it " +
		"from the configuration unsets it. If connection tracking is enabled there will be no fragments as system " +
		"automatically assembles every packet. `yes` and `no` also work.",
	ValidateFunc:     firewallRuleBoolValidate,
	DiffSuppressFunc: firewallRuleBoolSuppress,
}

func firewallRuleBoolSuppress(k, old, new string, d *schema.ResourceData) bool {
	normalize := map[string]string{"yes": "true", "no": "false"}
	if v, ok := normalize[old]; ok {
		old = v
	}
	if v, ok := normalize[new]; ok {
		new = v
	}
	return old == new
}

// firewallRuleSchemaV0 is the type of a firewall rule's state before schema
// version 1, with the number and bool matchers.
func firewallRuleSchemaV0(s map[string]*schema.Schema) cty.Type {
	types := make(map[string]schema.ValueType, len(firewallRuleNumberMatchers))
	for _, f := range firewallRuleNumberMatchers {
		types[f] = schema.TypeInt
	}
	types["fragment"] = schema.TypeBool
	return stateTypeWithOldTypes(s, types)
}

// firewallRuleStateUpgradeV0 turns the number and bool matchers into strings.
// The state stored an unset one as 0 or false, so those become empty; a rule
// that sets 0 or false reads it back from the router on the next refresh.
func firewallRuleStateUpgradeV0(_ context.Context, rawState map[string]interface{}, _ interface{}) (map[string]interface{}, error) {
	for _, f := range firewallRuleNumberMatchers {
		switch v := rawState[f].(type) {
		case nil, string:
			// Absent, or already a string.
		case float64:
			rawState[f] = ""
			if v != 0 {
				rawState[f] = strconv.FormatFloat(v, 'f', -1, 64)
			}
		case bool:
			rawState[f] = ""
			if v {
				rawState[f] = "true"
			}
		default:
			rawState[f] = fmt.Sprint(v)
		}
	}
	return rawState, nil
}

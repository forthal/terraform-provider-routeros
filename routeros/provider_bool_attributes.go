package routeros

import (
	"context"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Attributes RouterOS takes as yes or no are a TypeBool (ADR-0005, decision 1):
//
//	"update_time": {
//		Type:             schema.TypeBool,
//		Optional:         true,
//		Description:      "...",
//		DiffSuppressFunc: AlwaysPresentNotUserProvided, // left out: the router keeps its value
//	},
//
// One that was a string "yes" in a release also goes into
// upgradeStringsToBools, which wraps the resource.
//
// A bool has two states for Terraform: the SDK plans no change when false is
// removed from a configuration. An argument with a third state, not set, that
// differs from no (the fragment matcher of the firewall, see
// firewallRuleNumberMatchers, and arp_gratuitous of the bridge filter) can
// therefore not be a TypeBool.

// upgradeStringsToBools adds a schema version to the resource r in which the
// attributes keys, "yes" or "no" as a string until then, are bools: the state
// upgrader turns "yes" and "true" into true, "no" and "false" into false, and
// anything else, such as an empty value, into no value. The upgraders r
// already has stay in front of it.
func upgradeStringsToBools(r *schema.Resource, keys ...string) *schema.Resource {
	types := make(map[string]schema.ValueType, len(keys))
	for _, k := range keys {
		types[k] = schema.TypeString
	}
	// The older upgraders took the type of these attributes from the schema of
	// today; they were strings in every earlier version.
	for i := range r.StateUpgraders {
		r.StateUpgraders[i].Type = stateTypeBoolsToStrings(r.StateUpgraders[i].Type, keys)
	}
	r.StateUpgraders = append(r.StateUpgraders, schema.StateUpgrader{
		Version: r.SchemaVersion,
		Type:    stateTypeWithOldTypes(r.Schema, types),
		Upgrade: stateMigrationStringToBool(keys...),
	})
	r.SchemaVersion++
	return r
}

// stateTypeBoolsToStrings is the state type t with the bools among keys as
// strings.
func stateTypeBoolsToStrings(t cty.Type, keys []string) cty.Type {
	if !t.IsObjectType() {
		return t
	}
	attrs := make(map[string]cty.Type, len(t.AttributeTypes()))
	for k, v := range t.AttributeTypes() {
		attrs[k] = v
	}
	for _, k := range keys {
		if attrs[k] == cty.Bool {
			attrs[k] = cty.String
		}
	}
	return cty.Object(attrs)
}

func stateMigrationStringToBool(keys ...string) schema.StateUpgradeFunc {
	return func(_ context.Context, rawState map[string]interface{}, _ interface{}) (map[string]interface{}, error) {
		for _, key := range keys {
			value, ok := rawState[key].(string)
			if !ok {
				continue // absent, null, or already a bool
			}
			switch value {
			case "yes", "true":
				rawState[key] = true
			case "no", "false":
				rawState[key] = false
			default:
				rawState[key] = nil
			}
		}
		return rawState, nil
	}
}

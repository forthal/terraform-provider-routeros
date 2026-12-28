package routeros

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// selectActions are what a rule of a select chain does: one of them.
var selectActions = []string{"do_group_num", "do_group_prfx", "do_jump", "do_select_num", "do_select_prfx", "do_take", "do_where"}

// selectNumbers and selectAddresses are the properties of a route that such a rule goes by, in full.
var (
	selectNumbers = []string{
		"bgp-input-local-as", "bgp-input-remote-as", "bgp-local-pref", "bgp-med", "bgp-out-med", "bgp-output-local-as",
		"bgp-output-remote-as", "bgp-path-len", "bgp-path-peer-prepend", "bgp-path-prepend", "bgp-weight", "distance", "dst-len",
		"ospf-ext-metric", "ospf-ext-tag", "ospf-metric", "ospf-tag", "rip-ext-metric", "rip-ext-tag", "rip-metric", "rip-tag",
		"scope", "target-scope",
	}
	selectAddresses = []string{
		"bgp-input-local-addr", "bgp-input-remote-addr", "bgp-output-local-addr", "bgp-output-remote-addr", "dst", "gw",
		"ospf-fwd", "pref-src",
	}
	selectChoices = []string{"smallest-none-best", "smallest-none-worst", "largest-none-best", "largest-none-worst"}
)

// validateSelectGroup takes one of the properties and a name.
func validateSelectGroup(properties []string) schema.SchemaValidateFunc {
	return func(i interface{}, k string) ([]string, []error) {
		v, _ := i.(string)
		property, name, _ := strings.Cut(v, ">")
		if !slices.Contains(properties, property) || name == "" || strings.Contains(name, ">") {
			return nil, []error{fmt.Errorf("%s: %q is not a property and a name with a > between them, such as %s>name; the properties are %s",
				k, v, properties[0], strings.Join(properties, ", "))}
		}
		return nil, nil
	}
}

// validateSelectCompare takes one of the properties and how to choose by it.
func validateSelectCompare(properties []string) schema.SchemaValidateFunc {
	return func(i interface{}, k string) ([]string, []error) {
		v, _ := i.(string)
		property, choice, _ := strings.Cut(v, ">")
		if !slices.Contains(properties, property) || !slices.Contains(selectChoices, choice) {
			return nil, []error{fmt.Errorf("%s: %q is not a property and one of %s with a > between them, such as %s>%s; the properties are %s",
				k, v, strings.Join(selectChoices, ", "), properties[0], selectChoices[0], strings.Join(properties, ", "))}
		}
		return nil, nil
	}
}

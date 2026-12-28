package routeros

import (
	"fmt"
	"regexp"
)

// selectActions are what a rule of a select chain does: one of them.
var selectActions = []string{"do_group_num", "do_group_prfx", "do_jump", "do_select_num", "do_select_prfx", "do_take", "do_where"}

var (
	reSelectGroup   = regexp.MustCompile(`^[a-z][a-z-]*>[^>]+$`)
	reSelectCompare = regexp.MustCompile(`^[a-z][a-z-]*>(smallest|largest)-none-(best|worst)$`)
)

// validateSelectGroup takes a property and a name. Which properties there are RouterOS knows.
func validateSelectGroup(i interface{}, k string) ([]string, []error) {
	if v, _ := i.(string); !reSelectGroup.MatchString(v) {
		return nil, []error{fmt.Errorf("%s: %q is not a property and a name with a > between them, such as bgp-med>name", k, v)}
	}
	return nil, nil
}

// validateSelectCompare takes a property and how to choose by it.
func validateSelectCompare(i interface{}, k string) ([]string, []error) {
	if v, _ := i.(string); !reSelectCompare.MatchString(v) {
		return nil, []error{fmt.Errorf("%s: %q is not a property and one of smallest-none-best, smallest-none-worst, "+
			"largest-none-best and largest-none-worst with a > between them, such as bgp-med>smallest-none-best", k, v)}
	}
	return nil, nil
}

package routeros

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

var reCacheSize = regexp.MustCompile(`^(none|unlimited|0|[1-9][0-9]{0,9})$`)

// cacheSizeEqual: RouterOS shows a size of 0 as none.
func cacheSizeEqual(_, old, new string, _ *schema.ResourceData) bool {
	return old == "none" && new == "0" || old == "0" && new == "none"
}

func validateCacheSize(i interface{}, k string) ([]string, []error) {
	if v, _ := i.(string); !reCacheSize.MatchString(v) {
		return nil, []error{fmt.Errorf("%s: %q is not a number of KiB without a unit, nor none or unlimited", k, v)}
	}
	return nil, nil
}

func validatePortNumber(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	if n, err := strconv.ParseUint(v, 10, 16); err != nil || n == 0 || strconv.FormatUint(n, 10) != v {
		return nil, []error{fmt.Errorf("%s: %q is not a port from 1 to 65535", k, v)}
	}
	return nil, nil
}

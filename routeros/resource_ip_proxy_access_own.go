package routeros

import (
	"fmt"
	"slices"
	"strings"
)

// validateProxyPort refuses the port 0: RouterOS takes it for a rule without a port and does not show it, so each plan
// would have it again. It is for dst_port and local_port of the three lists of rules of the proxy.
func validateProxyPort(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	ports := strings.Split(strings.TrimPrefix(v, "!"), ",")
	if slices.Contains(ports, "0") || slices.Contains(ports, "") {
		return nil, []error{fmt.Errorf("%s = %q has a port that is 0 or empty, which RouterOS takes for no port: "+
			"leave %s out for every port", k, v, k)}
	}
	return nil, nil
}

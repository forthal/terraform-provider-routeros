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

// proxyMethods are the methods that RouterOS offers. It takes any other text, too, and keeps it as it is (7.24.8, 7.25.3
// and 7.26rc4): a deny rule for get or GTE would let every request through.
var proxyMethods = []string{"CONNECT", "DELETE", "GET", "HEAD", "OPTIONS", "POST", "PUT", "TRACE"}

// validateProxyMethod is for method of the three lists of rules: one method or several with a comma, all of them after a !.
func validateProxyMethod(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	for m := range strings.SplitSeq(strings.TrimPrefix(v, "!"), ",") {
		if !slices.Contains(proxyMethods, m) {
			return nil, []error{fmt.Errorf("%s = %q: %q is none of the methods %s. RouterOS would take it, and the rule would never match",
				k, v, m, strings.Join(proxyMethods, ", "))}
		}
	}
	return nil, nil
}

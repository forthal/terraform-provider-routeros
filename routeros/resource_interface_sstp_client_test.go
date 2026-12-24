package routeros

import "testing"

func TestAccInterfaceSstpClientTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleInterfaceSstpClient, lifecycleOwn{
		values: map[string]ownValue{"disabled": {pair{true, true}, "see fixed"}, "add_default_route": {pair{true, true}, "see fixed"},
			"certificate": lifecycleCertificate},
		config: lifecycleCertificates,
		fixed: why{"enabled, the router would connect, and add a default route": {"disabled"},
			"RouterOS shows default-route-distance only with it": {"add_default_route"}},
		beforeImport: []ownStep{{
			why:    "the other value of add_default_route",
			values: map[string]any{"add_default_route": false, "default_route_distance": nil},
		}},
	})
}

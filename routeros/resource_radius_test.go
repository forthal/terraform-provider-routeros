package routeros

import "testing"

func TestAccRadiusTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleRadius, lifecycleOwn{
		values: map[string]ownValue{
			"certificate": lifecycleCertificate,
			"disabled":    {pair{true, true}, "see fixed"},
		},
		config:  lifecycleCertificates,
		fixed:   why{"enabled, the router would ask the server": {"disabled"}},
		cleared: why{planShowsIt: {"called_id", "domain", "realm", "secret", "service"}},
		refused: why{refusesEmpty: {"src_address"}},
		beforeImport: []ownStep{{
			why:    "the addresses take IPv6, too, and only both of the same kind",
			values: map[string]any{"address": "2001:db8::44", "src_address": "2001:db8::1"},
		}},
	})
}

func TestAccRadiusIncomingTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleRadiusIncoming, lifecycleOwn{
		values: map[string]ownValue{"vrf": {pair{"main", "main"}, "see fixed"}},
		fixed:  why{"another VRF would have to exist first": {"vrf"}},
	})
}

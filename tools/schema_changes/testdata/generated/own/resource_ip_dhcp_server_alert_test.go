package routeros

import "testing"

func TestAccIpDhcpServerAlertTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleIpDhcpServerAlert, lifecycleOwn{
		// To measure on a router: the own part has unknown for the two.
		cleared: why{planShowsIt: {"on_alert", "valid_server"}},
	})
}

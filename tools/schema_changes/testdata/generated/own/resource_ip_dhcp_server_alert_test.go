package routeros

import "testing"

func TestAccIpDhcpServerAlertTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleIpDhcpServerAlert)
}

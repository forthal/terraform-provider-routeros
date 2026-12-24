package routeros

import "testing"

func TestAccIpDhcpServerConfigTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleIpDhcpServerConfig)
}

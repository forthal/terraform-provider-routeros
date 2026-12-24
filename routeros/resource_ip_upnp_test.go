package routeros

import "testing"

func TestAccUPNPSettingsTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleIpUpnp, ownIpUpnp)
}

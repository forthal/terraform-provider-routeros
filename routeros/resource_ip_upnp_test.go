package routeros

import "testing"

func TestAccUPNPSettingsTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleIpUpnp, lifecycleOwn{
		cleared: why{planShowsIt: {"allow_disable_external_interface", "show_dummy_rule"}},
	})
}

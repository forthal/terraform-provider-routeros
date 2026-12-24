package routeros

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccSystemRouterboardButtonModeTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleSystemRouterboardButtonMode)
}

func TestAccSystemRouterboardButtonResetTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleSystemRouterboardButtonReset)
}

func TestAccSystemRouterboardUsbTest_basic(t *testing.T) {
	const path = "/system/routerboard/usb"
	testLifecycle(t, lifecycleSystemRouterboardUsb, lifecycleOwn{
		notReported: why{"RouterOS takes both and shows neither (7.25.3, hAP ax3)": {"type", "usb_mode"}},
		before: []ownFunc{{
			why: "nothing tells the values from before, so the test ends with the defaults",
			run: func(t *testing.T) {
				if os.Getenv(resource.EnvTfAcc) == "" {
					return // No router.
				}
				t.Cleanup(func() {
					if err := testSet(path, MikrotikItem{"type": "auto", "usb-mode": "automatic"}); err != nil {
						t.Errorf("putting back %s: %v", path, err)
					}
				})
			},
		}},
	})
}

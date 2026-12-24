package routeros

import "testing"

// No radio has the address, so the interface stays unbound.
func TestAccCapsManInterfaceTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleCapsManInterface, lifecycleOwn{
		untested: why{"needs another interface with a radio": {"master_interface"}},
	})
}

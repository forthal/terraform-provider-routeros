package routeros

import "testing"

// A number that RouterOS shows without a value is not set. The plan is empty with a 0 in the configuration, which RouterOS
// may show that way, and without the line; another number is put back.
func TestEmptyNumberPlans(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path = "/caps-man/channel"
	for _, tt := range []struct {
		name, line, router string // router is what it shows after the apply.
		change             planned
	}{
		{"0", "tx_power = 0", "", nil},
		{"no line", "", "", nil},
		{"no line, and a 0", "", "0", nil},
		{"another number", "tx_power = 5", "", planned{"tx_power": {0, 5}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{})
			tf := newTerraformCLI(t)
			config := `resource "routeros_capsman_channel" "test" {
				name = "a"
				` + tt.line + `
			}`
			tf.apply(config)
			f.mu.Lock()
			f.menus[path][0]["tx-power"] = tt.router
			f.mu.Unlock()
			for range 2 { // The second one reads what the first has left in the state.
				if tt.change != nil {
					tf.plan(config).does("update routeros_capsman_channel.test").changes("routeros_capsman_channel.test", tt.change)
					return
				}
				tf.plan(config).does().quiet()
				tf.refresh(config)
			}
		})
	}
}

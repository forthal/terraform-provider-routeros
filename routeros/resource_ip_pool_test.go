package routeros

import "testing"

func TestAccIpPoolTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleIpPool, lifecycleOwn{
		config: ownConfig{why: "pools for next_pool", hcl: `
resource "routeros_ip_pool" "a" {
  name   = "lifecycle-a"
  ranges = ["198.51.100.1-198.51.100.9"]
}
resource "routeros_ip_pool" "b" {
  name   = "lifecycle-b"
  ranges = ["198.51.100.11-198.51.100.19"]
}
`},
		values: map[string]ownValue{"next_pool": {
			pair{ref{"routeros_ip_pool.a.name", "lifecycle-a"}, ref{"routeros_ip_pool.b.name", "lifecycle-b"}},
			"a pool that exists",
		}},
		refused:  why{refusesEmpty: {"next_pool"}},
		replaced: why{"the schema has ForceNew, although RouterOS can rename a pool": {"name"}},
	})
}

package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testQueueType = "routeros_queue_type.test"

func TestAccQueueTypeTest_basic(t *testing.T) {
	t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
				Steps: []resource.TestStep{
					{
						Config: testAccQueueTypeConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testQueueType),
							resource.TestCheckResourceAttr(testQueueType, "name", "pcq-test"),
							resource.TestCheckResourceAttr(testQueueType, "kind", "pcq"),
							resource.TestCheckResourceAttr(testQueueType, "pcq_rate", "0"),
							resource.TestCheckResourceAttr(testQueueType, "pcq_limit", "50"),
							resource.TestCheckResourceAttr(testQueueType, "pcq_classifier.0", "dst-address"),
						),
					},
				},
			})

		})
	}
}

func testAccQueueTypeConfig() string {
	return fmt.Sprintf(`%v

resource "routeros_queue_type" "test" {
  name           = "pcq-test"
  kind           = "pcq"
  pcq_rate       = 0
  pcq_limit      = 50
  pcq_classifier = ["dst-address"]
}
`, providerConfig)
}

// A number without a unit is seconds to RouterOS, also for the times of CoDel,
// which are milliseconds in practice. The plan after each apply is empty.
func TestAccQueueTypeTest_times(t *testing.T) {
	config := func(time string) string {
		return fmt.Sprintf(`%s
resource "routeros_queue_type" "codel" {
  name           = "t049-codel"
  kind           = "codel"
  codel_interval = "%[2]s"
  codel_target   = "%[2]s"
}

resource "routeros_queue_type" "fq_codel" {
  name              = "t049-fq-codel"
  kind              = "fq-codel"
  fq_codel_interval = "%[2]s"
  fq_codel_target   = "%[2]s"
}

resource "routeros_queue_type" "cake" {
  name     = "t049-cake"
  kind     = "cake"
  cake_rtt = "%[2]s"
}
`, providerConfig, time)
	}
	onRouter := func(time string) resource.TestCheckFunc {
		var checks []resource.TestCheckFunc
		for _, c := range [][2]string{{"codel", "codel-interval"}, {"codel", "codel-target"},
			{"fq_codel", "fq-codel-interval"}, {"fq_codel", "fq-codel-target"}, {"cake", "cake-rtt"}} {
			checks = append(checks, testCheckRouterItemValues("routeros_queue_type."+c[0], "/queue/type", c[1], time))
		}
		return resource.ComposeTestCheckFunc(checks...)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
				Steps: []resource.TestStep{
					{Config: config("5ms"), Check: onRouter("5ms")},
					{Config: config("00:00:05"), Check: onRouter("5s")},
					{
						Config: config("5"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{Config: config("100ms"), Check: onRouter("100ms")},
					{Config: config("100"), Check: onRouter("1m40s")},
				},
			})
		})
	}
}

// A queue type of every kind with nothing but its name shows no change, nor
// does one from which the attributes were removed: resource.Test expects an
// empty plan after each apply.
func TestAccQueueTypeTest_leftOut(t *testing.T) {
	kinds := []string{"bfifo", "cake", "codel", "fq-codel", "mq-pfifo", "none", "pcq", "pfifo", "red", "sfq"}
	config := func(attrs map[string]string) string {
		s := providerConfig
		for _, kind := range kinds {
			s += fmt.Sprintf(`
resource "routeros_queue_type" "%[1]s" {
  name = "t049-%[1]s"
  kind = "%[1]s"
  %[2]s
}
`, kind, attrs[kind])
		}
		return s
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
				Steps: []resource.TestStep{
					{Config: config(nil)},
					{Config: config(map[string]string{
						"cake":     "cake_atm = \"ptm\"\n  cake_rtt_scheme = \"lan\"\n  cake_nat = true\n  cake_wash = true",
						"codel":    "codel_ecn = true\n  codel_limit = 1001",
						"fq-codel": "fq_codel_ecn = false\n  fq_codel_flows = 512",
						"pcq":      "pcq_classifier = [\"dst-address\"]\n  pcq_rate = 1000",
						"red":      "red_limit = 61",
						"sfq":      "sfq_perturb = 6",
					})},
					{Config: config(nil)},
					// The scheme sets the overhead and the MPU.
					{Config: config(map[string]string{"cake": `cake_overhead_scheme = "docsis"`}),
						Check: testCheckRouterItemAttr("routeros_queue_type.cake", "/queue/type", "cake-mpu", "64")},
					// RouterOS 7.24 has the word misspelled.
					{Config: config(map[string]string{"cake": `cake_overhead_scheme = "conservative"`}),
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil }},
					{Config: config(map[string]string{"cake": `cake_overhead_scheme = "convervative"`}),
						SkipFunc: func() (bool, error) { return testCheckMinVersion(t, "7.25"), nil }},
					{Config: config(nil)},
				},
			})
		})
	}
}

// Attributes left out of the configuration follow the router when another
// scheme or kind changes them, and no update writes the old values back. The
// plan after each apply is empty (resource.Test checks it).
func TestAccQueueTypeTest_scheme(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
				Steps:                    queueTypeSchemeSteps(),
			})
		})
	}
}

// RouterOS keeps the schemes of a queue type while it has another kind and does
// not show them. One that Terraform did not set must not win in the first apply.
func TestAccQueueTypeTest_hiddenScheme(t *testing.T) {
	for _, name := range testNames {
		for attr, steps := range queueTypeHiddenSchemeSteps(t) {
			t.Run(name+"/"+attr, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
					Steps:                    steps,
				})
			})
		}
	}
}

// queueTypeHiddenSchemeSteps are the steps of TestAccQueueTypeTest_hiddenScheme
// for each attribute. TestQueueTypeTerraform goes through them without a router.
func queueTypeHiddenSchemeSteps(t *testing.T) map[string][]resource.TestStep {
	const path, address = "/queue/type", "routeros_queue_type.test"
	config := func(kind, attrs string) string {
		return fmt.Sprintf(`%s
resource "routeros_queue_type" "test" {
  name = "t049-hidden"
  kind = "%s"
  %s
}
`, providerConfig, kind, attrs)
	}
	res := map[string][]resource.TestStep{}
	for _, c := range []struct{ attr, value, set, want string }{
		{"cake_rtt", `"50ms"`, "cake-rtt", "50ms"},
		{"cake_overhead", "5", "cake-overhead", "5"},
		{"cake_atm", `"atm"`, "cake-atm", "atm"},
		{"cake_mpu", "70", "cake-mpu", "70"},
		{"cake_nat", "true", "cake-overhead-scheme", ""}, // the values of the schemes stay
	} {
		var id string
		res[c.attr] = []resource.TestStep{
			{
				Config: config("codel", ""),
				Check: func(s *terraform.State) error {
					id = s.RootModule().Resources[address].Primary.ID
					return nil
				},
			},
			{
				PreConfig: func() {
					client, close, err := testRouterClient()
					if err != nil {
						t.Fatal(err)
					}
					defer close()
					for _, item := range []MikrotikItem{
						{"kind": "cake", "cake-rtt-scheme": "lan", "cake-overhead-scheme": "docsis"},
						{"kind": "codel"},
					} {
						if _, err := UpdateItem(&ItemId{Id, id}, path, item, client); err != nil {
							t.Fatal(err)
						}
					}
				},
				Config: config("cake", c.attr+" = "+c.value),
				Check:  testCheckRouterItemAttr(address, path, c.set, c.want),
			},
		}
	}
	return res
}

// queueTypeSchemeSteps are the steps of TestAccQueueTypeTest_scheme.
// TestQueueTypeTerraform goes through them without a router.
func queueTypeSchemeSteps() []resource.TestStep {
	const path = "/queue/type"
	type step struct {
		attrs string
		want  map[string]string // on the router, "" for one it does not show
	}
	steps := []step{
		{`cake_overhead_scheme = "pppoa-vcmux"`, map[string]string{"cake-atm": "atm", "cake-overhead": "10"}},
		{`cake_overhead_scheme = "docsis"`, map[string]string{"cake-atm": "", "cake-mpu": "64", "cake-overhead": "18"}},
		{`cake_overhead_scheme = "pppoe-ptm"`, map[string]string{"cake-atm": "ptm", "cake-mpu": "", "cake-overhead": "30"}},
		{"cake_overhead = 5\n  cake_atm = \"none\"", map[string]string{"cake-atm": "", "cake-overhead": "5"}},
		{`cake_rtt_scheme = "lan"`, map[string]string{"cake-rtt": "1ms", "cake-rtt-scheme": "lan"}},
		{`cake_rtt_scheme = "metro"`, map[string]string{"cake-rtt": "10ms", "cake-rtt-scheme": "metro"}},
		// Left out, the scheme stays, unless cake_rtt is in the configuration.
		{"cake_nat = true", map[string]string{"cake-rtt": "10ms", "cake-rtt-scheme": "metro"}},
		{`cake_rtt = "50ms"`, map[string]string{"cake-rtt": "50ms", "cake-rtt-scheme": ""}},
		{`cake_rtt_scheme = "none"`, map[string]string{"cake-rtt": "50ms", "cake-rtt-scheme": ""}},
		// none in the configuration, which RouterOS does not report: later updates work.
		{"cake_rtt = \"50ms\"\n  cake_rtt_scheme = \"none\"", map[string]string{"cake-rtt": "50ms", "cake-rtt-scheme": ""}},
		{"cake_rtt = \"60ms\"\n  cake_rtt_scheme = \"none\"", map[string]string{"cake-rtt": "60ms", "cake-rtt-scheme": ""}},
		{`cake_atm = "none"`, map[string]string{"cake-atm": ""}},
		{"cake_atm = \"none\"\n  cake_nat = true", map[string]string{"cake-atm": "", "cake-nat": "true"}},
		{`cake_overhead_scheme = "docsis"`, map[string]string{"cake-atm": "", "cake-mpu": "64"}},
		{`cake_atm = "none"`, map[string]string{"cake-atm": ""}},
		{`cake_overhead_scheme = "pppoa-vcmux"`, map[string]string{"cake-atm": "atm"}},
		{`cake_atm = "none"`, map[string]string{"cake-atm": ""}},
	}
	config := func(kind, attrs string) string {
		return fmt.Sprintf(`%s
resource "routeros_queue_type" "test" {
  name = "t049-scheme"
  kind = "%s"
  %s
}

// Its plan has values that a scheme of the other one changes.
resource "routeros_queue_type" "other" {
  name = "t049-${coalesce(routeros_queue_type.test.cake_rtt, "x")}-${coalesce(routeros_queue_type.test.cake_overhead, 0)}"
  kind = "pfifo"
}
`, providerConfig, kind, attrs)
	}
	check := func(want map[string]string) resource.TestCheckFunc {
		var checks []resource.TestCheckFunc
		for attr, v := range want {
			checks = append(checks, testCheckRouterItemAttr(testQueueType, path, attr, v))
			if v == "" {
				checks = append(checks, testCheckEmpty(testQueueType, KebabToSnake(attr)))
			} else {
				checks = append(checks, resource.TestCheckResourceAttr(testQueueType, KebabToSnake(attr), v))
			}
		}
		return resource.ComposeAggregateTestCheckFunc(checks...)
	}
	var tests []resource.TestStep
	for _, s := range steps {
		tests = append(tests, resource.TestStep{Config: config("cake", s.attrs), Check: check(s.want)})
	}
	// Another kind, with the attributes of the old one left out.
	for _, s := range []struct{ kind, attrs, attr, value string }{
		{"fq-codel", `fq_codel_target = "7ms"`, "fq-codel-target", "7ms"},
		{"codel", "", "codel-target", "5ms"},
		{"cake", "", "cake-rtt", "60ms"},
		{"fq-codel", "", "fq-codel-ecn", "true"},
		{"pcq", "pcq_rate = 1000", "pcq-rate", "1000"},
		// The scheme of a cake before does not win over cake_rtt, though it is not shown meanwhile.
		{"cake", `cake_rtt_scheme = "lan"`, "cake-rtt", "1ms"},
		{"codel", "", "codel-target", "5ms"},
		{"cake", `cake_rtt = "50ms"`, "cake-rtt", "50ms"},
		{"cake", `cake_overhead_scheme = "docsis"`, "cake-overhead", "18"},
		{"codel", "", "codel-target", "5ms"},
		{"cake", "cake_overhead = 5", "cake-overhead", "5"},
		// The old scheme does not come back either.
		{"cake", `cake_overhead_scheme = "docsis"`, "cake-overhead", "18"},
		{"codel", "", "codel-target", "5ms"},
		{"cake", "", "cake-overhead-scheme", ""},
	} {
		tests = append(tests, resource.TestStep{Config: config(s.kind, s.attrs),
			Check: testCheckRouterItemAttr(testQueueType, path, s.attr, s.value)})
	}
	return tests
}

// testCheckEmpty checks that the state has no value for the attribute.
func testCheckEmpty(name, attr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if v := s.RootModule().Resources[name].Primary.Attributes[attr]; v != "" && v != "0" && v != "none" {
			return fmt.Errorf("%s: %s = %q in the state, want none", name, attr, v)
		}
		return nil
	}
}

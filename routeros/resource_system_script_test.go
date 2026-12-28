package routeros

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The script runs when launch_trigger gets a new value, and only then. RouterOS counts the runs, those that fail, too.
// After an error the next apply tries again, unless the script has run.
func TestAccSystemScriptLaunchTrigger(t *testing.T) {
	const name, other = "launch-trigger", "launch-trigger-2"
	const good, bad, slow = `:log info "launch-trigger"`, `:error "launch-trigger failed"`, `:delay 7s`
	step := func(name, source, trigger, runs string) resource.TestStep {
		if trigger != "" {
			trigger = fmt.Sprintf("launch_trigger = %q", trigger)
		}
		return resource.TestStep{
			Config: fmt.Sprintf(`
provider "routeros" {
  rest_timeout = 5
}

resource "routeros_system_script" "test" {
  name   = %q
  source = %q
  policy = ["read", "write", "test"]
  %s
}
`, name, source, trigger),
			Check: func(s *terraform.State) error {
				item, err := testReadItem("/system/script", []string{"name=" + name})
				if err != nil {
					return err
				}
				state := s.RootModule().Resources["routeros_system_script.test"].Primary.Attributes["run_count"]
				if got := item["run-count"]; got != runs && (got != "" || runs != "0") || state != got {
					return fmt.Errorf("the script ran %q times, and %q in the state, want %s", got, state, runs)
				}
				if item["source"] != source {
					return fmt.Errorf("the source is %q, want %q", item["source"], source)
				}
				return nil
			},
		}
	}
	fails := func(s resource.TestStep, message string) resource.TestStep {
		s.ExpectError = regexp.MustCompile(strings.ReplaceAll(message, " ", `\s+`))
		return s
	}
	// taken has another script with the name that the next step writes.
	taken := func(t *testing.T, s resource.TestStep, is bool) resource.TestStep {
		s.PreConfig = func() {
			c, done, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			if is {
				_, err = CreateItem(t.Context(), MikrotikItem{"name": other, "source": good}, "/system/script", c)
			} else {
				var item MikrotikItem
				if item, err = testReadItem("/system/script", []string{"name=" + other}); err == nil {
					err = DeleteItem(&ItemId{Id, item[".id"]}, "/system/script", c)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		return s
	}
	steps := func(t *testing.T) []resource.TestStep {
		return []resource.TestStep{
			step(name, good, "", "0"),
			step(name, good, "first", "1"),
			step(name, good+"\n", "first", "1"),
			step(name, good, "second", "2"),
			fails(step(name, bad, "third", ""), "running it failed.*launch-trigger failed"),
			step(name, good, "third", "4"),
			// The write before it fails: the script did not run, so the same apply runs it.
			taken(t, fails(step(other, good+"\n", "fourth", ""), "unique name|such name already exists"), true),
			taken(t, step(other, good+"\n", "fourth", "5"), false),
			fails(step(other, slow, "fifth", ""), "did not answer in time.*may still be running.*the next apply runs it again"),
			step(other, good, "fifth", "7"),
			step(other, good, "", "7"),
		}
	}
	created := []resource.TestStep{ // After the error Terraform makes a new one.
		fails(step(name, bad, "first", ""), "running it failed.*launch-trigger failed"),
		step(name, good, "first", "1"),
	}

	if os.Getenv(resource.EnvTfAcc) == "" {
		if !testInFakeProcess(t) {
			return
		}
		for _, transport := range testNames {
			f := testFakeRouter(t, &lifecycleRun{})
			if transport == "API" {
				testFakeAPI(t, f)
			}
			// The read after the run fails: the script ran, and does not run again.
			lost := fails(step(name, good, "second", ""), "interrupted")
			lost.PreConfig = func() {
				ran := false
				f.broken = func(method, path string, _ MikrotikItem) bool {
					f.down = ran && method == http.MethodGet
					ran = ran || path == "/system/script/run"
					return false
				}
			}
			again := step(name, good, "second", "2")
			again.PreConfig = func() { f.broken, f.down = nil, false }
			for _, steps := range [][]resource.TestStep{steps(t), created, {step(name, good, "first", "1"), lost, again}} {
				testUnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: steps})
			}
		}
		return
	}
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, transport)
			for _, steps := range [][]resource.TestStep{steps(t), created} {
				resource.Test(t, resource.TestCase{
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy("/system/script", "routeros_system_script"),
					Steps:                    steps,
				})
			}
		})
	}
}

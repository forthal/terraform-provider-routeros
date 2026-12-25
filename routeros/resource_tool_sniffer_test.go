package routeros

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testToolSniffer = "routeros_tool_sniffer.test"

func TestAccToolSnifferTest_basic(t *testing.T) {
	// t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						// RouterOS refuses to start a sniffer that runs.
						PreConfig: func() { testSniffer(t, crudStart, "start") },
						Config:    testAccToolSnifferConfig("or"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testToolSniffer),
							resource.TestCheckResourceAttr(testToolSniffer, "streaming_enabled", "true"),
							resource.TestCheckResourceAttr(testToolSniffer, "streaming_server", "192.168.88.5:37008"),
							resource.TestCheckResourceAttr(testToolSniffer, "filter_stream", "true"),
							resource.TestCheckResourceAttr(testToolSniffer, "filter_interface.0", "ether3"),
							resource.TestCheckResourceAttr(testToolSniffer, "filter_direction", "rx"),
							resource.TestCheckResourceAttr(testToolSniffer, "filter_operator_between_entries", "or"),
						),
					},
					{
						Config: testAccToolSnifferConfig("and"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testToolSniffer),
							resource.TestCheckResourceAttr(testToolSniffer, "streaming_enabled", "true"),
							resource.TestCheckResourceAttr(testToolSniffer, "streaming_server", "192.168.88.5:37008"),
							resource.TestCheckResourceAttr(testToolSniffer, "filter_stream", "true"),
							resource.TestCheckResourceAttr(testToolSniffer, "filter_interface.0", "ether3"),
							resource.TestCheckResourceAttr(testToolSniffer, "filter_direction", "rx"),
							resource.TestCheckResourceAttr(testToolSniffer, "filter_operator_between_entries", "and"),
						),
					},
				},
			})

		})
	}
}

func testAccToolSnifferConfig(param string) string {
	return fmt.Sprintf(`%v

resource "routeros_tool_sniffer" "test" {
  streaming_enabled = true
  streaming_server  = "192.168.88.5:37008"
  filter_stream     = true

  filter_interface                = ["ether3"]
  filter_direction                = "rx"
  filter_operator_between_entries = "%v"
}
`, providerConfig, param)
}

// testSniffer starts or stops the sniffer with the login of the environment.
func testSniffer(t *testing.T, method crudMethod, command string) {
	t.Helper()
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	if err := snifferCommand(c, method, command); err != nil {
		t.Fatal(err)
	}
}

// RouterOS refuses start and stop to a login without the policies sniff and
// test, and takes the settings. The apply has to say so.
func TestAccToolSnifferWithoutPolicy(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	config := func(enabled bool, memoryLimit int) string {
		return fmt.Sprintf(`%s
resource "routeros_tool_sniffer" "test" {
  enabled          = %v
  filter_interface = ["ether3"]
  memory_limit     = %d
}
`, providerConfig, enabled, memoryLimit)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			testRestoreItem(t, snifferPath, nil, "filter-interface", "memory-limit", "streaming-enabled")
			// Left on, it would be on the plan of every step.
			if err := testSet(snifferPath, MikrotikItem{"streaming-enabled": "no"}); err != nil {
				t.Fatal(err)
			}
			admin, closeAdmin, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeAdmin)
			t.Cleanup(func() {
				if err := stopSniffer(admin); err != nil {
					t.Error(err)
				}
			})
			command := func(method crudMethod, command string) func() {
				return func() {
					if err := snifferCommand(admin, method, command); err != nil {
						t.Fatal(err)
					}
				}
			}
			testUserWithoutSensitive(t, admin, testPolicyWithoutSensitive)
			refused := func(command string) *regexp.Regexp {
				return regexp.MustCompile(`(?s)did\s+not\s+` + command + `\s+it.*policies\s+sniff\s+and\s+test`)
			}
			resource.Test(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config(true, 100), ExpectError: refused("start")},
					{Config: config(false, 100)}, // nothing to stop
					{Config: config(true, 101), ExpectError: refused("start")},
					{PreConfig: command(crudStart, "start"), Config: config(false, 102), ExpectError: refused("stop")},
					{PreConfig: command(crudStop, "stop"), Config: config(false, 102)},
				},
			})
		})
	}
}

// snifferTestClient is a router with a sniffer that runs or not.
type snifferTestClient struct {
	staticTestClient
	refused string   // the command that fails
	sent    []string // set, start and stop
}

func (c *snifferTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudRead {
		return c.staticTestClient.SendRequest(method, url, item, result)
	}
	command := map[crudMethod]string{crudPost: "set", crudStart: "start", crudStop: "stop"}[method]
	want := snifferPath
	if c.transport == TransportREST {
		want += "/" + command
	}
	if url.Path != want {
		return fmt.Errorf("%s sent to %s", command, url.Path)
	}
	c.sent = append(c.sent, command)
	running := c.items[0]["running"] == "true"
	switch {
	case command == c.refused:
		return errors.New("not enough permissions (9)")
	case command == "start" && running:
		return errors.New("failure: already running")
	case command != "set":
		c.items[0]["running"] = fmt.Sprint(command == "start")
	}
	return nil
}

// A sniffer that RouterOS does not start or stop is an error of the apply.
func TestToolSnifferStartStop(t *testing.T) {
	staticTestSetVersion(t)
	r := Provider().ResourcesMap["routeros_tool_sniffer"]
	const create, update, destroy = "create", "update", "destroy"
	for _, tt := range []struct {
		change           string
		running, enabled bool // on the router, and in the configuration
		refused          string
		sent             string
		err              string // "" for an apply that works
	}{
		{create, false, true, "", "set start", ""},
		{create, false, false, "", "set", ""},
		{create, true, true, "", "stop set start", ""},
		{create, true, false, "", "stop set", ""},
		{create, false, true, "start", "set start", "did not start it"},
		{create, false, false, "stop", "set", ""}, // nothing to stop
		{create, true, false, "stop", "stop", "did not stop it"},
		{update, false, true, "", "set start", ""},
		{update, true, true, "", "stop set start", ""},
		{update, true, false, "", "stop set", ""},
		{update, false, true, "start", "set start", "did not start it"},
		{update, true, false, "stop", "stop", "did not stop it"},
		{update, true, true, "stop", "stop", "did not stop it"},
		{destroy, true, false, "", "stop", ""},
		{destroy, false, false, "stop", "", ""},
		{destroy, true, false, "stop", "stop", "did not stop it"},
	} {
		for name, transport := range testTransports {
			t.Run(fmt.Sprintf("%s, running %v, enabled %v, refused %s/%s", tt.change, tt.running, tt.enabled, cmp.Or(tt.refused, "nothing"), name), func(t *testing.T) {
				c := &snifferTestClient{refused: tt.refused, staticTestClient: staticTestClient{transport: transport,
					items: []MikrotikItem{{"running": fmt.Sprint(tt.running), "memory-limit": "100"}}}}
				state := &terraform.InstanceState{}
				if tt.change != create {
					state = &terraform.InstanceState{ID: "tool.sniffer", Attributes: map[string]string{"id": "tool.sniffer",
						"enabled": fmt.Sprint(tt.running), "running": fmt.Sprint(tt.running), "memory_limit": "100"}}
				}
				diff := &terraform.InstanceDiff{Destroy: true}
				if tt.change != destroy {
					values := map[string]cty.Value{"enabled": cty.BoolVal(tt.enabled), "memory_limit": cty.NumberIntVal(101)}
					var err error
					if diff, err = staticTestDiff(r, state, values); err != nil {
						t.Fatal(err)
					}
					diff.RawConfig = staticTestConfig(r, values)
				}
				after, diags := r.Apply(t.Context(), state, diff, c)

				if got := strings.Join(c.sent, " "); got != tt.sent {
					t.Errorf("sent %q, want %q", got, tt.sent)
				}
				if tt.err == "" {
					if diags.HasError() {
						t.Error(diags)
					}
					return
				}
				if !diags.HasError() || !strings.Contains(diags[0].Summary, tt.err) || !strings.Contains(diags[0].Summary, "policies sniff and test") {
					t.Errorf("diagnostics %v, want %q", diags, tt.err)
				}
				// The state has nothing that is not on the router: a create leaves none, and the others leave the old one.
				if tt.change == create {
					if after != nil && after.ID != "" {
						t.Errorf("the state has %v", after)
					}
				} else if after == nil || after.Attributes["memory_limit"] != "100" || after.Attributes["enabled"] != fmt.Sprint(tt.running) {
					t.Errorf("the state has %v", after)
				}
			})
		}
	}
}

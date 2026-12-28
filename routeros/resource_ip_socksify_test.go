package routeros

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-cty/cty"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAnswers asks the router whether something of its own listens on a TCP port.
func testAnswers(c Client, port string) (bool, error) {
	res, err := CreateItem(context.Background(), MikrotikItem{"type": "tcp-conn", "host": "127.0.0.1", "port": port, "interval": "1s", "timeout": "900ms",
		"startup-delay": "0s", "comment": "lifecycle socksify"}, "/tool/netwatch", c)
	if err != nil {
		return false, err
	}
	id := res[".id"]
	if id == "" {
		id = res["ret"]
	}
	defer func() { _ = DeleteItem(&ItemId{Id, id}, "/tool/netwatch", c) }()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		items, err := ReadItems(&ItemId{Id, id}, "/tool/netwatch", c)
		if err != nil {
			return false, err
		}
		if len(*items) == 1 && ((*items)[0]["status"] == "up" || (*items)[0]["status"] == "down") {
			return (*items)[0]["status"] == "up", nil
		}
	}
	return false, errors.New("netwatch has no answer after 20 seconds")
}

func testSocksifyPorts(want map[string]bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, close, err := testRouterClient()
		if err != nil {
			return err
		}
		defer close()
		for port, answers := range want {
			got, err := testAnswers(c, port)
			if err != nil {
				return err
			}
			if got != answers {
				return fmt.Errorf("the port %s answers: %v, want %v", port, got, answers)
			}
		}
		return nil
	}
}

// RouterOS uses a change of a service that is on only after it was off: the provider turns it off and on again, so the
// new port answers and the old one does not. Without a server at the other end nothing goes through it.
func TestAccIpSocksifyUpdate(t *testing.T) {
	testRequireCHR(t, "it starts a service, and a real router can have clients")
	config := func(port int, disabled bool) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_ip_socksify" "test" {
  name          = "lifecycle"
  disabled      = %v
  port          = %d
  socks5_server = "192.0.2.1"
}
`, disabled, port)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/socksify", "routeros_ip_socksify"),
				Steps: []resource.TestStep{
					{Config: config(1952, false), Check: testSocksifyPorts(map[string]bool{"1952": true, "1953": false})},
					{Config: config(1953, false), Check: testSocksifyPorts(map[string]bool{"1952": false, "1953": true})},
					{Config: config(1953, true), Check: testSocksifyPorts(map[string]bool{"1953": false})},
					{Config: config(1952, false), Check: testSocksifyPorts(map[string]bool{"1952": true, "1953": false})},
				},
			})
		})
	}
}

// socksifyRouter keeps what the writes set, but for the one that it refuses. Of one it takes, and the answer is lost.
type socksifyRouter struct {
	staticTestClient
	refuses, loses int
}

func (c *socksifyRouter) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if err := c.staticTestClient.SendRequest(method, url, item, result); err != nil || method == crudRead {
		return err
	}
	if len(c.writes) == c.refuses {
		return errors.New("failure: refused")
	}
	for k, v := range item {
		c.items[0][k] = v
	}
	if len(c.writes) == c.loses {
		return io.ErrUnexpectedEOF
	}
	return nil
}

// Only a service that was on and stays on goes off for the new values, and on again, and not for its name or its
// comment. After an error the next plan shows what is missing, and it never misses a service that runs with old values.
func TestUpdateSocksifyWrites(t *testing.T) {
	staticTestSetVersion(t)
	const port, on = "1953 ", " no"
	for name, tt := range map[string]struct {
		wasOff, off, noLine bool // noLine: the configuration does not have disabled
		port                int64
		comment             string
		refuses, loses      int
		want                []string // the port and disabled of each write
		message, detail     string
		plan                []string // what the plan after it changes
	}{
		"another port":            {port: 1953, comment: "a", want: []string{port + "yes", on}},
		"another comment":         {port: 1952, comment: "b", want: []string{" no"}},
		"another port while off":  {wasOff: true, off: true, port: 1953, comment: "a", want: []string{port + "yes"}},
		"another port, turned on": {wasOff: true, port: 1953, comment: "a", want: []string{port + "no"}},
		"turned off":              {off: true, port: 1953, comment: "a", want: []string{port + "yes"}},
		"refused":                 {port: 1953, comment: "a", refuses: 1, want: []string{port + "yes"}, message: "failure: refused", plan: []string{"port"}},
		"refused with a comment": {port: 1953, comment: "b", refuses: 1, want: []string{port + "yes"}, message: "failure: refused",
			plan: []string{"comment", "port"}},
		"not turned on again": {port: 1953, comment: "a", refuses: 2, want: []string{port + "yes", on},
			message: "the service a has its new values and is off now", detail: "disabled = false", plan: []string{"disabled"}},
		"not turned on again, without disabled": {noLine: true, port: 1953, comment: "a", refuses: 2, want: []string{port + "yes", on},
			message: "is off now", detail: "/ip/socksify/enable"},
		"the answer lost": {port: 1953, comment: "a", loses: 1, want: []string{port + "yes"},
			message: "may have its new values and be off now", detail: "disabled = false", plan: []string{"disabled"}},
		"the answer lost, without disabled": {noLine: true, port: 1953, comment: "a", loses: 1, want: []string{port + "yes"},
			message: "may have its new values and be off now", detail: "/ip/socksify/enable"},
		"the second answer lost": {port: 1953, comment: "a", loses: 2, want: []string{port + "yes", on},
			message: "has its new values and may be off now", detail: "/ip/socksify/enable"},
	} {
		c := &socksifyRouter{refuses: tt.refuses, loses: tt.loses, staticTestClient: staticTestClient{items: []MikrotikItem{
			{".id": "*1", "name": "a", "port": "1952", "disabled": fmt.Sprint(tt.wasOff)}}}}
		config := map[string]cty.Value{"name": cty.StringVal("a"), "port": cty.NumberIntVal(tt.port), "comment": cty.StringVal(tt.comment), "disabled": cty.BoolVal(tt.off)}
		if tt.noLine {
			delete(config, "disabled")
		}
		r := ResourceIpSocksify()
		state, diags := staticTestApplyTo(t, r, &sdkterraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1",
			"name": "a", "port": "1952", "comment": "a", "disabled": fmt.Sprint(tt.wasOff)}}, config, c)
		message, detail := "", ""
		if diags.HasError() {
			last := diags[len(diags)-1]
			message, detail = last.Summary, last.Detail
		} else if got := state.Attributes["disabled"]; got != fmt.Sprint(tt.off) { // what the apply leaves, before any read
			t.Errorf("%s: the state has disabled = %s after the apply, want %t", name, got, tt.off)
		}
		if (message == "") != (tt.message == "") || !strings.Contains(message, tt.message) || !strings.Contains(detail, tt.detail) {
			t.Errorf("%s: the error is %q (%q), want %q (%q)", name, message, detail, tt.message, tt.detail)
		}
		var got []string
		for _, w := range c.writes {
			sent := w.item["port"]
			if sent == "1952" {
				sent = ""
			}
			got = append(got, sent+" "+w.item["disabled"])
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: sent %q, want %q", name, got, tt.want)
		}

		state, diags = r.RefreshWithoutUpgrade(t.Context(), state, c)
		if diags.HasError() {
			t.Fatalf("%s: %v", name, diags)
		}
		diff, err := staticTestDiff(r, state, config)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var plan []string
		if diff != nil {
			plan = slices.Sorted(maps.Keys(diff.Attributes))
		}
		if !slices.Equal(plan, tt.plan) {
			t.Errorf("%s: the next plan changes %q, want %q", name, plan, tt.plan)
		}
	}
}

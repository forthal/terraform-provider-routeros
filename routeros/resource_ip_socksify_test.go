package routeros

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"reflect"
	"slices"
	"strconv"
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

// RouterOS finds what listens by the name that a service had when it was turned on. A service that gets another name while
// it is on would leave its port open for ever, also after the removal: each case ends with one.
func TestAccIpSocksifyRename(t *testing.T) {
	testRequireCHR(t, "it starts a service, and a real router can have clients")
	config := func(name string, port int, disabled bool) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_ip_socksify" "test" {
  name          = "%s"
  disabled      = %v
  port          = %d
  socks5_server = "192.0.2.1"
}
`, name, disabled, port)
	}
	byHand := func(name, disabled string) func() {
		return func() {
			c, close, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			defer close()
			items, err := ReadItems(&ItemId{Name, name}, "/ip/socksify", c)
			if err != nil || len(*items) != 1 {
				t.Fatalf("no service %s: %v, %v", name, items, err)
			}
			if _, err := UpdateItem(&ItemId{Id, (*items)[0][".id"]}, "/ip/socksify", MikrotikItem{"name": name + "-by-hand"}, c); err != nil {
				t.Fatal(err)
			}
			if _, err := UpdateItem(&ItemId{Id, (*items)[0][".id"]}, "/ip/socksify", MikrotikItem{"disabled": disabled}, c); err != nil {
				t.Fatal(err)
			}
		}
	}
	port := 1960
	for _, transport := range testNames {
		for _, tt := range []struct {
			name       string
			wasOff     bool
			byHand     string // disabled in the change by hand, which also has another name; none without a value
			to         string
			otherPort  bool
			off        bool
			wantAnswer bool // the port at the end
		}{
			{name: "another name", to: "lifecycle-b", wantAnswer: true},
			{name: "another name and port", to: "lifecycle-b", otherPort: true, wantAnswer: true},
			{name: "another name, turned off", to: "lifecycle-b", off: true},
			{name: "another name, turned on", wasOff: true, to: "lifecycle-b", wantAnswer: true},
			{name: "renamed by hand", byHand: "no", to: "lifecycle-a", wantAnswer: true},
			{name: "renamed by hand, another port", byHand: "no", to: "lifecycle-a", otherPort: true, wantAnswer: true},
			{name: "renamed and turned off by hand", byHand: "yes", to: "lifecycle-a", wantAnswer: true},
			{name: "renamed by hand, turned off", byHand: "no", to: "lifecycle-a", off: true},
		} {
			first := port
			last := first
			if tt.otherPort {
				last++
			}
			port += 2 // so that what one case leaves does not fail the next one
			t.Run(transport+"/"+tt.name, func(t *testing.T) {
				change := resource.TestStep{Config: config(tt.to, last, tt.off), Check: testSocksifyPorts(map[string]bool{
					strconv.Itoa(first): tt.wantAnswer && first == last, strconv.Itoa(last): tt.wantAnswer})}
				if tt.byHand != "" {
					change.PreConfig = byHand("lifecycle-a", tt.byHand)
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, transport)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy: resource.ComposeTestCheckFunc(testCheckResourceDestroy("/ip/socksify", "routeros_ip_socksify"),
						testSocksifyPorts(map[string]bool{strconv.Itoa(first): false, strconv.Itoa(last): false})),
					Steps: []resource.TestStep{
						{Config: config("lifecycle-a", first, tt.wasOff), Check: testSocksifyPorts(map[string]bool{strconv.Itoa(first): !tt.wasOff})},
						change,
					},
				})
			})
		}
	}
}

// socksifyRouter keeps what the writes set, but for the one that it refuses, and the one that does not reach it. Of one it
// takes, and the answer is lost.
type socksifyRouter struct {
	staticTestClient
	refuses, misses, loses int
}

func (c *socksifyRouter) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if err := c.staticTestClient.SendRequest(method, url, item, result); err != nil || method == crudRead {
		return err
	}
	if len(c.writes) == c.refuses {
		return errors.New("failure: refused")
	}
	if len(c.writes) == c.misses {
		return &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	}
	switch method {
	case crudCreate:
		*result.(*MikrotikItem) = MikrotikItem{".id": "*2"}
	case crudDelete:
	default:
		for k, v := range item {
			c.items[0][k] = v
		}
	}
	if len(c.writes) == c.loses {
		return io.ErrUnexpectedEOF
	}
	return nil
}

// Only a service that was on and stays on goes off for the new values, and on again, and not for its comment. For a new
// name it goes off under the old one first, after one with the new name was there for a moment. Nothing that is off is on for
// a moment. After an error the next plan shows what is missing, and it never misses a service that runs with old values.
func TestUpdateSocksifyWrites(t *testing.T) {
	staticTestSetVersion(t)
	const port, on = "1953 ", " no"
	for name, tt := range map[string]struct {
		wasOff, off, noLine bool   // noLine: the configuration does not have disabled
		name                string // the new one
		port                int64
		comment             string
		refuses, loses      int
		misses              int
		want                []string // what is new in each write, and disabled
		message, detail     string   // one that begins with "failure" is the whole message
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
		"refused with a comment, while off": {wasOff: true, off: true, port: 1953, comment: "b", refuses: 1, want: []string{port + "yes"}, message: "failure: refused",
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
		"not sent": {port: 1953, comment: "a", misses: 1, want: []string{port + "yes"}, message: "dial tcp: connection refused", plan: []string{"port"}},
		"the router gone after the first write": {port: 1953, comment: "a", misses: 2, want: []string{port + "yes", on},
			message: "has its new values and is off now", detail: "disabled = false", plan: []string{"disabled"}},
		"another name":             {name: "b", port: 1952, comment: "a", want: []string{"+b yes", "-", " yes", "b yes", on}},
		"another name and port":    {name: "b", port: 1953, comment: "a", want: []string{"+b yes", "-", " yes", "b 1953 yes", on}},
		"another name while off":   {wasOff: true, off: true, name: "b", port: 1952, comment: "a", want: []string{"+b yes", "-", "b yes"}},
		"another name, turned on":  {wasOff: true, name: "b", port: 1952, comment: "a", want: []string{"+b yes", "-", "b yes", on}},
		"another name, turned off": {off: true, name: "b", port: 1952, comment: "a", want: []string{"+b yes", "-", " yes", "b yes"}},
		"another name, first refused": {name: "b", port: 1952, comment: "b", refuses: 3, want: []string{"+b yes", "-", " yes"}, message: "failure: refused",
			plan: []string{"comment", "name"}},
		"another name, first not sent": {name: "b", port: 1952, comment: "b", misses: 3, want: []string{"+b yes", "-", " yes"}, message: "dial tcp: connection refused",
			plan: []string{"comment", "name"}},
		"another name, first answer lost": {name: "b", port: 1952, comment: "a", loses: 3, want: []string{"+b yes", "-", " yes"},
			message: "the service a still has its old values and may be off now", detail: "disabled = false", plan: []string{"disabled", "name"}},
		"another name, turned off, first answer lost": {off: true, name: "b", port: 1952, comment: "b", loses: 3, want: []string{"+b yes", "-", " yes"},
			message: "the service a still has its old values and may be off now", plan: []string{"comment", "name"}},
		"another name refused": {name: "b", port: 1952, comment: "a", refuses: 4, want: []string{"+b yes", "-", " yes", "b yes"},
			message: "the service a is off now, as it was turned off for its new name, and still has its old values", detail: "disabled = false",
			plan: []string{"disabled", "name"}},
		"another name refused, without disabled": {noLine: true, name: "b", port: 1952, comment: "a", refuses: 4, want: []string{"+b yes", "-", " yes", "b yes"},
			message: "the service a is off now", detail: "/ip/socksify/enable", plan: []string{"name"}},
		"another name, second answer lost": {name: "b", port: 1952, comment: "a", loses: 4, want: []string{"+b yes", "-", " yes", "b yes"},
			message: "the service a is off now, as it was turned off for its new name, and may have its new values", detail: "disabled = false", plan: []string{"disabled"}},
		"another name, not turned on again": {name: "b", port: 1952, comment: "a", refuses: 5, want: []string{"+b yes", "-", " yes", "b yes", on},
			message: "the service b has its new values and is off now", detail: "disabled = false", plan: []string{"disabled"}},
		"another name, last answer lost": {name: "b", port: 1952, comment: "a", loses: 5, want: []string{"+b yes", "-", " yes", "b yes", on},
			message: "the service b has its new values and may be off now", detail: "disabled = false"},
		"another name, turned on, refused": {wasOff: true, name: "b", port: 1952, comment: "b", refuses: 3, want: []string{"+b yes", "-", "b yes"},
			message: "failure: refused", plan: []string{"comment", "disabled", "name"}},
		"another name, turned on, answer lost": {wasOff: true, name: "b", port: 1952, comment: "a", loses: 3, want: []string{"+b yes", "-", "b yes"},
			message: "the service b may have its new values and be off now", detail: "disabled = false", plan: []string{"disabled"}},
		"another name, not turned on": {wasOff: true, name: "b", port: 1952, comment: "a", refuses: 4, want: []string{"+b yes", "-", "b yes", on},
			message: "the service b has its new values and is off now", detail: "disabled = false", plan: []string{"disabled"}},
		"the new name is taken":       {name: "b", port: 1952, comment: "b", refuses: 1, want: []string{"+b yes"}, message: "failure: refused", plan: []string{"comment", "name"}},
		"the second service not sent": {name: "b", port: 1952, comment: "a", misses: 1, want: []string{"+b yes"}, message: "dial tcp: connection refused", plan: []string{"name"}},
		"the answer to the add lost": {name: "b", port: 1952, comment: "a", loses: 1, want: []string{"+b yes"},
			message: "a second service with the name b, which is off, may be left", detail: "Remove it by hand", plan: []string{"name"}},
		"the second service is left": {name: "b", port: 1952, comment: "a", refuses: 2, want: []string{"+b yes", "-"},
			message: "a second service with the name b, which is off, may be left", detail: "have not changed", plan: []string{"name"}},
		"the answer to the removal of the second service lost": {name: "b", port: 1952, comment: "a", loses: 2, want: []string{"+b yes", "-"},
			message: "a second service with the name b, which is off, may be left", detail: "Remove it by hand", plan: []string{"name"}},
		"another name, turned off, refused": {off: true, name: "b", port: 1952, comment: "b", refuses: 4, want: []string{"+b yes", "-", " yes", "b yes"},
			message: "failure: refused", plan: []string{"comment", "name"}},
		"another name, turned off, second answer lost": {off: true, name: "b", port: 1952, comment: "b", loses: 4, want: []string{"+b yes", "-", " yes", "b yes"},
			message: "unexpected EOF"}, // The router has all of it.
	} {
		c := &socksifyRouter{refuses: tt.refuses, misses: tt.misses, loses: tt.loses, staticTestClient: staticTestClient{items: []MikrotikItem{
			{".id": "*1", "name": "a", "port": "1952", "disabled": fmt.Sprint(tt.wasOff)}}}}
		config := map[string]cty.Value{"name": cty.StringVal(cmp.Or(tt.name, "a")), "port": cty.NumberIntVal(tt.port), "comment": cty.StringVal(tt.comment), "disabled": cty.BoolVal(tt.off)}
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
		if (message == "") != (tt.message == "") || !strings.Contains(message, tt.message) || strings.HasPrefix(tt.message, "failure") && message != tt.message ||
			(detail == "") != (tt.detail == "") || !strings.Contains(detail, tt.detail) {
			t.Errorf("%s: the error is %q (%q), want %q (%q)", name, message, detail, tt.message, tt.detail)
		}
		var got []string
		for _, w := range c.writes {
			sent := ""
			if name := w.item["name"]; name != "a" && name != "" {
				sent = name + " "
			}
			if port := w.item["port"]; port != "1952" && port != "" {
				sent += port + " "
			}
			switch w.method {
			case crudCreate:
				sent = "+" + sent
			case crudDelete:
				sent = "-"
			}
			got = append(got, cmp.Or(sent, " ")+w.item["disabled"])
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

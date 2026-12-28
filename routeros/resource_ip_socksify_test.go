package routeros

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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

// Only a service that was on and stays on goes off and on again, and not for its name or its comment.
func TestUpdateSocksifyWrites(t *testing.T) {
	staticTestSetVersion(t)
	const port, off, on = "1953 ", " yes", " no"
	for name, tt := range map[string]struct {
		wasOff, off bool
		port        int64
		comment     string
		refuses     int
		want        []string // the port and disabled of each write
		message     string
	}{
		"another port":            {port: 1953, comment: "a", want: []string{port + "no", off, on}},
		"another comment":         {port: 1952, comment: "b", want: []string{" no"}},
		"another port while off":  {wasOff: true, off: true, port: 1953, comment: "a", want: []string{port + "yes"}},
		"another port, turned on": {wasOff: true, port: 1953, comment: "a", want: []string{port + "no"}},
		"turned off":              {off: true, port: 1953, comment: "a", want: []string{port + "yes"}},
		"refused":                 {port: 1953, comment: "a", refuses: 1, want: []string{port + "no"}, message: "failure: refused"},
		"not turned on again": {port: 1953, comment: "a", refuses: 3, want: []string{port + "no", off, on},
			message: "the service has its new values, and turning it off and on for them ended with an error"},
	} {
		c := &refusingClient{staticTestClient: staticTestClient{items: []MikrotikItem{{".id": "*1"}}},
			refuses: func(n int, _ MikrotikItem) bool { return n == tt.refuses }}
		_, diags := staticTestApplyTo(t, ResourceIpSocksify(), &sdkterraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1",
			"name": "a", "port": "1952", "comment": "a", "disabled": fmt.Sprint(tt.wasOff)}},
			map[string]cty.Value{"name": cty.StringVal("a"), "port": cty.NumberIntVal(tt.port), "comment": cty.StringVal(tt.comment), "disabled": cty.BoolVal(tt.off)}, c)
		message := ""
		if diags.HasError() {
			message = diags[0].Summary
		}
		if (message == "") != (tt.message == "") || !strings.Contains(message, tt.message) {
			t.Errorf("%s: the error is %q, want %q", name, message, tt.message)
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
	}
}

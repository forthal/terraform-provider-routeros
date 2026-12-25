package routeros

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// These tests measure and are not for main: they always fail, so that the job
// log has their tables.

// blackhole=true finds a blackhole route, but not next to
// distance=45. A line has the words of a query, and the routes it finds. The
// route "hand" has blackhole=yes and "empty" has blackhole= when it is made.
func TestAccDatasourceFlagsMeasure_conditions(t *testing.T) {
	clients := measureClients(t)
	const path = "/ip/route"
	for i, route := range []MikrotikItem{
		{"comment": "hand", "blackhole": "yes"}, {"comment": "empty", "blackhole": ""}, {"comment": "plain"},
	} {
		route["dst-address"] = fmt.Sprintf("192.0.2.%d/28", 128+16*i)
		route["gateway"], route["distance"] = "192.0.2.1", "45"
		res, err := CreateItem(context.Background(), route, path, clients[testNames[0]])
		if err != nil {
			t.Errorf("SETUP %v: %v", route, err)
			continue
		}
		defer func() {
			if err := DeleteItem(&ItemId{Id, res.GetID(Id)}, path, clients[testNames[0]]); err != nil {
				t.Errorf("SETUP remove %v: %v", route, err)
			}
		}()
	}

	table := []string{"/ip/route on RouterOS " + RouterOSVersion}
	for _, words := range [][]string{
		{"blackhole=true"},
		{"blackhole=true", "#!"},
		{"blackhole=true", "#!", "#!"},
		{"distance=45"},
		// What the provider sends at dba8c8a4, in both orders.
		{"distance=45", "blackhole=true"},
		{"blackhole=true", "distance=45"},
		{"distance=45", "blackhole=true", "#!"},
		// Ways out.
		{"distance=45", "blackhole=true", "#!", "#!"},
		{"blackhole=true", "#!", "#!", "distance=45"},
		{"distance=45", "blackhole=true", "#!!"},
		{"distance=45", "blackhole=true", "#&"},
		{"distance=45", "blackhole=true", "blackhole=true", "#|"},
		{"distance=45", "blackhole"},
		{"distance=45", "blackhole="},
		{"distance=45", "-blackhole", "#!"},
		// Two flags with a value, for comparison, once and twice negated.
		{"distance=45", "static=true"},
		{"distance=45", "static=true", "#!", "#!"},
		{"distance=45", "active=true"},
		{"distance=45", "active=true", "#!", "#!"},
	} {
		var found []string
		for _, transport := range testNames {
			items, err := PrintItems(path, words, nil, clients[transport])
			names := []string{}
			for _, item := range items {
				// Other routes of the router are of no interest.
				if item["comment"] != "" {
					names = append(names, item["comment"])
				}
			}
			slices.Sort(names)
			text := "[" + strings.Join(names, ",") + "]"
			if err != nil {
				text = fmt.Sprintf("ERROR(%.80s)", err)
			}
			found = append(found, transport+" "+text)
		}
		table = append(table, fmt.Sprintf("%-46s %s", strings.Join(words, " "), strings.Join(found, "  ")))
	}
	t.Error(strings.Join(table, "\n"))
}

// measureClients returns a client for each transport.
func measureClients(t *testing.T) map[string]Client {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router (TF_ACC)")
	}
	testAccPreCheck(t)
	clients := map[string]Client{}
	for _, transport := range testNames {
		testSetTransportEnv(t, transport)
		c, done, err := testRouterClient()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(done)
		clients[transport] = c
	}
	return clients
}

// What RouterOS reports for a flag whose default may be yes, by the value it is
// made with, and which queries find it.
func TestAccDatasourceFlagsMeasure_defaults(t *testing.T) {
	clients := measureClients(t)
	c := clients[testNames[0]]
	table := []string{"flags on RouterOS " + RouterOSVersion}
	const bridge, filter = "/interface/bridge/filter", "/ip/firewall/filter"
	for _, tt := range []struct {
		path, field string
		args        MikrotikItem
	}{
		{bridge, "passthrough", MikrotikItem{"chain": "forward", "action": "mark-packet", "new-packet-mark": "t045"}},
		{bridge, "passthrough", MikrotikItem{"chain": "forward", "action": "set-priority", "new-priority": "3"}},
		{bridge, "passthrough", MikrotikItem{"chain": "forward", "action": "accept"}},
		{filter, "hw-offload", MikrotikItem{"chain": "t045", "action": "fasttrack-connection"}},
		{filter, "hw-offload", MikrotikItem{"chain": "t045", "action": "accept"}},
		{"/ip/dhcp-server/lease", "allow-dual-stack-queue", MikrotikItem{"address": "192.0.2.130", "mac-address": "02:00:00:00:45:01"}},
	} {
		for _, value := range []string{"", "yes", "no"} {
			args := MikrotikItem{"disabled": "yes"}
			for k, v := range tt.args {
				args[k] = v
			}
			if value != "" {
				args[tt.field] = value
			}
			line := fmt.Sprintf("%s %s made with %q: ", args["action"], tt.field, value)
			res, err := CreateItem(context.Background(), args, tt.path, c)
			if err != nil {
				table = append(table, line+fmt.Sprintf("refused, %.120s", err))
				continue
			}
			id := res.GetID(Id)
			raw, err := PrintItems(tt.path, []string{".id=" + id}, nil, c)
			if err != nil || len(raw) != 1 {
				line += fmt.Sprintf("read %v, %v", raw, err)
			} else if v, ok := raw[0][tt.field]; ok {
				line += fmt.Sprintf("reported %q", v)
			} else {
				line += "absent"
			}
			// Next to the id, as another condition.
			line += " | found by"
			for _, words := range [][]string{{"=true"}, {"=true", "#!"}, {"=false"}, {"=false", "#!"}} {
				query := append([]string{".id=" + id, tt.field + words[0]}, words[1:]...)
				for _, transport := range testNames {
					if items, err := PrintItems(tt.path, query, nil, clients[transport]); err != nil {
						line += fmt.Sprintf(" ERROR(%.60s)", err)
					} else if len(items) > 0 {
						line += " " + transport + ":" + strings.Join(words, "")
					}
				}
			}
			table = append(table, line)
			if err := DeleteItem(&ItemId{Id, id}, tt.path, c); err != nil {
				t.Errorf("SETUP remove %s: %v", id, err)
			}
		}
	}
	t.Error(strings.Join(table, "\n"))
}

// Whether a login that may only read can send a query, over REST a POST.
func TestAccDatasourceFlagsMeasure_readOnly(t *testing.T) {
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			c := measureClients(t)[transport]
			testSetTransportEnv(t, transport)
			low := testUserWithoutSensitive(t, c, "read,api,rest-api")
			var table []string
			line := func(what string, n int, err error) {
				table = append(table, fmt.Sprintf("%s on RouterOS %s: %s: %d items, error %.200v", transport, RouterOSVersion, what, n, err))
			}
			items, err := ReadItemsFiltered([]string{"dynamic=false"}, "/ip/service", low)
			line("GET dynamic=false", len(*items), err)
			found, err := PrintItems("/ip/service", []string{"dynamic=false"}, nil, low)
			line("POST dynamic=false", len(found), err)
			found, err = PrintItems("/ip/service", []string{"dynamic=true", "#!"}, nil, low)
			line("POST dynamic=true #!", len(found), err)
			t.Error(strings.Join(table, "\n"))
		})
	}
}

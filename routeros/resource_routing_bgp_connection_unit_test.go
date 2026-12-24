package routeros

import (
	"maps"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// Left out, the AS number is the one RouterOS takes from the template or the
// instance. An update must not write it into the connection, which would keep it then.
func TestBgpConnectionAsLeftOut(t *testing.T) {
	const connection = "routeros_routing_bgp_connection"
	staticTestSetVersion(t)
	base := map[string]string{"name": "c", "instance": "one", "comment": "a"}
	with := func(values ...string) map[string]string {
		m := maps.Clone(base)
		for i := 0; i < len(values); i += 2 {
			m[values[i]] = values[i+1]
		}
		return m
	}
	for _, c := range []struct {
		name          string
		prior, config map[string]string // no prior: a new connection
		router        string            // the number after the apply
		planned, sent string            // planned: testUnknown before the apply, sent: "-" for nothing
	}{
		{"new, left out", nil, base, "65001", testUnknown, "-"},
		{"new, configured", nil, with("as", "65002"), "65002", "65002", "65002"},
		{"another attribute", with("id", "*1", "as", "65001"), with("comment", "b"), "65001", "65001", "-"},
		{"another instance", with("id", "*1", "as", "65001"), with("instance", "two"), "65003", testUnknown, "-"},
		{"another template", with("id", "*1", "as", "65001", "templates", "t1"), with("templates", "t2"), "65003", testUnknown, "-"},
		{"a first template", with("id", "*1", "as", "65001"), with("templates", "t1"), "65003", testUnknown, "-"},
		{"another instance and template", with("id", "*1", "as", "65001", "templates", "t1"),
			with("instance", "two", "templates", "t2"), "65003", testUnknown, "-"},
		{"another template, configured", with("id", "*1", "as", "65001", "templates", "t1"),
			with("templates", "t2", "as", "65001"), "65001", "65001", "65001"},
		{"another instance, configured", with("id", "*1", "as", "65001"), with("instance", "two", "as", "65001"),
			"65001", "65001", "65001"},
		{"removed from the configuration", with("id", "*1", "as", "65001"), base, "65001", "65001", "-"},
		{"another number", with("id", "*1", "as", "65001"), with("as", "65002"), "65002", "65002", "65002"},
	} {
		t.Run(c.name, func(t *testing.T) {
			client := &queueTypeTestClient{item: MikrotikItem{".id": "*1", "name": "c", "as": c.router,
				"instance": c.config["instance"], "comment": c.config["comment"]}}
			plan := testPlan(t, connection, c.prior, c.config, client)
			planned := testPlanned(t, connection, plan)["as"]
			if want := c.planned; want == testUnknown && planned.IsKnown() ||
				want != testUnknown && !planned.RawEquals(cty.StringVal(want)) {
				t.Errorf("as = %#v in the plan, want %s", planned, want)
			}
			sent, after, diags := testApplyPlan(t, connection, c.prior, c.config, plan, client)
			if len(diags) > 0 {
				t.Fatal(diags)
			}
			if got, ok := sent["as"]; ok != (c.sent != "-") || ok && got != c.sent {
				t.Errorf("sent as %q (%v), want %s", got, ok, c.sent)
			}
			if got := after["as"]; !got.RawEquals(cty.StringVal(c.router)) {
				t.Errorf("as = %#v in the state, want %s", got, c.router)
			}
		})
	}
}

// bgpApiTestClient is a router over the API, which answers an update with
// nothing.
type bgpApiTestClient struct{ queueTypeTestClient }

func (c *bgpApiTestClient) GetTransport() TransportType { return TransportAPI }
func (c *bgpApiTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudUpdate {
		result = nil
	}
	return c.queueTypeTestClient.SendRequest(method, url, item, result)
}

// The state has the number of another instance after the update, over the API,
// too. Other resources can refer to it.
func TestBgpConnectionAsReadAfterUpdate(t *testing.T) {
	staticTestSetVersion(t)
	for _, comment := range []string{"a", "b"} { // the instance alone, and with another attribute
		r := ResourceRoutingBgpConnection()
		client := &bgpApiTestClient{queueTypeTestClient{item: MikrotikItem{".id": "*1", "name": "c", "as": "65003",
			"instance": "two", "comment": comment}}}
		values := map[string]cty.Value{"name": cty.StringVal("c"), "instance": cty.StringVal("two"), "comment": cty.StringVal(comment)}
		state := &terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1", "name": "c", "as": "65001",
			"instance": "one", "comment": "a"}}
		diff, err := staticTestDiff(r, state, values)
		if err != nil || diff == nil {
			t.Fatalf("diff %v, error %v", diff, err)
		}
		diff.RawConfig = staticTestConfig(r, values)
		after, diags := r.Apply(t.Context(), state, diff, client)
		if diags.HasError() {
			t.Fatal(diags)
		}
		if got := after.Attributes["as"]; got != "65003" {
			t.Errorf("as = %q in the state, want 65003", got)
		}
	}
}

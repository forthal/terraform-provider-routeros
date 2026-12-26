package routeros

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var icmpMenus = []string{"filter", "mangle", "nat", "raw"}

// icmpAnswer puts what a router answered into the log of the job, also when the test passes: the
// summary of testenv shows the last line of a skipped subtest. The other subtest is for its count.
func icmpAnswer(t *testing.T, format string, args ...any) {
	t.Helper()
	answer := strings.Join(strings.Fields(fmt.Sprintf(format, args...)), " ") // one line
	t.Run("asked", func(*testing.T) {})
	t.Run("answer", func(t *testing.T) { t.Skip("not skipped, this is the answer: " + answer) })
}

func icmpRequire(t *testing.T) {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
}

// What icmp-options of a rule shows after a write, for each menu and in one line: on a new rule, and on one that
// had a code. A type without a code stays as it is on a new rule, so another answer there is an error. Over a code it
// takes that code, also after an unset (all on 7.24.8, 7.25.3 and 7.26rc4): see icmpType.
func TestAccIcmpOptionsQuestions(t *testing.T) {
	icmpRequire(t)
	for _, family := range []struct{ ip, protocol, kind string }{{"ip", "icmp", "3"}, {"ipv6", "icmpv6", "1"}} {
		// Each is a rule of its own: the values are written one after the other, "" is an unset.
		a := family.kind
		cases := [][]string{
			{a}, {"0"}, {"128"}, {"!8"}, {a + ":0"}, {a + ":1"}, {a + ":0-255"}, {"!" + a + ":0-255"},
			{a + ":1", a}, {a + ":1", "0"}, {a + ":1", "!" + a}, {a + ":1", "", a}, {a + ":1-2", a}, {a + ":0-255", a},
			{a + ":1", a + ":0-255"}, {a, a + ":1", a}, {a, "0"},
		}
		for _, menu := range icmpMenus {
			t.Run(family.ip+" "+menu, func(t *testing.T) {
				testWithClients(t, func(t *testing.T, c Client) {
					path := "/" + family.ip + "/firewall/" + menu
					var answers []string
					for _, values := range cases {
						answers = append(answers, icmpWritten(t, c, path, family.protocol, values))
					}
					icmpAnswer(t, "%s: %s", path, strings.Join(answers, "; "))
				})
			})
		}
	}
}

// icmpWritten adds a rule with the first value, writes the others over it, and says what the rule shows each time.
func icmpWritten(t *testing.T, c Client, path, protocol string, values []string) string {
	t.Helper()
	id, out := "", ""
	defer func() {
		if id == "" {
			return
		}
		if err := DeleteItem(&ItemId{Id, id}, path, c); err != nil {
			t.Errorf("removing the rule %s of %s: %v", id, path, err)
		}
	}()
	for i, v := range values {
		var err error
		if i == 0 {
			var res MikrotikItem
			res, err = CreateItem(t.Context(), MikrotikItem{"chain": "t068-icmp", "action": "accept", "disabled": "yes",
				"protocol": protocol, "icmp-options": v}, path, c)
			if err == nil {
				id = res.GetID(Id)
			}
		} else {
			url, item := path, MikrotikItem{".id": id, "icmp-options": v}
			if v == "" {
				item = MikrotikItem{".id": id, "!icmp-options": ""}
			}
			if c.GetTransport() == TransportREST {
				url += "/set"
			}
			err = c.SendRequest(crudPost, &URL{Path: url}, item, nil)
		}
		written := cmp.Or(v, "unset")
		if i > 0 {
			out += ", then "
		}
		if err != nil {
			out += fmt.Sprintf("%s is refused (%s)", written, strings.Join(strings.Fields(err.Error()), " "))
			if id == "" {
				return out
			}
			continue
		}
		items, err := ReadItemsFiltered([]string{".id=" + id}, path, c)
		if err != nil || len(*items) != 1 {
			t.Fatalf("%s: reading the rule %s: %v", path, id, err)
		}
		shown := cmp.Or((*items)[0]["icmp-options"], "nothing")
		out += written + "=" + shown
		if i == 0 && !strings.Contains(v, ":") && shown != v {
			t.Errorf("%s: a new rule with icmp-options=%s shows %s: RouterOS adds a part, and the rule does something else than it says", path, v, shown)
		}
	}
	return out
}

// What a type without a code matches, which the manual does not say: the counters of rules that do nothing tell. A UDP
// packet to the router itself is refused with a code that is not 0, by a rule of the test. A ping has the code 0. The
// plan takes 3 and 3:0-255 for the same, and also !3 and !3:0-255, so they have to count the same packets, as they do
// on 7.24.8, 7.25.3 and 7.26rc4. The commands are sent over REST, as the API client of the provider has none for them.
func TestAccIcmpTypeWithoutCodeMatches(t *testing.T) {
	icmpRequire(t)
	testSetTransportEnv(t, "REST")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	for _, family := range []struct{ ip, protocol, address, refused, code, ping string }{
		{"ip", "icmp", "127.0.0.1", "3", "13", "8"},
		{"ipv6", "icmpv6", "::1", "1", "1", "128"},
	} {
		t.Run(family.ip, func(t *testing.T) {
			path := "/" + family.ip + "/firewall/filter"
			add := func(item MikrotikItem) {
				t.Helper()
				item["chain"], item["comment"] = "input", "t068-icmp"
				res, err := CreateItem(t.Context(), item, path, c)
				if err != nil {
					t.Fatalf("%s: adding %v: %v", path, item, err)
				}
				id := res.GetID(Id)
				t.Cleanup(func() {
					if err := DeleteItem(&ItemId{Id, id}, path, c); err != nil {
						t.Errorf("removing the rule %s of %s: %v", id, path, err)
					}
				})
			}
			refused, ping := family.refused, family.ping
			options := []string{
				refused + ":" + family.code, refused, refused + ":0", refused + ":0-255", "!" + refused, "!" + refused + ":0-255",
				ping + ":0", ping, ping + ":1", ping + ":0-255", "!" + ping, "!" + ping + ":0-255",
			}
			for _, v := range options {
				add(MikrotikItem{"action": "passthrough", "protocol": family.protocol, "src-address": family.address, "icmp-options": v})
			}
			add(MikrotikItem{"action": "reject", "reject-with": "icmp-admin-prohibited", "protocol": "udp", "dst-address": family.address, "dst-port": "53"})

			errResolve := c.SendRequest(crudPost, &URL{Path: "/resolve"}, MikrotikItem{"domain-name": "t068.invalid", "server": family.address}, nil)
			errPing := c.SendRequest(crudPost, &URL{Path: "/ping"}, MikrotikItem{"address": family.address, "count": "2"}, nil)
			items, err := ReadItemsFiltered([]string{"comment=t068-icmp"}, path, c) // all at once: they count on
			if err != nil {
				t.Fatalf("%s: reading the rules: %v", path, err)
			}
			packets := map[string]string{}
			for _, item := range *items {
				packets[item["icmp-options"]] = item["packets"]
			}
			var counts []string
			for _, v := range options {
				counts = append(counts, v+" "+cmp.Or(packets[v], "no counter"))
			}
			icmpAnswer(t, "%s: packets by icmp-options, after a refused packet (%s:%s; resolve: %v) and a ping (%s:0; %v): %s", path,
				refused, family.code, errResolve, ping, errPing, strings.Join(counts, ", "))
			for _, sent := range []string{options[0], ping + ":0"} {
				if n := packets[sent]; n == "" || n == "0" { // A rule of the router in front of these can take the packets.
					t.Skipf("%s: no packet with %s was counted, so nothing tells what matches it", path, sent)
				}
			}
			for _, v := range []string{refused, "!" + refused, ping, "!" + ping} {
				if every := v + ":0-255"; packets[v] == "0" || packets[v] != packets[every] {
					t.Errorf("%s: %s counted %q packets, and %s %q: the plan takes the two for the same", path, v, packets[v], every, packets[every])
				}
			}
			if n := packets[refused+":0"]; n != "0" {
				t.Errorf("%s: %s:0 counted %q packets of the code %s", path, refused, n, family.code)
			}
		})
	}
}

// A type without a code over one with a code, through Terraform and in all eight menus: the rule then has every code,
// and resource.Test checks that the plan after each step is empty. A new rule gets the type as it is.
func TestAccIcmpOptionsWithoutCode(t *testing.T) {
	steps := []struct{ options, shown string }{ // %s is a type
		{"%s", "%s"}, {"%s:1", "%s:1"}, {"%s", "%s:0-255"}, {"%s:1", "%s:1"}, {"0", "0:0-255"}, {"%s:1", "%s:1"}, {"!%s", "!%s:0-255"},
		{"%s:1", "%s:1"}, {"", ""}, {"%s", "%s:0-255"}, {"%s:0", "%s:0"}, {"%s", "%s:0-255"},
	}
	kind := func(name, s string) string {
		if strings.HasPrefix(name, "routeros_ipv6_") {
			return strings.ReplaceAll(s, "%s", "1")
		}
		return strings.ReplaceAll(s, "%s", "3")
	}
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			var tests []resource.TestStep
			for i, step := range steps {
				config := providerConfig
				var checks []func(*terraform.State) error
				for _, name := range icmpResources() {
					protocol, options := "icmp", ""
					if strings.HasPrefix(name, "routeros_ipv6_") {
						protocol = "icmpv6"
					}
					if step.options != "" {
						options = fmt.Sprintf("  icmp_options = %q\n", kind(name, step.options))
					}
					config += fmt.Sprintf(`
resource %q "test" {
  chain    = "t068-icmp"
  action   = "accept"
  disabled = true
  protocol = %q
%s}
`, name, protocol, options)
					path := testAccProvider.ResourcesMap[name].Schema[MetaResourcePath].Default.(string)
					checks = append(checks, func(s *terraform.State) error {
						var item MikrotikItem
						if err := testCheckResourceExists(name+".test", path, &item)(s); err != nil {
							return err
						}
						if got, want := item["icmp-options"], kind(name, step.shown); got != want {
							return fmt.Errorf("%s, step %d: %q in the configuration, and RouterOS has %q, want %q", path, i+1, kind(name, step.options), got, want)
						}
						return nil
					})
				}
				tests = append(tests, resource.TestStep{Config: config, Check: func(s *terraform.State) error { // all of the menus
					var errs []error
					for _, check := range checks {
						errs = append(errs, check(s))
					}
					return errors.Join(errs...)
				}})
			}
			var destroyed []resource.TestCheckFunc
			for _, name := range icmpResources() {
				destroyed = append(destroyed, testCheckResourceDestroy(testAccProvider.ResourcesMap[name].Schema[MetaResourcePath].Default.(string), name))
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, transport)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             resource.ComposeTestCheckFunc(destroyed...),
				Steps:                    tests,
			})
		})
	}
}

// A type without a code is every code. With one code, or with a part of them, it is another rule: the plan shows the
// change. TestAccIcmpTypeWithoutCodeMatches has the packets that tell.
func TestIcmpOptionsPlan(t *testing.T) {
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	value := func(s string) cty.Value {
		if s == "" {
			return cty.NullVal(cty.String)
		}
		return cty.StringVal(s)
	}
	for _, name := range icmpResources() {
		ty := provider.ResourcesMap[name].CoreConfigSchema().ImpliedType()
		for _, tt := range []struct {
			router, config string
			change         bool
		}{
			{"3", "3", false}, {"3:0-255", "3", false}, {"3", "3:0-255", false}, {"!3:0-255", "!3", false}, {"!3", "!3:0-255", false}, {"0:0-255", "0", false},
			{"3", "3:0", true}, {"3:0", "3", true}, {"0:0", "0", true}, {"!8:0", "!8", true}, {"!8", "!8:0", true},
			{"3:1", "3", true}, {"3", "3:1", true}, {"!3:1", "!3", true}, {"0:1", "0", true},
			{"3:0-254", "3", true}, {"3:1-255", "3", true}, {"3", "3:1-2", true},
			{"3:0-255", "!3", true}, {"!3:0-255", "3", true}, {"3", "!3", true}, {"3:0-255", "4", true}, {"13:0-255", "3", true},
			{"3", "", true}, {"3:0-255", "", true}, {"", "3", true},
		} {
			state := nullAttributes(ty)
			state["id"], state["icmp_options"] = cty.StringVal("*1"), value(tt.router)
			got, want := planAttribute(t, server, name, ty, cty.ObjectVal(state), "icmp_options", value(tt.config)), value(tt.router)
			if tt.change {
				want = value(tt.config)
			}
			if !got.RawEquals(want) {
				t.Errorf("%s: %q on the router, %q in the configuration: planned %#v, want %#v", name, tt.router, tt.config, got, want)
			}
		}
	}
}

func icmpResources() (names []string) {
	for _, ip := range []string{"ip", "ipv6"} {
		for _, menu := range icmpMenus {
			names = append(names, "routeros_"+ip+"_firewall_"+menu)
		}
	}
	return names
}

// A new rule gets the type as it is in the configuration, and an update every code of it, also over a type without one:
// the rule can have had a code before.
func TestIcmpOptionsSent(t *testing.T) {
	for _, name := range icmpResources() {
		for _, tt := range []struct{ router, config, created, updated string }{
			{"3:1", "3", "3", "3:0-255"}, {"3:1", "0", "0", "0:0-255"}, {"3:1", "!3", "!3", "!3:0-255"}, {"", "3", "3", "3:0-255"}, {"4", "3", "3", "3:0-255"},
			{"3:1", "3:0", "3:0", "3:0"}, {"3", "3:1-2", "3:1-2", "3:1-2"}, {"3:1", "3:0-255", "3:0-255", "3:0-255"},
		} {
			config := map[string]string{"chain": "c", "action": "accept", "protocol": "icmp", "icmp_options": tt.config}
			state := maps.Clone(config)
			state["id"], state["icmp_options"] = "*1", tt.router
			if tt.router == "" {
				delete(state, "icmp_options")
			}
			for what, prior := range map[string]map[string]string{"create": nil, "update": state} {
				want := map[string]string{"create": tt.created, "update": tt.updated}[what]
				router := MikrotikItem{".id": "*1", "chain": "c", "action": "accept", "protocol": "icmp", "icmp-options": want}
				if sent, _ := testApplySent(t, name, prior, config, &queueTypeTestClient{item: router}); sent["icmp-options"] != want {
					t.Errorf("%s: %s of a rule with %q to %q: sent %q, want %q", name, what, tt.router, tt.config, sent["icmp-options"], want)
				}
			}
		}
		// Taken out of the configuration, it is unset.
		config := map[string]string{"chain": "c", "action": "accept", "protocol": "icmp"}
		state := maps.Clone(config)
		state["id"], state["icmp_options"] = "*1", "3:0-255"
		sent, _ := testApplySent(t, name, state, config, &queueTypeTestClient{item: MikrotikItem{".id": "*1", "chain": "c", "action": "accept", "protocol": "icmp"}})
		if v, ok := sent["!icmp-options"]; !ok || v != "" || sent["icmp-options"] != "" {
			t.Errorf("%s: icmp_options taken out: sent %v, want an unset", name, sent)
		}
	}
}

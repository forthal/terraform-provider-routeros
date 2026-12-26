package routeros

import (
	"cmp"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
// had a code. A type without a code stays as it is on a new rule (7.24.8, 7.25.3 and 7.26rc4), so another answer
// there is an error. The probe saw 0 written over 128:0 become 0:0, in the raw rules of IPv6.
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
// commands are sent over REST, as the API client of the provider has none for them.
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
			add := func(item MikrotikItem) string {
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
				return id
			}
			options := []string{
				family.refused + ":" + family.code, family.refused, family.refused + ":0", family.refused + ":0-255", "!" + family.refused,
				family.ping + ":0", family.ping, family.ping + ":1", "!" + family.ping,
			}
			var ids []string
			for _, v := range options {
				ids = append(ids, add(MikrotikItem{"action": "passthrough", "protocol": family.protocol, "src-address": family.address, "icmp-options": v}))
			}
			add(MikrotikItem{"action": "reject", "reject-with": "icmp-admin-prohibited", "protocol": "udp", "dst-address": family.address, "dst-port": "53"})

			errResolve := c.SendRequest(crudPost, &URL{Path: "/resolve"}, MikrotikItem{"domain-name": "t068.invalid", "server": family.address}, nil)
			errPing := c.SendRequest(crudPost, &URL{Path: "/ping"}, MikrotikItem{"address": family.address, "count": "2"}, nil)
			var counts []string
			for i, id := range ids {
				items, err := ReadItemsFiltered([]string{".id=" + id}, path, c)
				if err != nil || len(*items) != 1 {
					t.Fatalf("%s: reading the rule %s: %v", path, id, err)
				}
				counts = append(counts, options[i]+" "+cmp.Or((*items)[0]["packets"], "no counter"))
			}
			icmpAnswer(t, "%s: packets by icmp-options, after a refused packet (%s:%s; resolve: %v) and a ping (%s:0; %v): %s", path,
				family.refused, family.code, errResolve, family.ping, errPing, strings.Join(counts, ", "))
		})
	}
}

// A type without a code and the same type with one are two values: the plan shows the change, whatever RouterOS makes
// of the rule.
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
	for _, ip := range []string{"ip", "ipv6"} {
		for _, menu := range icmpMenus {
			name := "routeros_" + ip + "_firewall_" + menu
			ty := provider.ResourcesMap[name].CoreConfigSchema().ImpliedType()
			for _, tt := range [][2]string{{"3", "3:0"}, {"3:0", "3"}, {"0:0", "0"}, {"!8:0", "!8"}, {"3:0-255", "3"}, {"3", "3:0-255"}, {"3:1", "3"}, {"3", ""}, {"3", "3"}} {
				router, config := tt[0], tt[1]
				state := nullAttributes(ty)
				state["id"], state["icmp_options"] = cty.StringVal("*1"), value(router)
				got := planAttribute(t, server, name, ty, cty.ObjectVal(state), "icmp_options", value(config))
				if want := value(config); !got.RawEquals(want) {
					t.Errorf("%s: %q on the router, %q in the configuration: planned %#v, want %#v", name, router, config, got, want)
				}
			}
		}
	}
}

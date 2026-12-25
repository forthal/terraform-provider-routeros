package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestGetRestURL(t *testing.T) {
	for _, tt := range []struct {
		query []string
		want  string
	}{
		{nil, "/interface"},
		{[]string{"?.id=*1A"}, "/interface?.id=%2A1A"},
		{[]string{"?name=a b"}, "/interface?name=a%20b"},
		{[]string{"name=b#2.txt"}, "/interface?name=b%232.txt"},
		{[]string{"name=R&D", "dynamic=false"}, "/interface?name=R%26D&dynamic=false"},
		{[]string{"name=a+b%41"}, "/interface?name=a%2Bb%2541"},
		{[]string{"name=a=b?c"}, "/interface?name=a%3Db%3Fc"},
		{[]string{"connection-state=established,related"}, "/interface?connection-state=established%2Crelated"},
		{[]string{"name=ż"}, "/interface?name=%C5%BC"},
		{[]string{"comment="}, "/interface?comment="},
	} {
		if got := (&URL{Path: "/interface", Query: tt.query}).GetRestURL(); got != tt.want {
			t.Errorf("%q: got %s, want %s", tt.query, got, tt.want)
		}
	}
}

// testRestQueryServer answers GET requests with the items the URL query finds,
// read as RouterOS reads it: %XX is decoded in values only, + is a plus, and a
// bare comma separates alternatives.
func testRestQueryServer(t *testing.T, items []MikrotikItem) *RestClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := []MikrotikItem{}
		for _, item := range items {
			match := true
			for _, word := range strings.Split(r.URL.RawQuery, "&") {
				key, value, _ := strings.Cut(word, "=")
				match = match && slices.ContainsFunc(strings.Split(value, ","), func(v string) bool {
					v, err := url.PathUnescape(v)
					got, ok := item[key]
					return err == nil && ok && got == v
				})
			}
			if match {
				res = append(res, item)
			}
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	t.Cleanup(srv.Close)
	return &RestClient{ctx: context.Background(), HostURL: srv.URL, Transport: TransportREST, Client: srv.Client()}
}

// Every name with a special character has a neighbour that a query cut or
// decoded at that character finds instead.
var testRestQueryNames = []string{
	"esc", "escA", "esc 2", "esc+2", "esc#2", "esc&R", "esc&name=esc", "esc%2", "esc%41", "esc%202",
	"esc,escA", "esc/2", "esc*1A", "*1A", "esc=2", "esc?2", "esc;2", "esc:2", "esc@2", "esc$2", "esc[2]",
	`esc"2`, `esc\2`, "#esc", "&esc", "?esc", "!esc", " esc", "esc ", "escżółć", "esc€", "esc😀",
}

func TestReadItemsREST(t *testing.T) {
	var items []MikrotikItem
	for i, name := range testRestQueryNames {
		items = append(items, MikrotikItem{".id": fmt.Sprintf("*%X", i+1), "name": name, "dynamic": "false"})
	}
	c := testRestQueryServer(t, items)
	s := ResourceInterfaceList().Schema

	for _, item := range items {
		id, name := item[".id"], item["name"]
		check := func(how string, res *[]MikrotikItem, err error) {
			t.Helper()
			if err != nil || len(*res) != 1 || (*res)[0][".id"] != id {
				t.Errorf("%s of %q: got %v, %v, want %s", how, name, res, err, id)
			}
		}

		res, err := ReadItems(&ItemId{Name, name}, "/interface/list", c)
		check("ReadItems by name", res, err)
		res, err = ReadItems(&ItemId{Id, id}, "/interface/list", c)
		check("ReadItems by id", res, err)
		res, err = ReadItemsFiltered([]string{"name=" + name, "dynamic=false"}, "/interface/list", c)
		check("ReadItemsFiltered", res, err)
		res, err = ReadItemsFiltered(buildReadFilter(map[string]any{"name": name, "dynamic": false}), "/interface/list", c)
		check("data source filter", res, err)

		// /ip/service has its own lookup; it must not escape the value again.
		service, err := findIpService("name", name, c)
		if err != nil || service[".id"] != id {
			t.Errorf("findIpService of %q: got %v, %v, want %s", name, service, err, id)
		}

		importIds := []string{"name=" + name}
		if name[0] != '*' && !strings.Contains(name, "=") {
			// Without the field, the import reads the others as an id and as field=value.
			importIds = append(importIds, name)
		}
		for _, importId := range importIds {
			d := ResourceInterfaceList().Data(nil)
			d.SetId(importId)
			if _, err := ImportStateCustomContext(s)(context.Background(), d, c); err != nil || d.Id() != id {
				t.Errorf("import of %q: got %s, %v, want %s", importId, d.Id(), err, id)
			}
		}
	}
}

// An item with another id, name or comment (or none) than the one asked for is an error;
// other fields RouterOS may show in another form.
func TestReadItemsRejectsOtherItem(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/ip/dns" {
			// The settings of a menu: RouterOS ignores the query, and they have no id or name.
			_, _ = w.Write([]byte(`{"servers":"192.0.2.1"}`))
			return
		}
		if r.URL.Path == "/rest/no/comment" {
			_, _ = w.Write([]byte(`[{".id":"*1","name":"b"}]`))
			return
		}
		_, _ = w.Write([]byte(`[{".id":"*1","name":"b","comment":"c","ageing-time":"1m30s"}]`))
	}))
	defer srv.Close()
	c := &RestClient{ctx: context.Background(), HostURL: srv.URL, Transport: TransportREST, Client: srv.Client()}

	for _, tt := range []struct {
		filter string
		ok     bool
	}{
		{"name=b", true}, {"name=b#2.txt", false}, {".id=*1", true}, {".id=*1A", false},
		{"comment=c", true}, {"comment=c&d", false}, {"ageing-time=90s", true}, {"not-shown=x", true},
	} {
		res, err := ReadItemsFiltered([]string{tt.filter}, "/interface/bridge", c)
		if (err == nil) != tt.ok || (len(*res) == 1) != tt.ok {
			t.Errorf("ReadItemsFiltered %s: got %v, %v, want ok %v", tt.filter, *res, err, tt.ok)
		}
	}
	for filter, ok := range map[string]bool{"comment=c": false, "comment=": true, "name=b": true} {
		res, err := ReadItemsFiltered([]string{filter}, "/no/comment", c)
		if (err == nil) != ok || (len(*res) == 1) != ok {
			t.Errorf("item without a comment, %s: got %v, %v, want ok %v", filter, *res, err, ok)
		}
	}
	if res, err := ReadItems(&ItemId{Name, "ip.dns"}, "/ip/dns", c); err != nil || len(*res) != 1 {
		t.Errorf("settings of a menu: got %v, %v, want them", *res, err)
	}
	for id, ok := range map[ItemId]bool{
		{Name, "b"}: true, {Name, "b#2.txt"}: false, {Id, "*1"}: true, {Id, "*1A"}: false,
	} {
		res, err := ReadItems(&id, "/interface/bridge", c)
		if (err == nil) != ok || (len(*res) == 1) != ok {
			t.Errorf("ReadItems %v: got %v, %v, want ok %v", id, *res, err, ok)
		}
	}
}

// How the RouterOS of the test decodes the query of a REST URL, and that the
// binary API finds the same items.
func TestAccReadItems_specialCharacters(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, transport)
			testRequireTestRouter(t)
			c, close, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			defer close()

			const path = "/interface/list"
			ids := map[string]string{}
			defer func() {
				for name, id := range ids {
					if err := DeleteItem(&ItemId{Id, id}, path, c); err != nil {
						t.Errorf("removing %q: %v", name, err)
					}
				}
			}()
			for _, name := range testRestQueryNames {
				res, err := CreateItem(context.Background(), MikrotikItem{"name": name}, path, c)
				if err != nil {
					t.Fatalf("creating %q: %v", name, err)
				}
				ids[name] = res.GetID(Id)
			}
			for _, name := range testRestQueryNames {
				for _, id := range []ItemId{{Name, name}, {Id, ids[name]}} {
					res, err := ReadItems(&id, path, c)
					if err != nil || len(*res) != 1 || (*res)[0].GetID(Id) != ids[name] {
						t.Errorf("%q by %v: got %v, %v, want %s", name, id.Type, *res, err, ids[name])
					}
				}
			}

			// checkFoundItems compares exactly: RouterOS must not find an item by its id or name in another case.
			dns, err := CreateItem(context.Background(),
				MikrotikItem{"name": "Case.Esc.test", "address": "192.0.2.1"}, "/ip/dns/static", c)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := DeleteItem(&ItemId{Id, dns.GetID(Id)}, "/ip/dns/static", c); err != nil {
					t.Errorf("removing the DNS record: %v", err)
				}
			}()
			lookups := map[ItemId]string{{Name, "case.esc.test"}: "/ip/dns/static"}
			for _, id := range ids {
				if lower := strings.ToLower(id); lower != id {
					lookups[ItemId{Id, lower}] = path
				}
			}
			if len(lookups) < 2 {
				t.Error("no list has an id with a letter")
			}
			for id, path := range lookups {
				if res, err := ReadItems(&id, path, c); err != nil || len(*res) != 0 {
					t.Errorf("%v %s in lower case: got %v, %v, want nothing", id.Type, id.Value, *res, err)
				}
			}
		})
	}
}

// Each list has a neighbour with the name that an unescaped query asked for.
func TestAccInterfaceListTest_specialCharacters(t *testing.T) {
	names := []string{"imp", "impA", "imp#2", "imp&R", "imp+2", "imp%41", "imp,impA", "imp=2"}

	config := providerConfig
	var checks []resource.TestCheckFunc
	var imports []resource.TestStep
	for i, name := range names {
		address := fmt.Sprintf("routeros_interface_list.l%d", i)
		config += fmt.Sprintf(`
resource "routeros_interface_list" "l%d" {
	name = %q
}
`, i, name)
		checks = append(checks, resource.TestCheckResourceAttr(address, "name", name))
		importId := name
		if strings.Contains(name, "=") {
			importId = "name=" + name
		}
		imports = append(imports, resource.TestStep{
			ResourceName: address, ImportState: true, ImportStateId: importId,
			ImportStateCheck: func(states []*terraform.InstanceState) error {
				if len(states) != 1 || states[0].Attributes["name"] != name {
					return fmt.Errorf("import of %q: got %v", name, states)
				}
				return nil
			},
		})
	}
	// The filter of a data source takes a comma as it is too: it does not ask for lo as well.
	config += `
resource "routeros_interface_bridge" "comma" {
	name = "imp,lo"
}

data "routeros_interfaces" "comma" {
	filter     = { name = "imp,lo" }
	depends_on = [routeros_interface_bridge.comma]
}
`
	checks = append(checks,
		resource.TestCheckResourceAttr("data.routeros_interfaces.comma", "interfaces.#", "1"),
		resource.TestCheckResourceAttr("data.routeros_interfaces.comma", "interfaces.0.name", "imp,lo"))
	steps := append([]resource.TestStep{{Config: config, Check: resource.ComposeTestCheckFunc(checks...)}}, imports...)

	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, transport)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/list", "routeros_interface_list"),
				Steps:                    steps,
			})
		})
	}
}

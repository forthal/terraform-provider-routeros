package routeros

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// datasourceItems reads a data source and returns the ids of the items in the attribute list.
func datasourceItems(t *testing.T, c Client, name, list string, config map[string]any) []string {
	t.Helper()
	r := Provider().DataSourcesMap[name]
	d := schema.TestResourceDataRaw(t, r.Schema, config)
	if diags := r.ReadContext(t.Context(), d, c); diags.HasError() {
		t.Fatalf("%s with %v: %v", name, config, diags)
	}
	ids := []string{}
	for _, item := range d.Get(list).([]any) {
		ids = append(ids, item.(map[string]any)["id"].(string))
	}
	return ids
}

// filter takes the names of the attributes, also where RouterOS has another one.
func TestDatasourceFilterNames(t *testing.T) {
	testMenuRouter(t, map[string]any{}, func(t *testing.T, r *menuRouter, c Client) {
		r.set(func(r *menuRouter) {
			r.menus["/ip/service"] = []MikrotikItem{
				{".id": "*1", "name": "ssh", "available-from": "192.0.2.0/24", "dynamic": "false"},
				{".id": "*2", "name": "www", "available-from": "", "dynamic": "false"},
				{".id": "*3", "name": "www", "dynamic": "true"},
			}
			r.menus["/ip/firewall/address-list"] = []MikrotikItem{
				{".id": "*1", "list": "a", "address": "192.0.2.1"}, {".id": "*2", "list": "a", "address": "192.0.2.2"},
			}
		})
		for _, tt := range []struct {
			name, list string
			config     map[string]any
			want       []string
		}{
			{"routeros_ip_services", "services", map[string]any{"filter": map[string]any{"id": "*2"}}, []string{"*2"}},
			{"routeros_ip_services", "services", map[string]any{"filter": map[string]any{"address": "192.0.2.0/24"}}, []string{"*1"}},
			{"routeros_ip_services", "services", map[string]any{"filter": map[string]any{"available_from": "192.0.2.0/24"}}, []string{"*1"}},
			{"routeros_ip_services", "dynamic_services", map[string]any{"filter": map[string]any{"id": "*3"}}, []string{"*3"}},
			{"routeros_ip_firewall", "address_list", map[string]any{"address_list": []any{
				map[string]any{"filter": map[string]any{"id": "*2"}}}}, []string{"*2"}},
			{"routeros_ip_firewall", "address_list", map[string]any{"address_list": []any{
				map[string]any{"filter": map[string]any{"address": "192.0.2.1"}}}}, []string{"*1"}},
		} {
			if got := datasourceItems(t, c, tt.name, tt.list, tt.config); !slices.Equal(got, tt.want) {
				t.Errorf("%s with %v: got %q, want %q", tt.name, tt.config, got, tt.want)
			}
		}

		// The name from before RouterOS 7.24.
		setTestRouterOSVersion(t, "7.23")
		r.set(func(r *menuRouter) {
			r.menus["/ip/service"] = []MikrotikItem{{".id": "*1", "address": "192.0.2.0/24", "dynamic": "false"}}
		})
		got := datasourceItems(t, c, "routeros_ip_services", "services", map[string]any{"filter": map[string]any{"address": "192.0.2.0/24"}})
		if !slices.Equal(got, []string{"*1"}) {
			t.Errorf("RouterOS 7.23: got %q, want *1", got)
		}
	})
}

// matchBlock is a block KeyMatch of a configuration.
func matchBlock(property string, values ...any) map[string]any {
	return map[string]any{keyMatchProperty: property, keyMatchValues: values}
}

// queryClient keeps the queries that are sent, and finds nothing.
type queryClient struct {
	Client
	queries [][]string
}

func (c *queryClient) GetTransport() TransportType { return TransportAPI }

func (c *queryClient) SendRequest(_ crudMethod, url *URL, _ MikrotikItem, _ interface{}) error {
	c.queries = append(c.queries, url.Query)
	return nil
}

// Every data source with a filter has the block, next to the filter, and sends it.
func TestDatasourceMatchEverywhere(t *testing.T) {
	checked := 0
	check := func(name, section string) {
		t.Helper()
		checked++
		config := map[string]any{KeyFilter: map[string]any{"id": "*3"}, KeyMatch: []any{matchBlock("id", "*1", "*2")}}
		if section != "" {
			config = map[string]any{section: []any{config}}
		}
		r, c := Provider().DataSourcesMap[name], &queryClient{}
		d := schema.TestResourceDataRaw(t, r.Schema, config)
		if diags := r.ReadContext(t.Context(), d, c); diags.HasError() {
			t.Errorf("%s %s: %v", name, section, diags)
		}
		if len(c.queries) == 0 {
			t.Errorf("%s %s reads nothing", name, section)
		}
		for _, query := range c.queries {
			i := slices.Index(query, "?.id=*1")
			if i < 0 || i+3 > len(query) || !slices.Equal(query[i:i+3], []string{"?.id=*1", "?.id=*2", "?#|"}) ||
				!slices.Contains(query[:i], "?.id=*3") {
				t.Errorf("%s %s sends the query %q", name, section, query)
			}
		}
	}
	for name, r := range Provider().DataSourcesMap {
		for attr, s := range r.Schema {
			if block, ok := s.Elem.(*schema.Resource); ok && attr != KeyMatch {
				if (block.Schema[KeyFilter] == nil) != (block.Schema[KeyMatch] == nil) {
					t.Errorf("%s: %s has only one of %s and %s", name, attr, KeyFilter, KeyMatch)
				} else if block.Schema[KeyFilter] != nil {
					check(name, attr)
				}
			}
		}
		if (r.Schema[KeyFilter] == nil) != (r.Schema[KeyMatch] == nil) {
			t.Errorf("%s has only one of %s and %s", name, KeyFilter, KeyMatch)
		} else if r.Schema[KeyFilter] != nil {
			check(name, "")
		}
	}
	// 9 data sources with one filter, 4 sections of the firewall, which has two names, and 3 of the IPv6 firewall.
	if checked < 20 {
		t.Errorf("only %d filters found", checked)
	}
}

// The items that the blocks find, the same over REST and over the API.
func TestDatasourceMatch(t *testing.T) {
	testMenuRouter(t, map[string]any{}, func(t *testing.T, r *menuRouter, c Client) {
		var items []MikrotikItem
		for i, name := range testRestQueryNames {
			items = append(items, MikrotikItem{".id": bulkId(i + 1), "name": name, "type": []string{"ether", "vlan", "bridge"}[i%3]})
		}
		r.set(func(r *menuRouter) {
			r.menus["/interface"] = items
			r.menus["/ip/firewall/filter"] = []MikrotikItem{
				{".id": "*1", "chain": "input", "connection-state": "established,related"},
				{".id": "*2", "chain": "input", "connection-state": "established"},
				{".id": "*3", "chain": "input", "connection-state": "new"},
				{".id": "*4", "chain": "forward", "connection-state": "new"},
				{".id": "*5", "chain": "output"},
			}
			r.menus["/ip/service"] = []MikrotikItem{
				{".id": "*1", "name": "ssh", "available-from": "192.0.2.0/24", "dynamic": "false"},
				{".id": "*2", "name": "www", "available-from": "192.0.2.0/24,198.51.100.0/24", "dynamic": "false"},
				{".id": "*3", "name": "ftp", "dynamic": "false"},
				{".id": "*4", "name": "ssh", "dynamic": "true"},
			}
		})
		interfaces := func(filter map[string]any, blocks ...any) []string {
			t.Helper()
			return datasourceItems(t, c, "routeros_interfaces", "interfaces", map[string]any{KeyFilter: filter, KeyMatch: blocks})
		}
		want := func(what string, got []string, ids ...string) {
			t.Helper()
			if !slices.Equal(got, ids) {
				t.Errorf("%s: got %q, want %q", what, got, ids)
			}
		}

		// Every value is one value, whatever characters it has.
		for i, name := range testRestQueryNames {
			want(fmt.Sprintf("%q", name), interfaces(nil, matchBlock("name", name)), bulkId(i+1))
			want(fmt.Sprintf("%q or none", name), interfaces(nil, matchBlock("name", "none", name, "no")), bulkId(i+1))
		}
		all, ids := []any{}, []string{}
		for i, name := range testRestQueryNames {
			all, ids = append(all, name), append(ids, bulkId(i+1))
		}
		want("all names", interfaces(nil, matchBlock("name", all...)), ids...)
		want("all names but the first", interfaces(nil, matchBlock("name", all[1:]...)), ids[1:]...)
		want("a value twice", interfaces(nil, matchBlock("name", "esc", "esc")), "*1")

		// The blocks and the filter have to fit all.
		names := matchBlock("name", all[0], all[1], all[2], all[3]) // ether, vlan, bridge, ether
		want("two blocks", interfaces(nil, names, matchBlock("type", "vlan", "bridge")), "*2", "*3")
		want("three blocks", interfaces(nil, names, matchBlock("type", "vlan", "bridge"), matchBlock("id", "*3", "*4")), "*3")
		want("the same property twice", interfaces(nil, names, matchBlock("name", all[3], all[4])), "*4")
		want("with a filter", interfaces(map[string]any{"type": "ether"}, names), "*1", "*4")
		want("with a filter that excludes it", interfaces(map[string]any{"name": all[5]}, names))
		want("no block", interfaces(map[string]any{"name": "esc,escA"}), bulkId(slices.Index(testRestQueryNames, "esc,escA")+1))

		rules := func(sections ...any) []string {
			t.Helper()
			return datasourceItems(t, c, "routeros_ip_firewall", "rules", map[string]any{"rules": sections})
		}
		section := func(filter map[string]any, blocks ...any) map[string]any {
			return map[string]any{KeyFilter: filter, KeyMatch: blocks}
		}
		// A list of RouterOS is one text.
		want("a list", rules(section(nil, matchBlock("connection_state", "established,related"))), "*1")
		want("a list or a word", rules(section(nil, matchBlock("connection_state", "established,related", "new"))), "*1", "*3", "*4")
		want("a section with a filter", rules(section(map[string]any{"chain": "input"}, matchBlock("connection_state", "established", "new"))), "*2", "*3")
		want("two sections", rules(section(nil, matchBlock("chain", "output", "forward")), section(map[string]any{"chain": "input"})),
			"*4", "*5", "*1", "*2", "*3")

		// RouterOS 7.24 and newer call it available-from.
		services := func(list string, blocks ...any) []string {
			t.Helper()
			return datasourceItems(t, c, "routeros_ip_services", list, map[string]any{KeyMatch: blocks})
		}
		addresses := matchBlock("address", "192.0.2.0/24,198.51.100.0/24", "192.0.2.0/24")
		want("services by address", services("services", addresses), "*1", "*2")
		want("services", services("services", matchBlock("name", "ssh", "ftp")), "*1", "*3")
		want("dynamic services", services("dynamic_services", matchBlock("name", "ssh", "ftp")), "*4")
	})
}

// false finds what the data source shows as false: RouterOS leaves many flags out of its reply while they are not set.
func TestDatasourceFalse(t *testing.T) {
	testMenuRouter(t, map[string]any{}, func(t *testing.T, r *menuRouter, c Client) {
		r.set(func(r *menuRouter) {
			r.menus["/ip/route"] = []MikrotikItem{
				{".id": "*1", "active": "true", "dynamic": "false", "comment": "a"},
				{".id": "*2", "dynamic": "false", "comment": "a"},
				{".id": "*3", "active": "true", "dynamic": "true", "comment": "b"},
				{".id": "*4", "disabled": "true", "comment": "b"},
				{".id": "*5", "blackhole": "", "active": "true", "comment": "b"},
			}
			r.menus["/ip/firewall/filter"] = []MikrotikItem{
				{".id": "*1", "chain": "input", "fragment": "true"},
				{".id": "*2", "chain": "input", "fragment": "false", "log": "true"},
				{".id": "*3", "chain": "input", "disabled": "true"},
				{".id": "*4", "chain": "output"},
			}
			r.menus["/ip/dhcp-server/lease"] = []MikrotikItem{
				{".id": "*1"}, {".id": "*2", "allow-dual-stack-queue": "false"}, {".id": "*3", "allow-dual-stack-queue": "true"},
			}
			r.menus["/ip/service"] = []MikrotikItem{
				{".id": "*1", "name": "ssh", "dynamic": "false", "invalid": "false"},
				{".id": "*2", "name": "www", "dynamic": "false", "invalid": "true"},
				{".id": "*3", "name": "ssh", "dynamic": "true", "connection": "true"},
			}
		})
		// find returns the items of the values: with match, and with filter if it is one value.
		find := func(name, list string, section bool, filter map[string]any, property string, values ...any) []string {
			t.Helper()
			read := func(config map[string]any) []string {
				t.Helper()
				if section {
					config = map[string]any{list: []any{config}}
				}
				return datasourceItems(t, c, name, list, config)
			}
			got := read(map[string]any{KeyFilter: filter, KeyMatch: []any{matchBlock(property, values...)}})
			if len(values) == 1 {
				all := map[string]any{property: values[0]}
				for k, v := range filter {
					all[k] = v
				}
				if f := read(map[string]any{KeyFilter: all}); !slices.Equal(f, got) {
					t.Errorf("%s %s=%v: filter finds %q, and match %q", list, property, values[0], f, got)
				}
			}
			return got
		}
		routes, rules := []string{"routeros_ip_routes", "routes"}, []string{"routeros_ip_firewall", "rules"}
		leases := []string{"routeros_ip_dhcp_server_leases", "data"}
		services, dynamic := []string{"routeros_ip_services", "services"}, []string{"routeros_ip_services", "dynamic_services"}
		for _, tt := range []struct {
			source   []string
			filter   map[string]any
			property string
			values   []any
			want     []string
		}{
			{routes, nil, "active", []any{"true"}, []string{"*1", "*3", "*5"}},
			{routes, nil, "active", []any{"false"}, []string{"*2", "*4"}},
			{routes, nil, "active", []any{"yes"}, []string{"*1", "*3", "*5"}},
			{routes, nil, "active", []any{"no"}, []string{"*2", "*4"}},
			{routes, nil, "active", []any{"true", "false"}, []string{"*1", "*2", "*3", "*4", "*5"}},
			{routes, nil, "active", []any{"false", "true"}, []string{"*1", "*2", "*3", "*4", "*5"}},
			{routes, nil, "active", []any{"false", "false"}, []string{"*2", "*4"}},
			{routes, nil, "dynamic", []any{"false"}, []string{"*1", "*2", "*4", "*5"}},
			{routes, nil, "blackhole", []any{"true"}, []string{"*5"}},
			{routes, nil, "blackhole", []any{"false"}, []string{"*1", "*2", "*3", "*4"}},
			{routes, nil, "blackhole", []any{"true", "false"}, []string{"*1", "*2", "*3", "*4", "*5"}},
			{routes, nil, "blackhole", []any{"false", "true"}, []string{"*1", "*2", "*3", "*4", "*5"}},
			{routes, map[string]any{"comment": "b"}, "active", []any{"false"}, []string{"*4"}},
			{routes, map[string]any{"comment": "b"}, "blackhole", []any{"true"}, []string{"*5"}},
			{routes, map[string]any{"blackhole": "true"}, "comment", []any{"a", "b"}, []string{"*5"}},
			{routes, map[string]any{"comment": "b"}, "blackhole", []any{"true", "false"}, []string{"*3", "*4", "*5"}},
			{routes, map[string]any{"disabled": "false", "comment": "b"}, "blackhole", []any{"false"}, []string{"*3"}},
			// A flag that RouterOS has no value for at all, and text that is not a bool.
			{routes, nil, "ecmp", []any{"false"}, []string{"*1", "*2", "*3", "*4", "*5"}},
			{routes, nil, "comment", []any{"false"}, []string{}},
			{rules, nil, "disabled", []any{"false"}, []string{"*1", "*2", "*4"}},
			{rules, map[string]any{"chain": "input"}, "log", []any{"false"}, []string{"*1", "*3"}},
			{rules, nil, "fragment", []any{"yes"}, []string{"*1"}},
			// Not set is something else than no.
			{rules, nil, "fragment", []any{"false"}, []string{"*2"}},
			{rules, nil, "fragment", []any{"no"}, []string{"*2"}},
			{rules, nil, "fragment", []any{"true", "false"}, []string{"*1", "*2"}},
			{leases, nil, "allow_dual_stack_queue", []any{"false"}, []string{"*2"}},
			{leases, nil, "allow_dual_stack_queue", []any{"true"}, []string{"*3"}},
			{leases, nil, "block_access", []any{"false"}, []string{"*1", "*2", "*3"}},
			// The two lists of the services have a query for dynamic of their own.
			{services, nil, "dynamic", []any{"false"}, []string{"*1", "*2"}},
			{services, nil, "dynamic", []any{"true"}, []string{}},
			{services, nil, "dynamic", []any{"true", "false"}, []string{"*1", "*2"}},
			{dynamic, nil, "dynamic", []any{"false"}, []string{}},
			{dynamic, nil, "dynamic", []any{"true"}, []string{"*3"}},
			{dynamic, nil, "dynamic", []any{"true", "false"}, []string{"*3"}},
			{dynamic, nil, "connection", []any{"true"}, []string{"*3"}},
			{services, nil, "connection", []any{"false"}, []string{"*1", "*2"}},
			// Text in this data source.
			{services, nil, "invalid", []any{"false"}, []string{"*1"}},
		} {
			got := find(tt.source[0], tt.source[1], tt.source[1] == "rules", tt.filter, tt.property, tt.values...)
			if !slices.Equal(got, tt.want) {
				t.Errorf("%s %v and %s=%v: got %q, want %q", tt.source[1], tt.filter, tt.property, tt.values, got, tt.want)
			}
		}
	})
}

// A blackhole route that is disabled is one, too.
func TestDatasourceDisabledBlackhole(t *testing.T) {
	testMenuRouter(t, map[string]any{}, func(t *testing.T, r *menuRouter, c Client) {
		r.set(func(r *menuRouter) {
			r.menus["/ip/route"] = []MikrotikItem{
				{".id": "*1", "blackhole": "", "comment": "a"}, {".id": "*2", "blackhole": "", "disabled": "true", "comment": "a"},
				{".id": "*3", "comment": "a"}, {".id": "*4", "disabled": "true", "comment": "a"},
			}
		})
		for value, want := range map[string][]string{"true": {"*1", "*2"}, "false": {"*3", "*4"}} {
			for _, filter := range []map[string]any{{"blackhole": value}, {"blackhole": value, "comment": "a"}} {
				if got := datasourceItems(t, c, "routeros_ip_routes", "routes", map[string]any{KeyFilter: filter}); !slices.Equal(got, want) {
					t.Errorf("%v finds %q, want %q", filter, got, want)
				}
			}
		}
	})
}

// false finds the items that the data source shows with false, and true the others, for every bool, but for those of
// exactFlag, whose descriptions say so. An item has a flag with a value, without one, or not at all.
func TestDatasourceFlagWords(t *testing.T) {
	used := map[string]bool{}
	for name, ds := range Provider().DataSourcesMap {
		for list, attr := range ds.Schema {
			items, ok := attr.Elem.(*schema.Resource)
			path := ds.Schema[MetaResourcePath]
			if !ok || list == KeyMatch {
				continue
			}
			menu := "/ip/firewall/" + strings.Replace(SnakeToKebab(list), "rules", "filter", 1)
			if name == "routeros_ipv6_firewall" {
				menu = "/ipv6" + strings.TrimPrefix(menu, "/ip")
			} else if path != nil {
				menu = path.Default.(string)
			}
			for a, s := range items.Schema {
				key := menu + " " + a
				words, special := datasourceFlagWords[key]
				used[key] = used[key] || special
				if special && s.Type != schema.TypeBool {
					t.Errorf("%s of %s is no bool", a, name)
				}
				exact := special && slices.Equal(words.no, []string{SnakeToKebab(a) + "=false"}) && key != "/ip/service dynamic"
				if exact != strings.Contains(s.Description, notSetIsNotFalse) {
					t.Errorf("%s: %s: the description and datasourceFlagWords do not agree", name, a)
				}
			}
		}
	}
	for key := range datasourceFlagWords {
		if !used[key] {
			t.Errorf("no data source has %s", key)
		}
	}
}

// A data source of the services without conditions sends what it always sent, over REST a GET.
func TestDatasourceServicesRequests(t *testing.T) {
	testMenuRouter(t, map[string]any{}, func(t *testing.T, r *menuRouter, c Client) {
		r.requests()
		for _, config := range []map[string]any{nil, {KeyFilter: map[string]any{"name": "ssh"}}} {
			datasourceItems(t, c, "routeros_ip_services", "services", config)
		}
		want := "GET /ip/service dynamic=false GET /ip/service dynamic=true"
		if got := strings.ReplaceAll(strings.Join(r.requests(), " "), " =", " "); !strings.HasPrefix(got, want) || c.GetTransport() == TransportREST && strings.Contains(got, "PRINT") {
			t.Errorf("sent %q", got)
		}
	})
}

// wrongItemClient answers every request with the same item.
type wrongItemClient struct{ queryClient }

func (c *wrongItemClient) SendRequest(_ crudMethod, _ *URL, _ MikrotikItem, result interface{}) error {
	*result.(*[]MikrotikItem) = []MikrotikItem{{".id": "*1", "name": "a"}}
	return nil
}

func TestReadDatasourceItemsChecks(t *testing.T) {
	for _, tt := range []struct {
		filter map[string]any
		match  []any
		want   string // in the error; "" for none
	}{
		{nil, []any{matchBlock("name", "b", "a")}, ""},
		{map[string]any{"name": "a"}, []any{matchBlock("id", "*1", "*2")}, ""},
		{nil, []any{matchBlock("type", "b", "c")}, ""}, // only names, ids and comments are compared
		{nil, []any{matchBlock("name", "b", "c")}, `name="b" or "c"`},
		{nil, []any{matchBlock("id", "*2")}, `.id="*2"`},
		{map[string]any{"name": "b"}, []any{matchBlock("id", "*1")}, `name="b"`},
		{nil, []any{matchBlock("name", "a"), matchBlock("name", "b")}, `name="b"`},
		// The schema refuses these, and a query without the block would find everything.
		{nil, []any{matchBlock("name")}, "needs a property and values"},
		{nil, []any{matchBlock("", "a")}, "needs a property and values"},
		{nil, []any{nil}, "needs a property and values"},
	} {
		list := DatasourceInterfaces().Schema["interfaces"]
		items, err := readDatasourceItems(tt.filter, tt.match, list, "/interface", &wrongItemClient{})
		if tt.want == "" && (err != nil || len(*items) != 1) {
			t.Errorf("%v %v: got %v, %v, want the item", tt.filter, tt.match, *items, err)
		}
		if tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want) || len(*items) != 0) {
			t.Errorf("%v %v: got %v, %v, want the error %q", tt.filter, tt.match, *items, err, tt.want)
		}
	}
}

// What the plan refuses, instead of a data source that finds nothing.
func TestDatasourceMatchValidation(t *testing.T) {
	p := Provider()
	server := schema.NewGRPCProviderServer(p)
	validate := func(name, section string, property, values cty.Value) string {
		t.Helper()
		ty := p.DataSourcesMap[name].CoreConfigSchema().ImpliedType()
		block := func(ty cty.Type, s map[string]*schema.Schema, blocks map[string]cty.Value) cty.Value {
			attrs := map[string]cty.Value{}
			for k, t := range ty.AttributeTypes() {
				attrs[k] = cty.NullVal(t)
				if s[k] != nil && s[k].Optional && t.IsListType() {
					attrs[k] = cty.ListValEmpty(t.ElementType())
				}
			}
			for k, v := range blocks {
				attrs[k] = v
			}
			return cty.ObjectVal(attrs)
		}
		blocks := map[string]cty.Value{KeyMatch: cty.ListVal([]cty.Value{
			cty.ObjectVal(map[string]cty.Value{keyMatchProperty: property, keyMatchValues: values}),
		})}
		s := p.DataSourcesMap[name].Schema
		if section != "" {
			inner := block(ty.AttributeType(section).ElementType(), s[section].Elem.(*schema.Resource).Schema, blocks)
			blocks = map[string]cty.Value{section: cty.ListVal([]cty.Value{inner})}
		}
		b, err := msgpack.Marshal(block(ty, s, blocks), ty)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := server.ValidateDataSourceConfig(t.Context(),
			&tfprotov5.ValidateDataSourceConfigRequest{TypeName: name, Config: &tfprotov5.DynamicValue{MsgPack: b}})
		if err != nil {
			t.Fatal(err)
		}
		var res []string
		for _, d := range resp.Diagnostics {
			res = append(res, d.Summary+" "+d.Detail)
		}
		return strings.Join(res, "\n")
	}

	name, null := cty.StringVal("name"), cty.NullVal(cty.String)
	list := func(values ...cty.Value) cty.Value { return cty.ListVal(values) }
	a := cty.StringVal("a")
	for what, tt := range map[string]struct {
		name, section    string
		property, values cty.Value
		want             string // in the error; "" for none
	}{
		"right":                  {"routeros_interfaces", "", name, list(a, cty.StringVal("a, b")), ""},
		"the id":                 {"routeros_interfaces", "", cty.StringVal("id"), list(a), ""},
		"a dynamic service":      {"routeros_ip_services", "", cty.StringVal("remote"), list(a), ""},
		"a section":              {"routeros_ip_firewall", "rules", cty.StringVal("dst_port"), list(a), ""},
		"values not known yet":   {"routeros_interfaces", "", name, cty.UnknownVal(cty.List(cty.String)), ""},
		"a value not known yet":  {"routeros_interfaces", "", name, list(a, cty.UnknownVal(cty.String)), ""},
		"a name not known yet":   {"routeros_interfaces", "", cty.UnknownVal(cty.String), list(a), ""},
		"no values":              {"routeros_interfaces", "", name, cty.ListValEmpty(cty.String), "1 item"},
		"an empty value":         {"routeros_interfaces", "", name, list(a, cty.StringVal("")), "to not be an empty string"},
		"a null value":           {"routeros_interfaces", "", name, list(a, null), "ull value"},
		"an unknown property":    {"routeros_interfaces", "", cty.StringVal("nam"), list(a), `to be one of ["actual_mtu"`},
		"an empty property":      {"routeros_interfaces", "", cty.StringVal(""), list(a), "to be one of"},
		"a name of RouterOS":     {"routeros_interfaces", "", cty.StringVal("mac-address"), list(a), "to be one of"},
		"the list itself":        {"routeros_interfaces", "", cty.StringVal("interfaces"), list(a), "to be one of"},
		"filter as a property":   {"routeros_ip_firewall", "nat", cty.StringVal(KeyFilter), list(a), "to be one of"},
		"of another section":     {"routeros_ip_firewall", "address_list", cty.StringVal("chain"), list(a), "to be one of"},
		"no values in a section": {"routeros_ipv6_firewall", "rules", cty.StringVal("chain"), cty.ListValEmpty(cty.String), "1 item"},
	} {
		got := validate(tt.name, tt.section, tt.property, tt.values)
		if (got == "") != (tt.want == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s: got %q, want %q", what, got, tt.want)
		}
	}
}

// passthrough of a bridge filter rule has no attribute, and the user gets no warning for a rule that reports it.
func TestDatasourceBridgeFilterPassthrough(t *testing.T) {
	testMenuRouter(t, map[string]any{}, func(t *testing.T, r *menuRouter, c Client) {
		r.set(func(r *menuRouter) {
			r.menus["/interface/bridge/filter"] = []MikrotikItem{{".id": "*1", "action": "set-priority", "passthrough": "false"}}
		})
		ds := DatasourceInterfaceBridgeFilter()
		d := schema.TestResourceDataRaw(t, ds.Schema, map[string]any{})
		if diags := ds.ReadContext(t.Context(), d, c); len(diags) > 0 {
			t.Errorf("%v", diags)
		}
		if n := len(d.Get("filters").([]any)); n != 1 {
			t.Errorf("%d rules, want 1", n)
		}
	})
}

// One rule with a negated number does not break the read of the others, and is found by that value.
func TestDatasourceNegatedNumbers(t *testing.T) {
	testMenuRouter(t, map[string]any{}, func(t *testing.T, r *menuRouter, c Client) {
		for _, tt := range []struct{ name, list, path string }{
			{"routeros_ip_firewall", "rules", "/ip/firewall/filter"},
			{"routeros_ip_firewall", "mangle", "/ip/firewall/mangle"},
			{"routeros_ip_firewall", "nat", "/ip/firewall/nat"},
			{"routeros_ipv6_firewall", "rules", "/ipv6/firewall/filter"},
			{"routeros_ipv6_firewall", "mangle", "/ipv6/firewall/mangle"},
			{"routeros_ipv6_firewall", "nat", "/ipv6/firewall/nat"},
		} {
			for _, field := range []string{"dscp", "priority", "ingress-priority"} {
				r.set(func(r *menuRouter) {
					r.menus[tt.path] = []MikrotikItem{{".id": "*1", field: "!3"}, {".id": "*2", field: "3"}, {".id": "*3"}}
				})
				attr := KebabToSnake(field)
				ds := Provider().DataSourcesMap[tt.name]
				d := schema.TestResourceDataRaw(t, ds.Schema, map[string]any{tt.list: []any{map[string]any{}}})
				if diags := ds.ReadContext(t.Context(), d, c); len(diags) > 0 {
					t.Errorf("%s %s with %s: %v", tt.name, tt.list, attr, diags)
					continue
				}
				got := []string{}
				for _, item := range d.Get(tt.list).([]any) {
					got = append(got, fmt.Sprint(item.(map[string]any)[attr]))
				}
				if want := []string{"!3", "3", ""}; !slices.Equal(got, want) {
					t.Errorf("%s %s: %s is %q, want %q", tt.name, tt.list, attr, got, want)
				}
				found := datasourceItems(t, c, tt.name, tt.list, map[string]any{tt.list: []any{
					map[string]any{KeyFilter: map[string]any{attr: "!3"}}}})
				if !slices.Equal(found, []string{"*1"}) {
					t.Errorf("%s %s: %s = !3 finds %q", tt.name, tt.list, attr, found)
				}
			}
		}
	})
}

package routeros

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// This file measures and is not for main: how RouterOS answers a query for a
// flag, against what the data source shows. Every test fails, so that the job
// log has its table. The log keeps 40 lines of a test, hence one test per menu.
//
// Three lines for each flag, with the items by name:
//
//	blackhole raw: "" [hole] absent [act,off,plain]
//	blackhole=true shown [hole] | match [] filter [] | want-true same DIFF
//	blackhole=false shown [act,off,plain] | match [] filter [] | want-false same | has [hole] not same yes [] no [] empty [hole] DIFF
//
// "shown" is what the data source shows with that value when it reads
// everything, "same" are these items, and DIFF marks a match or a filter that
// finds others. "has" and "not" are ?name and ?-name. "want-true" and "want-false" are queries that a fix could send.
// Where REST and the API differ, the line has both.

type flagsMenu struct {
	dataSource, list, path string
	section                bool // the list is a block with a filter of its own
	label                  string
	setup                  func(s *flagsSetup)
}

type flagsSetup struct {
	t       *testing.T
	c       Client
	created [][2]string // path and id
}

// add creates an item, and returns its id.
func (s *flagsSetup) add(path string, item MikrotikItem) string {
	res, err := CreateItem(context.Background(), item, path, s.c)
	if err != nil {
		s.t.Errorf("SETUP %s %v: %v", path, item, err)
		return ""
	}
	id := res.GetID(Id)
	s.created = append(s.created, [2]string{path, id})
	return id
}

func (s *flagsSetup) remove(path, id string) {
	if id == "" {
		return
	}
	if err := DeleteItem(&ItemId{Id, id}, path, s.c); err != nil {
		s.t.Errorf("SETUP remove %s %s: %v", path, id, err)
	}
	s.created = slices.DeleteFunc(s.created, func(c [2]string) bool { return c == [2]string{path, id} })
}

func (s *flagsSetup) clean() {
	for _, c := range slices.Backward(slices.Clone(s.created)) {
		s.remove(c[0], c[1])
	}
}

func TestAccDatasourceFlagsMeasure_routes(t *testing.T) {
	measureFlags(t, flagsMenu{"routeros_ip_routes", "routes", "/ip/route", false, "comment", func(s *flagsSetup) {
		s.add("/interface/bridge", MikrotikItem{"name": "t045up"})
		s.add("/ip/route", MikrotikItem{"comment": "hole", "dst-address": "192.0.2.128/28", "gateway": "192.0.2.1", "blackhole": "yes"})
		s.add("/ip/route", MikrotikItem{"comment": "plain", "dst-address": "192.0.2.144/28", "gateway": "192.0.2.1"})
		s.add("/ip/route", MikrotikItem{"comment": "off", "dst-address": "192.0.2.160/28", "gateway": "192.0.2.1", "disabled": "yes"})
		s.add("/ip/route", MikrotikItem{"comment": "act", "dst-address": "192.0.2.176/28", "gateway": "t045up"})
	}})
}

func TestAccDatasourceFlagsMeasure_interfaces(t *testing.T) {
	measureFlags(t, flagsMenu{"routeros_interfaces", "interfaces", "/interface", false, "name", func(s *flagsSetup) {
		s.add("/interface/bridge", MikrotikItem{"name": "t045on"})
		s.add("/interface/bridge", MikrotikItem{"name": "t045off", "disabled": "yes"})
	}})
}

func TestAccDatasourceFlagsMeasure_rules(t *testing.T) {
	measureFlags(t, flagsMenu{"routeros_ip_firewall", "rules", "/ip/firewall/filter", true, "comment", func(s *flagsSetup) {
		bridge := s.add("/interface/bridge", MikrotikItem{"name": "t045gone"})
		s.add("/ip/firewall/filter", MikrotikItem{"comment": "plain", "chain": "t045", "action": "accept"})
		s.add("/ip/firewall/filter", MikrotikItem{"comment": "off", "chain": "t045", "action": "accept", "disabled": "yes"})
		s.add("/ip/firewall/filter", MikrotikItem{"comment": "log", "chain": "t045", "action": "accept", "log": "yes"})
		s.add("/ip/firewall/filter", MikrotikItem{"comment": "frag", "chain": "t045", "action": "accept", "fragment": "yes"})
		s.add("/ip/firewall/filter", MikrotikItem{"comment": "nofrag", "chain": "t045", "action": "accept", "fragment": "no"})
		s.add("/ip/firewall/filter", MikrotikItem{"comment": "inv", "chain": "t045", "action": "accept", "in-interface": "t045gone"})
		s.remove("/interface/bridge", bridge)
	}})
}

func TestAccDatasourceFlagsMeasure_addressList(t *testing.T) {
	measureFlags(t, flagsMenu{"routeros_ip_firewall", "address_list", "/ip/firewall/address-list", true, "comment", func(s *flagsSetup) {
		s.add("/ip/firewall/address-list", MikrotikItem{"comment": "plain", "list": "t045", "address": "192.0.2.1"})
		s.add("/ip/firewall/address-list", MikrotikItem{"comment": "off", "list": "t045", "address": "192.0.2.2", "disabled": "yes"})
		s.add("/ip/firewall/address-list", MikrotikItem{"comment": "dyn", "list": "t045", "address": "192.0.2.3", "timeout": "10m"})
	}})
}

func TestAccDatasourceFlagsMeasure_addresses(t *testing.T) {
	measureFlags(t, flagsMenu{"routeros_ip_addresses", "addresses", "/ip/address", false, "comment", func(s *flagsSetup) {
		s.add("/interface/bridge", MikrotikItem{"name": "t045up"})
		bridge := s.add("/interface/bridge", MikrotikItem{"name": "t045gone"})
		s.add("/ip/address", MikrotikItem{"comment": "plain", "address": "192.0.2.129/28", "interface": "t045up"})
		s.add("/ip/address", MikrotikItem{"comment": "off", "address": "192.0.2.145/28", "interface": "t045up", "disabled": "yes"})
		s.add("/ip/address", MikrotikItem{"comment": "inv", "address": "192.0.2.161/28", "interface": "t045gone"})
		s.remove("/interface/bridge", bridge)
	}})
}

func TestAccDatasourceFlagsMeasure_arp(t *testing.T) {
	measureFlags(t, flagsMenu{"routeros_ip_arp", "data", "/ip/arp", false, "comment", func(s *flagsSetup) {
		s.add("/interface/bridge", MikrotikItem{"name": "t045up"})
		s.add("/ip/arp", MikrotikItem{"comment": "plain", "address": "192.0.2.130", "interface": "t045up", "mac-address": "02:00:00:00:45:01"})
		s.add("/ip/arp", MikrotikItem{"comment": "off", "address": "192.0.2.131", "interface": "t045up", "mac-address": "02:00:00:00:45:02", "disabled": "yes"})
		s.add("/ip/arp", MikrotikItem{"comment": "pub", "address": "192.0.2.132", "interface": "t045up", "published": "yes"})
	}})
}

func TestAccDatasourceFlagsMeasure_leases(t *testing.T) {
	measureFlags(t, flagsMenu{"routeros_ip_dhcp_server_leases", "data", "/ip/dhcp-server/lease", false, "comment", func(s *flagsSetup) {
		s.add("/ip/dhcp-server/lease", MikrotikItem{"comment": "plain", "address": "192.0.2.130", "mac-address": "02:00:00:00:45:01"})
		s.add("/ip/dhcp-server/lease", MikrotikItem{"comment": "off", "address": "192.0.2.131", "mac-address": "02:00:00:00:45:02", "disabled": "yes"})
		s.add("/ip/dhcp-server/lease", MikrotikItem{"comment": "set", "address": "192.0.2.132", "mac-address": "02:00:00:00:45:03",
			"block-access": "yes", "always-broadcast": "yes", "use-src-mac": "yes", "allow-dual-stack-queue": "no"})
	}})
}

func TestAccDatasourceFlagsMeasure_services(t *testing.T) {
	measureFlags(t, flagsMenu{"routeros_ip_services", "services", "/ip/service", false, "name", func(*flagsSetup) {}})
}

func measureFlags(t *testing.T, menu flagsMenu) {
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
		defer done()
		clients[transport] = c
	}
	setup := &flagsSetup{t: t, c: clients[testNames[0]]}
	defer setup.clean()
	menu.setup(setup)

	t.Error(strings.Join(append([]string{fmt.Sprintf("%s on RouterOS %s", menu.path, RouterOSVersion)}, flagsTable(t, menu, clients)...), "\n"))
}

// flagsTable returns the lines for every bool of the items of a data source.
func flagsTable(t *testing.T, menu flagsMenu, clients map[string]Client) (table []string) {
	attrs := Provider().DataSourcesMap[menu.dataSource].Schema[menu.list].Elem.(*schema.Resource).Schema
	var flags []string
	for name, attr := range attrs {
		if attr.Type == schema.TypeBool {
			flags = append(flags, name)
		}
	}
	slices.Sort(flags)

	// both returns what a query finds, once if the transports agree.
	both := func(run func(c Client) string) string {
		var found []string
		for _, transport := range testNames {
			found = append(found, run(clients[transport]))
		}
		if slices.Equal(found, slices.Repeat(found[:1], len(found))) {
			return found[0]
		}
		var parts []string
		for i, transport := range testNames {
			parts = append(parts, transport+":"+found[i])
		}
		return strings.Join(parts, " ")
	}

	for _, flag := range flags {
		field := routerPropertyName(menu.path, flag)
		table = append(table, flag+" raw: "+both(func(c Client) string { return menu.raw(c, field) }))
		query := func(words ...string) string {
			return both(func(c Client) string {
				items, err := PrintItems(menu.path, words, nil, c)
				if err != nil {
					return flagsError(err)
				}
				return menu.names(items)
			})
		}
		// The flag is set: RouterOS reports it, and not as false.
		set := []string{field, field + "=false", "#!", "#&"}
		for _, value := range []bool{true, false} {
			shown := both(func(c Client) string { return menu.read(t, c, nil, flag, &value) })
			match := both(func(c Client) string {
				return menu.read(t, c, map[string]any{KeyMatch: []any{matchBlock(flag, fmt.Sprint(value))}}, flag, nil)
			})
			filter := both(func(c Client) string {
				return menu.read(t, c, map[string]any{KeyFilter: map[string]any{flag: fmt.Sprint(value)}}, flag, nil)
			})
			// A line has room for 400 characters.
			short := func(found string) string {
				if found == shown {
					return "same"
				}
				return found
			}
			line := fmt.Sprintf("%s=%v shown %s | match %s filter %s | want-%v ", flag, value, shown, short(match), short(filter), value)
			if value {
				line += short(query(set...))
			} else {
				line += short(query(append(slices.Clone(set), "#!")...))
				line += fmt.Sprintf(" | has %s not %s yes %s no %s empty %s", short(query(field)), short(query("-"+field)),
					short(query(field+"=yes")), short(query(field+"=no")), short(query(field+"=")))
			}
			if shown != match || shown != filter {
				line += " DIFF"
			}
			table = append(table, line)
		}
	}
	return table
}

func flagsError(err error) string {
	text := []rune(strings.Join(strings.Fields(err.Error()), " "))
	return "ERROR(" + string(text[max(0, len(text)-60):]) + ")"
}

// name returns the short name of an item of the router.
func (m flagsMenu) name(item MikrotikItem) string { return cmp.Or(item[m.label], item[".id"]) }

func (m flagsMenu) names(items []MikrotikItem) string {
	names := []string{}
	for _, item := range items {
		names = append(names, m.name(item))
	}
	return flagsNames(names)
}

func flagsNames(names []string) string {
	slices.Sort(names)
	return "[" + strings.Join(names, ",") + "]"
}

// raw returns the values that the router reports for a field, with the items that have them.
func (m flagsMenu) raw(c Client, field string) string {
	items, err := PrintItems(m.path, nil, nil, c)
	if err != nil {
		return flagsError(err)
	}
	by := map[string][]string{}
	for _, item := range items {
		value := "absent"
		if v, ok := item[field]; ok {
			value = fmt.Sprintf("%q", v)
		}
		by[value] = append(by[value], m.name(item))
	}
	var res []string
	for value, names := range by {
		res = append(res, value+" "+flagsNames(names))
	}
	slices.Sort(res)
	return strings.Join(res, " ")
}

// read returns the items the data source finds, or only those it shows with the value of flag.
func (m flagsMenu) read(t *testing.T, c Client, config map[string]any, flag string, value *bool) string {
	if config == nil {
		config = map[string]any{}
	}
	if m.section {
		if config[KeyFilter] == nil {
			config[KeyFilter] = map[string]any{}
		}
		config = map[string]any{m.list: []any{config}}
	}
	r := Provider().DataSourcesMap[m.dataSource]
	d := schema.TestResourceDataRaw(t, r.Schema, config)
	if diags := r.ReadContext(t.Context(), d, c); diags.HasError() {
		return flagsError(fmt.Errorf("%s %s", diags[0].Summary, diags[0].Detail))
	}
	names := []string{}
	for _, v := range d.Get(m.list).([]any) {
		item := v.(map[string]any)
		if value == nil || item[flag] == *value {
			label, _ := item[m.label].(string)
			names = append(names, cmp.Or(label, item["id"].(string)))
		}
	}
	return flagsNames(names)
}

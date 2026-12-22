package routeros

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Somebody removes a value on the router outside Terraform: the next plan has
// to show it, and the apply has to put it back.
func TestAccUnsetOutsideTerraform(t *testing.T) {
	tests := []struct {
		name, address, path string
		config              string
		unset               map[string]string // RouterOS name: the value the configuration gives it
	}{
		{"firewall rule", "routeros_ip_firewall_filter.t", "/ip/firewall/filter", `
resource "routeros_ip_firewall_filter" "t" {
  chain            = "t047"
  action           = "accept"
  protocol         = "tcp"
  connection_state = ["established", "related"]
  comment          = "t047"
}`, map[string]string{"connection-state": "established,related"}},
		{"firewall rule, every value", "routeros_ip_firewall_filter.t", "/ip/firewall/filter", `
resource "routeros_ip_firewall_filter" "t" {
  chain        = "t047"
  action       = "drop"
  protocol     = "tcp"
  dst_port     = ["!80", "!443"]
  src_address  = "192.0.2.1"
  dscp         = 0
  fragment     = false
  comment      = "t047"
}`, map[string]string{"dst-port": "!80,443", "src-address": "192.0.2.1", "dscp": "0", "fragment": "false", "comment": "t047"}},
		{"route", "routeros_ip_route.t", "/ip/route", `
resource "routeros_ip_route" "t" {
  dst_address   = "198.51.100.0/24"
  gateway       = "192.0.2.1"
  check_gateway = "ping"
  distance      = 7
  disabled      = true
}`, map[string]string{"check-gateway": "ping", "distance": "7"}},
		{"PPP profile", "routeros_ppp_profile.t", "/ppp/profile", `
resource "routeros_ppp_profile" "t" {
  name       = "t047"
  rate_limit = "1M/1M"
  dns_server = ["192.0.2.53", "192.0.2.54"]
}`, map[string]string{"rate-limit": "1M/1M", "dns-server": "192.0.2.53,192.0.2.54"}},
		{"OSPF interface", "routeros_routing_ospf_interface.t", "/routing/ospf/interface", `
resource "routeros_routing_ospf_instance" "t" {
  name     = "t047"
  version  = 3
  disabled = true
}
resource "routeros_routing_ospf_area" "t" {
  name     = "t047"
  instance = routeros_routing_ospf_instance.t.name
}
resource "routeros_routing_ospf_interface" "t" {
  area        = routeros_routing_ospf_area.t.name
  interface   = "ether4"
  instance_id = 5
  disabled    = true
}`, map[string]string{"instance-id": "5"}},
		{"BGP connection, a block", "routeros_routing_bgp_connection.t", "/routing/bgp/connection", `
resource "routeros_routing_bgp_instance" "t" {
  name     = "t047"
  as       = 65000
  disabled = true
}
resource "routeros_routing_bgp_connection" "t" {
  name     = "t047"
  as       = 65000
  instance = routeros_routing_bgp_instance.t.name
  disabled = true
  local {
    role = "ebgp"
  }
  remote {
    address = "192.0.2.1"
  }
  output {
    filter_chain = "t047"
  }
}`, map[string]string{"output.filter-chain": "t047"}},
	}
	for _, tt := range tests {
		for _, name := range testNames {
			t.Run(tt.name+"/"+name, func(t *testing.T) {
				var steps []resource.TestStep
				step := func(s resource.TestStep) {
					s.Config = providerConfig + tt.config
					steps = append(steps, s)
				}
				var back []resource.TestCheckFunc
				for k, v := range tt.unset {
					back = append(back, testCheckRouterItemAttr(tt.address, tt.path, k, v))
				}
				var item MikrotikItem
				step(resource.TestStep{Check: resource.ComposeTestCheckFunc(append(back,
					testCheckResourceExists(tt.address, tt.path, &item))...)})
				for k := range tt.unset {
					step(resource.TestStep{
						PreConfig: func() {
							c, close, err := testRouterClient()
							if err != nil {
								t.Fatal(err)
							}
							defer close()
							unset := MikrotikItem{"!" + k: ""}
							if k == KeyComment { // unset by an empty one
								unset = MikrotikItem{k: ""}
							}
							if _, err := UpdateItem(&ItemId{Id, item.GetID(Id)}, tt.path, unset, c); err != nil {
								t.Fatal(err)
							}
						},
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
					})
					step(resource.TestStep{Check: resource.ComposeTestCheckFunc(back...)})
				}
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProviderFactories: testAccProviderFactories,
					CheckDestroy:      testCheckResourceDestroy(tt.path, tt.address[:len(tt.address)-2]),
					Steps:             steps,
				})
			})
		}
	}
}

// unsettableNotTested are the menus the test cannot add an item to, and why the
// read may clear their attributes anyway.
var unsettableNotTested = map[string]string{
	"/interface/ethernet": "no item to add; its comment is reported like that of any interface",
	"/ip/smb":             "the settings of a menu: the reply has no ID, so nothing is cleared",
}

// unreadableFields cannot be tried: a read fails on any value but 0, a number
// that RouterOS reports in hex.
var unreadableFields = map[string][]string{
	"/interface/bridge/filter": {"arp-packet-type", "vlan-encap"},
	"/ppp/profile":             {"bridge-port-priority"},
}

// parseUnsettableFields returns the value of each field, and the fields to set
// with it.
func parseUnsettableFields(t *testing.T, fields string) map[string]MikrotikItem {
	res := map[string]MikrotikItem{}
	for _, line := range strings.Split(strings.TrimSpace(fields), "\n") {
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		item := MikrotikItem{}
		for _, w := range words {
			k, v, ok := strings.Cut(w, "=")
			if !ok {
				t.Fatalf("%q: want field=value", line)
			}
			item[k] = strings.ReplaceAll(v, "%20", " ")
		}
		field, _, _ := strings.Cut(words[0], "=")
		res[field] = item
	}
	return res
}

// unsettableByPath returns the resources with attributes that can be unset, one
// for each menu (some menus have two names).
func unsettableByPath() map[string]*schema.Resource {
	res := map[string]*schema.Resource{}
	resources := Provider().ResourcesMap
	for _, name := range slices.Sorted(maps.Keys(resources)) {
		s := resources[name].Schema
		if path := s[MetaResourcePath].Default.(string); res[path] == nil && len(unsettableAttributes(s)) > 0 {
			res[path] = resources[name]
		}
	}
	return res
}

// Each attribute that a read can clear has a value TestAccUnsettableFields
// tries on a router, and each line of the tables an attribute.
func TestUnsettableFieldsTables(t *testing.T) {
	staticTestSetVersion(t)
	resources := unsettableByPath()
	for path, r := range resources {
		if unsettableNotTested[path] != "" {
			continue
		}
		menu, ok := unsettableMenus[path]
		if !ok {
			t.Errorf("%s: no item in unsettableMenus to try its attributes on", path)
			continue
		}
		fields := parseUnsettableFields(t, menu.fields)
		for name, field := range unsettableAttributes(r.Schema) {
			if name != KeyComment && !slices.Contains(unreadableFields[path], field) && !slices.ContainsFunc(slices.Collect(maps.Keys(fields)), func(f string) bool {
				top, _, _ := strings.Cut(f, ".")
				return top == field
			}) {
				t.Errorf("%s: no value of %s (%s) in unsettableMenus", path, field, name)
			}
		}
	}
	for path, fields := range unsettableFields {
		r, ok := resources[path]
		if !ok {
			t.Errorf("%s: in unsettableFields, but no resource has this path", path)
			continue
		}
		known := slices.Collect(maps.Values(unsettableAttributes(r.Schema)))
		for _, f := range fields {
			if !slices.Contains(known, f) {
				t.Errorf("%s: %s of unsettableFields is no settable attribute", path, f)
			}
		}
	}
	for path := range unsettableMenus {
		if resources[path] == nil {
			t.Errorf("%s: in unsettableMenus, but it has nothing to clear", path)
		}
	}
}

// Every field a read can clear is reported while it has a value, over both
// transports and on every release, and its attribute is empty after somebody
// unset it on the router.
func TestAccUnsettableFields(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	resources := unsettableByPath()
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			defer closeClient()
			for _, path := range slices.Sorted(maps.Keys(unsettableMenus)) {
				r, ok := resources[path]
				if !ok {
					continue
				}
				t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
					testUnsettableMenu(t, c, path, r.Schema)
				})
			}
		})
	}
}

func testUnsettableMenu(t *testing.T, c Client, path string, s map[string]*schema.Schema) {
	menu, image := unsettableMenus[path], os.Getenv("ROS_TEST_CONTAINER_FILE")
	items, err := ReadItems(nil, path, c)
	if err != nil {
		if strings.Contains(err.Error(), "no such command") {
			t.Skip("not on this router")
		}
		t.Fatal(err)
	}
	// A virtual router has the WiFi menus, but no radio.
	if master, ok := menu.item["master-interface"]; ok && !slices.ContainsFunc(*items, func(item MikrotikItem) bool {
		return item["name"] == master
	}) {
		t.Skipf("no interface %s on this router", master)
	}
	// The interfaces, VRFs and VETHs share their names: another one for each tree of menus.
	tree, _, _ := strings.Cut(path[1:], "/")
	own := func(item MikrotikItem) MikrotikItem {
		res := MikrotikItem{}
		for k, v := range item {
			res[k] = strings.ReplaceAll(v, "t047", "t047"+strings.ReplaceAll(tree, "-", ""))
		}
		return res
	}
	add := func(path string, item MikrotikItem) string {
		res, err := CreateItem(t.Context(), own(item), path, c)
		if err != nil {
			t.Fatalf("adding %s %v: %v", path, item, err)
		}
		id := res.GetID(Id)
		t.Cleanup(func() {
			if err := DeleteItem(&ItemId{Id, id}, path, c); err != nil {
				t.Errorf("removing %s %s: %v", path, id, err)
			}
		})
		return id
	}
	item := maps.Clone(menu.item)
	if path == "/container" {
		if image == "" {
			t.Skip("needs device-mode container and ROS_TEST_CONTAINER_FILE")
		}
		item["file"] = image
	}
	for _, need := range menu.needs {
		add(need.path, need.item)
	}
	id := add(path, item)
	read := func() MikrotikItem {
		res, err := ReadItems(&ItemId{Id, id}, path, c)
		if err != nil || len(*res) != 1 {
			t.Fatalf("reading %s %s: %v (%v)", path, id, res, err)
		}
		return (*res)[0]
	}
	if path == "/container" { // it can be changed only when the image is unpacked
		for start := time.Now(); !BoolFromMikrotikJSON(read()["stopped"]); time.Sleep(time.Second) {
			if time.Since(start) > 2*time.Minute {
				t.Fatalf("the container is not ready: %v", read())
			}
		}
	}

	d := (&schema.Resource{Schema: s}).TestResourceData()
	d.SetId(id)
	refresh := func() MikrotikItem {
		item := read()
		if diags := MikrotikResourceDataToTerraform(maps.Clone(item), s, d); diags.HasError() {
			t.Fatalf("%s: %v", path, diags)
		}
		return item
	}
	reports := func(item MikrotikItem, field string) bool {
		for k := range item {
			if k == field || strings.HasPrefix(k, field+".") {
				return true
			}
		}
		return false
	}
	write := func(item MikrotikItem) error {
		_, err := UpdateItem(&ItemId{Id, id}, path, own(item), c)
		return err
	}
	attributes := map[string]string{}
	for name, field := range unsettableAttributes(s) {
		attributes[field] = name
	}

	fields := parseUnsettableFields(t, menu.fields)
	if _, ok := attributes[KeyComment]; ok {
		fields[KeyComment] = MikrotikItem{KeyComment: "t047"}
	}
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		top, _, _ := strings.Cut(field, ".")
		name, ok := attributes[top]
		if !ok {
			continue // a firewall matcher this menu does not have
		}
		if min := minVersionAttributes[path][name]; min != "" && !testCheckMinVersion(t, min) {
			continue
		}
		if err := write(fields[field]); err != nil {
			t.Errorf("%s: setting %v: %v", path, fields[field], err)
			continue
		}
		if item := refresh(); !reports(item, field) {
			t.Errorf("%s: RouterOS took %v and does not report %s: %v", path, fields[field], field, item)
		}
		if v, ok := d.GetOk(name); !ok || hasNoValue(v) {
			t.Errorf("%s: %s is %v after setting %v", path, name, v, fields[field])
		}

		unset, base := MikrotikItem{}, MikrotikItem{}
		for k := range fields[field] {
			unset["!"+k] = ""
			if v, ok := menu.item[k]; ok {
				base[k] = v
			}
		}
		if field == KeyComment {
			unset = MikrotikItem{KeyComment: ""}
		}
		if err := write(unset); err != nil {
			t.Errorf("%s: %v: %v", path, unset, err)
			continue
		}
		if item := refresh(); reports(item, top) {
			t.Logf("%s: %s reported also after the unset: %v", path, top, item[top])
		} else if v, ok := d.GetOk(name); ok && !hasNoValue(v) {
			t.Errorf("%s: %s is still %v in the state after the unset", path, name, v)
		}
		if len(base) > 0 {
			if err := write(base); err != nil {
				t.Errorf("%s: %v: %v", path, base, err)
			}
		}
	}
	// What RouterOS takes and does not report stays in the state.
	for field, values := range unreportedValues[path] {
		for _, v := range values {
			if err := write(MikrotikItem{field: v}); err != nil {
				t.Errorf("%s: %s=%s: %v", path, field, v, err)
				continue
			}
			var state interface{} = v
			if s[attributes[field]].Type == schema.TypeSet {
				state = []interface{}{v}
			}
			if err := d.Set(attributes[field], state); err != nil {
				t.Fatal(err)
			}
			if item := refresh(); reports(item, field) {
				t.Logf("%s: RouterOS reports %s=%s by now: %q", path, field, v, item[field])
			} else if _, ok := d.GetOk(attributes[field]); !ok {
				t.Errorf("%s: %s=%s is gone from the state", path, field, v)
			}
		}
	}
}

// clearTest reads item into a state and returns what is left of it.
func clearTest(t *testing.T, r *schema.Resource, state map[string]interface{}, item MikrotikItem) *schema.ResourceData {
	t.Helper()
	// The state is the oldest level of a ResourceData, as in a refresh.
	old := r.TestResourceData()
	old.SetId("*1")
	for k, v := range state {
		if err := old.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	d := r.Data(old.State())
	if diags := MikrotikResourceDataToTerraform(item, r.Schema, d); diags.HasError() {
		t.Fatal(diags)
	}
	return d
}

func TestClearUnsetFields(t *testing.T) {
	staticTestSetVersion(t)
	tests := []struct {
		name     string
		resource *schema.Resource
		state    map[string]interface{}
		item     MikrotikItem
		cleared  []string
		kept     []string
	}{
		{"matchers of a firewall rule", ResourceIPFirewallFilter(),
			map[string]interface{}{"chain": "input", "action": "reject", "reject_with": "icmp-host-prohibited",
				"connection_state": []interface{}{"new"}, "dst_port": []interface{}{"!80", "!443"}, "dscp": "0", "comment": "c"},
			MikrotikItem{".id": "*1", "chain": "input", "action": "reject"},
			[]string{"connection_state", "dst_port", "dscp", "comment"},
			// RouterOS cannot unset reject-with and leaves it out in other cases.
			[]string{"chain", "action", "reject_with"}},
		{"what the reply has stays", ResourceIPFirewallFilter(),
			map[string]interface{}{"connection_state": []interface{}{"new"}, "dst_port": []interface{}{"80"}, "comment": "c"},
			MikrotikItem{".id": "*1", "connection-state": "new", "dst-port": "80", "comment": "c"},
			nil, []string{"connection_state", "dst_port", "comment"}},
		{"the API answers an update with nothing", ResourceIPFirewallFilter(),
			map[string]interface{}{"connection_state": []interface{}{"new"}, "comment": "c"}, MikrotikItem{},
			nil, []string{"connection_state", "comment"}},
		{"a number, a bool and read-only attributes", ResourceRoutingOspfInterface(),
			map[string]interface{}{"area": "a", "instance_id": 5, "auth_id": 3, "use_bfd": true, "passive": true, "cost": 7,
				"priority": 9, "type": "ptp", "dead_interval": "50s", "state": "dr"},
			MikrotikItem{".id": "*1", "area": "a"},
			[]string{"instance_id", "auth_id", "use_bfd", "passive"},
			[]string{"area", "cost", "priority", "type", "dead_interval", "state"}},
		{"a secret that is gone", ResourceInterfaceGre(),
			map[string]interface{}{"name": "g", "ipsec_secret": "s", "keepalive": "10s,10"}, MikrotikItem{".id": "*1", "name": "g"},
			[]string{"ipsec_secret", "keepalive"}, []string{"name"}},
		{"a secret of a menu without unset", ResourceUser(),
			map[string]interface{}{"name": "u", "group": "read", "password": "s", "comment": "c"},
			MikrotikItem{".id": "*1", "name": "u", "group": "read"}, []string{"comment"}, []string{"password"}},
		{"maps", ResourceWifiConfiguration(),
			map[string]interface{}{"name": "w", "channel": map[string]interface{}{"config": "c"},
				"security": map[string]interface{}{"config": "s"}},
			MikrotikItem{".id": "*1", "name": "w", "security": "s"}, []string{"channel"}, []string{"security"}},
		{"values RouterOS does not report", ResourceInterfaceVxlan(),
			map[string]interface{}{"name": "x", "vni": 1, "group": "0.0.0.0", "local_address": "192.0.2.1"},
			MikrotikItem{".id": "*1", "name": "x", "vni": "1"}, []string{"local_address"}, []string{"group"}},
		{"a list RouterOS reports nothing of", ResourceIpHotspotWalledGarden(),
			map[string]interface{}{"dst_port": []interface{}{"0"}, "path": "/a"}, MikrotikItem{".id": "*1"},
			[]string{"path"}, []string{"dst_port"}},
		{"a comment RouterOS never reports", ResourceIPv6NeighborDiscovery(),
			map[string]interface{}{"interface": "e", "comment": "c", "dns": []interface{}{"2001:db8::1"}},
			MikrotikItem{".id": "*1", "interface": "e"}, []string{"dns"}, []string{"comment"}},
		{"hardware nobody can try", ResourceInterfaceEthernetSwitchRule(),
			map[string]interface{}{"switch": "s", "comment": "c", "dst_port": 80}, MikrotikItem{".id": "*1", "switch": "s"},
			nil, []string{"comment", "dst_port"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := clearTest(t, tt.resource, tt.state, tt.item)
			for _, name := range tt.cleared {
				if v, ok := d.GetOk(name); ok {
					t.Errorf("%s = %v, want no value", name, v)
				}
			}
			for _, name := range tt.kept {
				if _, ok := d.GetOk(name); !ok {
					t.Errorf("%s is gone, want %v", name, tt.state[name])
				}
			}
		})
	}
}

// A block goes when RouterOS reports none of its fields, unless all it had was
// empty: the configuration may say so, and RouterOS reports no empty field.
func TestClearUnsetBlocks(t *testing.T) {
	staticTestSetVersion(t)
	r := ResourceRoutingBgpConnection()
	item := MikrotikItem{".id": "*1", "name": "b", "local.role": "ebgp"}
	for want, output := range map[int]map[string]interface{}{
		0: {"filter_chain": "out"},
		1: {"filter_chain": "", "no_client_to_client_reflection": false},
	} {
		d := clearTest(t, r, map[string]interface{}{"name": "b",
			"local": []interface{}{map[string]interface{}{"role": "ebgp"}}, "output": []interface{}{output}}, item)
		if got := len(d.Get("output").([]interface{})); got != want {
			t.Errorf("output %v: %d blocks, want %d", output, got, want)
		}
		if got := len(d.Get("local").([]interface{})); got != 1 {
			t.Errorf("local: %d blocks, want 1", got)
		}
	}
}

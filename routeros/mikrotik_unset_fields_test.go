package routeros

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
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
		{"CAPsMAN access list", "routeros_capsman_access_list.t", "/caps-man/access-list", `
resource "routeros_capsman_access_list" "t" {
  action      = "accept"
  interface   = "all"
  ssid_regexp = "t047"
  time        = "1h-2h,mon"
  vlan_id     = 7
  disabled    = true
}`, map[string]string{"interface": "all", "ssid-regexp": "t047", "time": "1h-2h,mon", "vlan-id": "7"}},
		{"CAPsMAN configuration, a map", "routeros_capsman_configuration.t", "/caps-man/configuration", `
resource "routeros_capsman_channel" "t" {
  name = "t047"
  band = "2ghz-b/g/n"
}
resource "routeros_capsman_configuration" "t" {
  name    = "t047"
  ssid    = "t047"
  channel = { config = routeros_capsman_channel.t.name }
}`, map[string]string{"channel": "t047", "ssid": "t047"}},
		{"access list of the old wireless package", "routeros_interface_wireless_access_list.t", "/interface/wireless/access-list", `
resource "routeros_interface_wireless_access_list" "t" {
  time     = "1h-2h,mon"
  disabled = true
}`, map[string]string{"time": "1h-2h,mon"}},
	}
	for _, tt := range tests {
		for _, name := range testNames {
			t.Run(tt.name+"/"+name, func(t *testing.T) {
				if os.Getenv(resource.EnvTfAcc) != "" && wirelessMenu(tt.path) {
					testSkipWithoutMenu(t, tt.path)
				}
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
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(tt.path, tt.address[:len(tt.address)-2]),
					Steps:                    steps,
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
	"/ip/ssh/known-hosts": "the menu has no set, so nobody can remove the comment of an item",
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

// topField is the field of the attribute that a field is in: the menus of BGP have a block for
// local.address and local.role, and those of IS-IS an attribute for each.
func topField(field string, settable []string) string {
	if slices.Contains(settable, field) {
		return field
	}
	top, _, _ := strings.Cut(field, ".")
	return top
}

func TestTopField(t *testing.T) {
	settable := []string{"local", "l1.redistribute", "l1.lsp-max-age", "comment"}
	for field, want := range map[string]string{
		"local.address": "local", "l1.redistribute": "l1.redistribute", "comment": "comment", "l2.redistribute": "l2",
	} {
		if got := topField(field, settable); got != want {
			t.Errorf("%s: %q, want %q", field, got, want)
		}
	}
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
	RouterOSVersion = "7.26" // the newest has every field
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
		clearable := slices.Collect(maps.Values(unsettableAttributes(r.Schema)))
		settable := slices.Collect(maps.Values(attributeFields(r.Schema)))
		for sample := range fields {
			top := topField(sample, settable)
			// The firewall menus share their samples, and each has some of the matchers.
			shared := strings.Contains(path, "/firewall/") && !slices.Contains(settable, top)
			if !slices.Contains(clearable, top) && !shared {
				t.Errorf("%s: unsettableMenus has a value of %s, and no read clears it: is it missing from unsettableFields?", path, sample)
			}
		}
		for name, field := range unsettableAttributes(r.Schema) {
			if name != KeyComment && !slices.ContainsFunc(slices.Collect(maps.Keys(fields)), func(f string) bool {
				return topField(f, settable) == field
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
		if resources[path] == nil && unreportedValues[path] == nil {
			t.Errorf("%s: in unsettableMenus, but it has nothing to clear", path)
		}
	}
}

// notCleared are the settable fields RouterOS offers to unset that no read
// clears, and why.
var notCleared = map[string]struct {
	why    string
	fields []string
}{
	"/caps-man/datapath":  {"no test router has an OpenFlow switch", []string{"openflow-switch"}},
	"/container":          {"RouterOS ignores a change or refuses it (the unset, and any for a container without one), and always reports it", []string{"layer-dir"}},
	"/interface/ethernet": {"no test router has them", []string{"power-cycle-ping-address", "power-cycle-ping-timeout", "sfp-shutdown-temperature"}},
	"/interface/wifi":     {"RouterOS refuses the unset", []string{"master-interface", "mld-name"}},
	"/routing/table":      {"the resource reads this flag itself", []string{"fib"}},
	"/system/leds": {"new in 7.26rc4 and not measured: a CHR has no LEDs, and no router with LEDs runs that release",
		[]string{"color"}},
}

// refusedUnset are the fields that RouterOS offers to unset, and then says that they must be
// specified or configured: nobody can take them away on the router.
var refusedUnset = map[string][]string{
	"/routing/filter/select-rule":      {"chain"},
	"/routing/isis/interface-template": {"interfaces"},
}

// clearedAnyway are the fields a read clears on a release that does not offer
// to unset them, and why that is right.
var clearedAnyway = map[string]string{
	"/interface/wifi/network datapath.openflow-switch": "a router without the package openflow does not have it",
	// Seen by TestAccUnsettableFields. 7.24.8 takes set !client-listen-port, too, and keeps the port.
	"/interface/wireguard/peers client-listen-port": "7.24.8 reports it when it has a value",
}

// unsetDir has what "<menu>/unset value-name=" completes to on a release, for
// the menus of the resources: "<menu> field,field". A name with a dash is of a
// real router, which has menus a CHR lacks.
const unsetDir = "../tools/schema_changes/unset"

const syntaxDir = "../tools/schema_changes/syntax"

func readUnsetFile(t *testing.T, file string) map[string][]string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	res := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		path, fields, ok := strings.Cut(line, " ")
		if !ok {
			t.Fatalf("%s: %q: want a menu and its fields", file, line)
		}
		res[path] = strings.Split(fields, ",")
	}
	return res
}

// missingUnsettable returns the fields RouterOS offers to unset, and that an
// attribute has, that no read clears and notCleared does not name: for each
// menu, one line.
func missingUnsettable(completions map[string][]string) []string {
	missing := map[string][]string{}
	for _, r := range Provider().ResourcesMap {
		path := r.Schema[MetaResourcePath].Default.(string)
		if slices.Contains(uncheckedMenus, path) || strings.HasPrefix(path, "/interface/ethernet/switch/") {
			continue
		}
		cleared := unsettableAttributes(r.Schema)
		settable := slices.Collect(maps.Values(attributeFields(r.Schema)))
		for name, field := range attributeFields(r.Schema) {
			_, never := unreportedValues[path][field]
			if _, ok := cleared[name]; ok || never || slices.Contains(notCleared[path].fields, field) {
				continue
			}
			if slices.ContainsFunc(completions[path], func(f string) bool { return topField(f, settable) == field }) {
				missing[path] = append(missing[path], field)
			}
		}
	}
	var lines []string
	for _, path := range slices.Sorted(maps.Keys(missing)) {
		slices.Sort(missing[path])
		lines = append(lines, wrapFields(path, slices.Compact(missing[path]))...)
	}
	return lines
}

// wrapFields returns "<menu> field field" in as many lines as it takes for none
// to be cut in the log of a CI job, which has 400 characters for a line.
func wrapFields(path string, fields []string) []string {
	lines := []string{path}
	for _, f := range fields {
		if l := lines[len(lines)-1]; len(l)+len(f) > 300 && l != path {
			lines = append(lines, path)
		}
		lines[len(lines)-1] += " " + f
	}
	return lines
}

// unsetFileVersion returns the release a file of unsetDir is of.
func unsetFileVersion(file string) string {
	v, _, _ := strings.Cut(strings.TrimSuffix(filepath.Base(file), ".txt"), "-")
	return numericRouterOSVersion(v)
}

// testSkipWithoutMenu skips a test on a router that does not have the menu.
func testSkipWithoutMenu(t *testing.T, path string) {
	t.Helper()
	testRequireTestRouter(t)
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	if _, err := ReadItems(nil, path, c); err != nil {
		if strings.Contains(err.Error(), "no such command") {
			t.Skipf("no %s on this router", path)
		}
		t.Fatal(err)
	}
}

// wirelessMenu tells whether a menu is of the package wireless, which a router
// with WiFi 6 does not have.
func wirelessMenu(path string) bool {
	return strings.HasPrefix(path, "/caps-man/") || strings.HasPrefix(path, "/interface/wireless/")
}

// clearedNotOffered returns, for each menu, one line with the fields a read
// clears and this release cannot unset: one of them may be missing from the
// reply for another reason. The menus of the package wireless count only on a
// router that has it.
func clearedNotOffered(completions map[string][]string) []string {
	var lines []string
	wireless := false
	for path, fields := range completions {
		wireless = wireless || wirelessMenu(path) && len(fields) > 0
	}
	resources := unsettableByPath()
	for _, path := range slices.Sorted(maps.Keys(resources)) {
		if wirelessMenu(path) && !wireless {
			continue
		}
		var fields []string
		settable := slices.Collect(maps.Values(attributeFields(resources[path].Schema)))
		for name, field := range unsettableAttributes(resources[path].Schema) {
			if name != KeyComment && clearedAnyway[path+" "+field] == "" && !slices.ContainsFunc(completions[path], func(f string) bool { return topField(f, settable) == field }) {
				fields = append(fields, field)
			}
		}
		if len(fields) > 0 {
			slices.Sort(fields)
			lines = append(lines, wrapFields(path, fields)...)
		}
	}
	return lines
}

// checkCompletions returns what is wrong with the table for a router with
// these completions, whether its release has a file or not.
func checkCompletions(completions map[string][]string) []string {
	if len(slices.Concat(slices.Collect(maps.Values(completions))...)) == 0 {
		return []string{"RouterOS offers no field of any menu to unset: does it still answer /console/inspect like this?"}
	}
	var wrong []string
	for _, l := range missingUnsettable(completions) {
		wrong = append(wrong, "can be unset, and neither unsettableFields nor notCleared has it: "+l)
	}
	for _, l := range clearedNotOffered(completions) {
		wrong = append(wrong, "a read clears it, and this release does not offer to unset it: "+l)
	}
	return wrong
}

func TestCheckCompletions(t *testing.T) {
	staticTestSetVersion(t)
	if got := checkCompletions(map[string][]string{"/ip/route": nil}); len(got) != 1 || !strings.Contains(got[0], "no field of any menu") {
		t.Errorf("an empty answer: %q", got)
	}
	completions := readUnsetFile(t, unsetDir+"/7.25.3.txt")
	if got := checkCompletions(completions); len(got) != 0 {
		t.Errorf("7.25.3: %q", got)
	}
	completions["/ip/route"] = slices.DeleteFunc(completions["/ip/route"], func(f string) bool { return f == "distance" })
	completions["/ip/route"] = append(completions["/ip/route"], "dst-address")
	if got := strings.Join(checkCompletions(completions), "\n"); strings.Count(got, "\n") != 1 ||
		!strings.Contains(got, "nor notCleared has it: /ip/route dst-address") || !strings.Contains(got, "offer to unset it: /ip/route distance") {
		t.Errorf("distance gone and dst-address new: %q", got)
	}
	completions = readUnsetFile(t, unsetDir+"/7.25.3.txt")
	delete(completions, "/caps-man/rates")
	if got := checkCompletions(completions); len(got) != 1 || !strings.Contains(got[0], "offer to unset it: /caps-man/rates") {
		t.Errorf("the package wireless without the rates of CAPsMAN: %q", got)
	}
	maps.DeleteFunc(completions, func(path string, _ []string) bool { return wirelessMenu(path) })
	if got := checkCompletions(completions); len(got) != 0 {
		t.Errorf("no package wireless: %q", got)
	}
}

// The table has every field RouterOS offers to unset, and no other.
func TestUnsettableFieldsComplete(t *testing.T) {
	staticTestSetVersion(t)
	files, err := filepath.Glob(unsetDir + "/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatalf("no files in %s: %v", unsetDir, err)
	}
	// Each release with a syntax dump has a file.
	dumps, err := filepath.Glob(syntaxDir + "/*.json")
	if err != nil || len(dumps) == 0 {
		t.Fatalf("no syntax dumps: %v", err)
	}
	for _, dump := range dumps {
		version := strings.TrimSuffix(filepath.Base(dump), ".json")
		if file := filepath.Join(unsetDir, version+".txt"); !strings.Contains(version, "-") && !slices.Contains(files, file) {
			t.Errorf("no %s: TestAccUnsetCompletions prints what is in it", file)
		}
	}
	offered := map[string]bool{}
	for _, file := range files {
		RouterOSVersion = unsetFileVersion(file)
		completions := readUnsetFile(t, file)
		for _, l := range checkCompletions(completions) {
			t.Errorf("%s: %s", filepath.Base(file), l)
		}
		for path, fields := range completions {
			for _, f := range fields {
				top, _, _ := strings.Cut(f, ".")
				offered[path+" "+f], offered[path+" "+top] = true, true
			}
		}
	}
	for path, fields := range unsettableFields {
		for _, f := range fields {
			if !offered[path+" "+f] {
				t.Errorf("%s: %s of unsettableFields: no release offers to unset it", path, f)
			}
		}
	}
	for f := range clearedAnyway {
		if !offered[f] {
			t.Errorf("%s of clearedAnyway: no release offers to unset it", f)
		}
	}
	for path, n := range notCleared {
		if len(n.fields) == 0 {
			t.Errorf("%s of notCleared has no fields", path)
		}
		for _, f := range n.fields {
			if !offered[path+" "+f] {
				t.Errorf("%s: %s of notCleared: no release offers to unset it", path, f)
			}
		}
	}
}

// What the router of the test offers to unset is what the file of its release
// says, and the table has it.
func TestAccUnsetCompletions(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	completions := map[string][]string{}
	for _, r := range Provider().ResourcesMap {
		path := r.Schema[MetaResourcePath].Default.(string)
		if _, ok := completions[path]; ok || !strings.HasPrefix(path, "/") {
			continue
		}
		reply, err := c.(*ApiClient).run([]string{"/console/inspect", "=request=completion",
			"=path=" + strings.ReplaceAll(path[1:], "/", ",") + ",unset,value-name"})
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		completions[path] = nil
		for _, sen := range reply.Re {
			if f := sen.Map["completion"]; reFieldName.MatchString(f) {
				completions[path] = append(completions[path], f)
			}
		}
		slices.Sort(completions[path])
	}
	resources, err := ReadItems(nil, "/system/resource", c)
	if err != nil || len(*resources) != 1 {
		t.Fatalf("/system/resource: %v (%v)", resources, err)
	}
	version, _, _ := strings.Cut((*resources)[0]["version"], " ") // with the rc

	file, differs := filepath.Join(unsetDir, version+".txt"), t.Errorf
	if os.Getenv("ROS_HARDWARE") != "" {
		files, _ := filepath.Glob(filepath.Join(unsetDir, version+"-*.txt"))
		if len(files) != 1 {
			t.Skipf("%d files of real routers with RouterOS %s", len(files), version)
		}
		file = files[0]
	} else if _, err := os.Stat(file); err != nil {
		// A new release is no error by itself: checkCompletions says if the table fits it.
		differs = t.Logf
		t.Logf("no %s; the differences to the newest file follow", file)
		files, _ := filepath.Glob(unsetDir + "/*.txt")
		file = files[len(files)-1]
	}
	want := readUnsetFile(t, file)
	for _, path := range slices.Sorted(maps.Keys(completions)) {
		var diff []string
		for _, f := range completions[path] {
			if !slices.Contains(want[path], f) {
				diff = append(diff, "+"+f)
			}
		}
		for _, f := range want[path] {
			if p := fieldsOfPackages[path]; f == p.field && !slices.Contains(completions[path], f) {
				if _, err := ReadItems(nil, p.menu, c); err != nil {
					t.Logf("%s: %s is not compared, as this router has no %s", path, f, p.menu)
					continue
				}
			}
			if !slices.Contains(completions[path], f) {
				diff = append(diff, "-"+f)
			}
		}
		if len(diff) == len(want[path]) && len(completions[path]) == 0 && len(diff) > 0 {
			diff = []string{"-*"}
		}
		if len(diff) > 0 {
			for _, l := range wrapFields(path, diff) {
				differs("%s: %s", filepath.Base(file), l)
			}
		}
	}
	for _, l := range checkCompletions(completions) {
		t.Error(l)
	}
}

var reFieldName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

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
			t.Cleanup(closeClient)
			low := testUserWithoutSensitive(t, c, "read,api,rest-api")
			for _, path := range slices.Sorted(maps.Keys(unsettableMenus)) {
				r, ok := resources[path]
				if !ok || path == "/container" {
					continue
				}
				t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
					testUnsettableMenu(t, c, low, path, r.Schema)
				})
			}
		})
	}
}

// notAllFields are the menus that the tests with every field and every word leave out: a
// container needs an image, and an app or a rule of the reverse proxy would be turned on, which
// loads images, or opens the port that the test can come in by.
var notAllFields = []string{"/app", "/container", "/ip/reverse-proxy"}

// A field that RouterOS takes and hides because of another field must not be
// cleared: a routing rule has a realm with every action, and reports it with
// lookup only. This writes each field a read can clear together with each word
// of each field that has a fixed set of them. It takes ten minutes and more, so it
// needs ROS_TEST_ALL_PAIRS. A field it finds goes into reportedWith or
// unreportedValues, and into TestAccHiddenFields, which always runs.
func TestAccUnsettableFieldsDepending(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	if os.Getenv("ROS_TEST_ALL_PAIRS") == "" {
		t.Skip("set ROS_TEST_ALL_PAIRS=1 to try all pairs of fields")
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	resources, pairs, start := unsettableByPath(), 0, time.Now()
	for _, path := range slices.Sorted(maps.Keys(unsettableMenus)) {
		r, ok := resources[path]
		if !ok || slices.Contains(notAllFields, path) {
			continue
		}
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			pairs += testDependingFields(t, c, path, unsettableMenus[path], r.Schema)
		})
		// The version of an instance decides, too, and that is another item.
		if menu, ok := withOSPFv3(unsettableMenus[path]); ok {
			t.Run(strings.ReplaceAll(path[1:], "/", ".")+".v3", func(t *testing.T) {
				pairs += testDependingFields(t, c, path, menu, r.Schema)
			})
		}
	}
	t.Logf("%d pairs in %s", pairs, time.Since(start).Round(time.Second))
}

// The fields that are hidden because of another one, as TestAccUnsettableFieldsDepending
// found them: RouterOS keeps the value, does not report it with one word of the
// other field, and has it again with another word.
func TestAccHiddenFields(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	for _, tt := range []struct{ path, field, value, by, hides, shows string }{
		{"/ip/dhcp-relay", "relay-info-remote-id", "x", "add-relay-info", "no", "yes"},
		{"/ip/hotspot/user/profile", "mac-cookie-timeout", "5d", "add-mac-cookie", "no", "yes"},
		{"/routing/rule", "realm", "7", "action", "drop", "lookup"},
	} {
		t.Run(strings.ReplaceAll(tt.path[1:], "/", "."), func(t *testing.T) {
			values, ok := unreportedValues[tt.path][tt.field]
			with, some := reportedWith[tt.path][tt.field]
			if (!ok || values != nil) && (!some || slices.Contains(with.values, tt.hides) || !slices.Contains(with.values, tt.shows)) {
				t.Errorf("a read clears %s", tt.field)
			}
			u := addUnsettableItem(t, c, tt.path, unsettableMenus[tt.path])
			for _, step := range []struct {
				item MikrotikItem
				want string
			}{
				{MikrotikItem{tt.field: tt.value}, tt.value},
				{MikrotikItem{tt.by: tt.hides}, ""},
				{MikrotikItem{tt.by: tt.shows}, tt.value},
			} {
				if _, err := UpdateItem(&ItemId{Id, u.id}, tt.path, step.item, c); err != nil {
					t.Fatalf("%v: %v", step.item, err)
				}
				if got := u.read()[tt.field]; got != step.want {
					t.Errorf("after %v: %s is %q, want %q", step.item, tt.field, got, step.want)
				}
			}
		})
	}
}

// withOSPFv3 returns the menu with an OSPF instance of version 3, if it needs one.
func withOSPFv3(menu unsettableMenu) (unsettableMenu, bool) {
	needs, ok := slices.Clone(menu.needs), false
	for i, need := range needs {
		if need.path == "/routing/ospf/instance" {
			needs[i].item, ok = maps.Clone(need.item), true
			needs[i].item["version"] = "3"
		}
	}
	menu.needs = needs
	return menu, ok
}

// protocols are the words of a field that names a protocol which can matter to
// other fields.
var protocols = map[string][]string{
	"protocol":     {"tcp", "udp", "icmp", "icmpv6", "gre", "ipsec-esp"},
	"ip-protocol":  {"tcp", "udp", "icmp", "icmpv6", "gre"},
	"mac-protocol": {"ip", "ipv6", "arp", "vlan", "length", "802.2", "pppoe"},
}

// decidingNeeds are the words that RouterOS takes only with other values, or
// with a number of their own: "field=word" and what to write with it. The ones
// under "" are the same in every menu.
var decidingNeeds = map[string]map[string]MikrotikItem{
	"": {
		"hop-limit=equal":        {"hop-limit": "equal:64"},
		"hop-limit=greater-than": {"hop-limit": "greater-than:64"},
		"hop-limit=less-than":    {"hop-limit": "less-than:64"},
		"hop-limit=not-equal":    {"hop-limit": "not-equal:64"},
		"ipsec-policy=in":        {"ipsec-policy": "in,none"},
		"ipsec-policy=out":       {"ipsec-policy": "out,none"},
		"ttl=equal":              {"ttl": "equal:64"},
		"ttl=greater-than":       {"ttl": "greater-than:64"},
		"ttl=less-than":          {"ttl": "less-than:64"},
		"ttl=not-equal":          {"ttl": "not-equal:64"},
	},
	"/interface/bonding": {"link-monitoring=arp": {"arp-ip-targets": "192.0.2.1"}},
	"/interface/bridge": {
		"auto-mac=no":                    {"admin-mac": "02:00:00:00:01:09"},
		"forward-reserved-addresses=yes": {"protocol-mode": "none"},
		"protocol-mode=mstp":             {"vlan-filtering": "yes"},
	},
	"/interface/bridge/filter": {
		"arp-gratuitous=no": {"mac-protocol": "arp"}, "arp-gratuitous=yes": {"mac-protocol": "arp"},
		"ip-protocol=tcp": {"mac-protocol": "ip"}, "ip-protocol=udp": {"mac-protocol": "ip"},
		"ip-protocol=icmp": {"mac-protocol": "ip"}, "ip-protocol=gre": {"mac-protocol": "ip"},
		"ip-protocol=icmpv6": {"mac-protocol": "ipv6"},
	},
	"/interface/l2tp-client": {
		"l2tp-proto-version=l2tpv3-ip":  {"l2tpv3-circuit-id": "t047"},
		"l2tp-proto-version=l2tpv3-udp": {"l2tpv3-circuit-id": "t047"},
	},
	"/interface/l2tp-ether": {
		"unmanaged-mode=yes": {"local-address": "192.0.2.2", "local-tunnel-id": "1", "remote-tunnel-id": "2",
			"local-session-id": "3", "remote-session-id": "4"},
		"use-ipsec=yes": {"allow-fast-path": "no"},
	},
	"/interface/lte/apn": {"add-default-route=no": {"use-peer-dns": "no"}},
	"/interface/vrrp": {
		"authentication=ah":     {"version": "2", "password": "p"},
		"authentication=simple": {"version": "2", "password": "p"},
	},
	"/ip/dns/static": {
		"type=AAAA":  {"address": "2001:db8::1"},
		"type=CNAME": {"cname": "t047.example"},
		"type=MX":    {"mx-exchange": "t047.example", "mx-preference": "10"},
		"type=NS":    {"ns": "t047.example"},
		"type=SRV":   {"srv-target": "t047.example", "srv-port": "5060", "srv-priority": "1", "srv-weight": "2"},
	},
	"/ip/firewall/filter": {"action=tarpit": {"protocol": "tcp"}},
	"/ip/firewall/mangle": {
		"action=change-mss": {"new-mss": "1300", "protocol": "tcp", "tcp-flags": "syn"},
		"action=change-ttl": {"new-ttl": "set:5"},
		"new-ttl=decrement": {"action": "change-ttl", "new-ttl": "decrement:5"},
		"new-ttl=increment": {"action": "change-ttl", "new-ttl": "increment:5"},
		"new-ttl=set":       {"action": "change-ttl", "new-ttl": "set:5"},
	},
	"/ip/firewall/nat": {
		"action=dst-nat":                  {"to-addresses": "192.0.2.3"},
		"action=endpoint-independent-nat": {"to-addresses": "192.0.2.3", "protocol": "udp"},
		"action=netmap":                   {"to-addresses": "192.0.2.3"},
		"action=same":                     {"to-addresses": "192.0.2.3"},
		"action=src-nat":                  {"to-addresses": "192.0.2.3"},
		"randomise-ports=yes":             {"action": "endpoint-independent-nat", "to-addresses": "192.0.2.3", "protocol": "udp"},
	},
	// "ssl" is a certificate of the test router.
	"/ip/ipsec/identity": {
		"auth-method=digital-signature": {"certificate": "ssl"},
		"auth-method=eap":               {"eap-methods": "eap-mschapv2", "username": "t047", "password": "t047"},
		"match-by=certificate":          {"auth-method": "digital-signature", "certificate": "ssl", "remote-certificate": "ssl"},
	},
	"/ip/ipsec/proposal": {
		"enc-algorithms=aes-128-gcm":      {"auth-algorithms": ""},
		"enc-algorithms=aes-192-gcm":      {"auth-algorithms": ""},
		"enc-algorithms=aes-256-gcm":      {"auth-algorithms": ""},
		"enc-algorithms=chacha20poly1305": {"auth-algorithms": ""},
	},
	"/ipv6/firewall/mangle": {
		"action=change-mss":       {"new-mss": "1300", "protocol": "tcp", "tcp-flags": "syn"},
		"action=change-hop-limit": {"new-hop-limit": "set:5"},
		"new-hop-limit=decrement": {"action": "change-hop-limit", "new-hop-limit": "decrement:5"},
		"new-hop-limit=increment": {"action": "change-hop-limit", "new-hop-limit": "increment:5"},
		"new-hop-limit=set":       {"action": "change-hop-limit", "new-hop-limit": "set:5"},
	},
	"/ipv6/firewall/nat": {
		"action=dst-nat": {"to-address": "2001:db8::3/128"},
		"action=netmap":  {"to-address": "2001:db8::3/128"},
		"action=src-nat": {"to-address": "2001:db8::3/128"},
	},
	"/routing/ospf/interface": {"disabled=no": {"type": "broadcast", "interface": "ether4"}},
	"/snmp/community": {
		"security=authorized": {"authentication-password": "t047t047"},
		"security=private":    {"authentication-password": "t047t047", "encryption-password": "t047t047"},
	},
	"/tool/netwatch": {"type=dns": {"host": "example.com"}},
}

// neverAccepted are the fields that RouterOS refuses together with each word of
// each other field, so the search says nothing about them.
var neverAccepted = map[string][]string{}

// decidingFields returns the settable fields of a menu that may decide what
// RouterOS reports of the others, with their values: the ones with a fixed set
// of words, yes and no included, each word of a list of them, the flags, which
// have no value, and the protocols. Those of a block, such as local.role, too.
func decidingFields(dumps []syntaxKeywords, path string, s map[string]*schema.Schema) map[string][]string {
	res := map[string][]string{}
	for name, top := range attributeFields(s) {
		for field, ty := range sweepFields(dumps, path, top, s[name]) {
			if words, ok := protocols[field]; ok {
				res[field] = words
				continue
			}
			var words []string
			for _, d := range dumps {
				e, ok := d[path+" "+field]
				if !ok || len(e.Syntax) != 1 {
					continue
				}
				// A name of its own is of a number, an address or the items of the
				// router, or of a list of words: "dot1x|mac-auth[,AuthTypes*]".
				all, isList := strings.CutSuffix(fmt.Sprint(e.Syntax[0][3]), "[,"+fmt.Sprint(e.Syntax[0][2])+"*]")
				if fmt.Sprint(e.Syntax[0][2], e.Syntax[0][3]) != "" && !isList {
					continue
				}
				n := len(words)
				for _, w := range e.Completion {
					for _, word := range w {
						if !isList || slices.Contains(strings.Split(all, "|"), word) {
							words = append(words, word)
						}
					}
				}
				if len(words) == n && ty == schema.TypeBool && !isList {
					words = append(words, "")
				}
			}
			slices.Sort(words)
			if words = slices.Compact(words); len(words) > 1 || len(words) == 1 && words[0] == "" {
				res[field] = words
			}
		}
	}
	return res
}

// dependingFields returns the fields of a menu that a read can clear on this
// release, each with a value and what RouterOS wants to be set with it.
func dependingFields(t *testing.T, menu unsettableMenu, s map[string]*schema.Schema) map[string]MikrotikItem {
	fields := map[string]MikrotikItem{}
	settable := slices.Collect(maps.Values(attributeFields(s)))
	for name, top := range unsettableAttributes(s) {
		if name == KeyComment {
			fields[KeyComment] = MikrotikItem{KeyComment: "t047"}
			continue
		}
		for field, item := range parseUnsettableFields(t, menu.fields) {
			if topField(field, settable) == top {
				fields[field] = item
			}
		}
	}
	return fields
}

// withoutPairs are the menus where no field has a fixed set of words, so there
// is nothing to try with the comment.
var withoutPairs = []string{
	"/interface/list", "/ip/dhcp-client/option", "/ip/dhcp-server/option/sets", "/ip/firewall/layer7-protocol", "/ip/ipsec/policy/group",
	"/ip/pool", "/ipv6/dhcp-client/option", "/ipv6/dhcp-server/option", "/ipv6/dhcp-server/option/sets", "/ipv6/pool", "/ppp/l2tp-secret", "/system/ntp/key",
	"/user-manager/limitation", "/user/group",
}

// The search for hidden fields has something to try for each field that a read
// can clear, but for the ones of withoutPairs.
func TestUnsettableFieldsHavePairs(t *testing.T) {
	staticTestSetVersion(t)
	RouterOSVersion = "7.26" // the newest has every field
	dumps, resources := readSyntaxDumps(t), unsettableByPath()
	for _, path := range slices.Sorted(maps.Keys(unsettableMenus)) {
		r, ok := resources[path]
		if !ok || path == "/container" {
			continue
		}
		deciding, none := decidingFields(dumps, path, r.Schema), []string{}
		fields := dependingFields(t, unsettableMenus[path], r.Schema)
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			if !hasPairs(deciding, fields[field]) {
				none = append(none, field)
			}
		}
		if all := len(none) == len(fields); all != slices.Contains(withoutPairs, path) || !all && len(none) > 0 {
			t.Errorf("%s: %d of %d fields without a pair: %v", path, len(none), len(fields), none)
		}
	}
}

// hasPairs tells whether there is a field to try with the item.
func hasPairs(deciding map[string][]string, item MikrotikItem) bool {
	for by := range deciding {
		if _, ok := item[by]; !ok {
			return true
		}
	}
	return false
}

// oneOfFields returns the other fields of an ExactlyOneOf: RouterOS takes one of them for the one before.
func oneOfFields(s map[string]*schema.Schema, field string) (others []string) {
	names := attributeFields(s)
	for name, own := range names {
		if own != field {
			continue
		}
		for _, other := range s[name].ExactlyOneOf {
			if other != name {
				others = append(others, names[other])
			}
		}
	}
	return others
}

func testDependingFields(t *testing.T, c Client, path string, menu unsettableMenu, s map[string]*schema.Schema) (pairs int) {
	u := addUnsettableItem(t, c, path, menu)
	menu = u.menu
	fields := dependingFields(t, menu, s)
	first := u.read()
	for k, v := range first {
		first[k] = map[string]string{"true": "yes", "false": "no"}[v]
		if first[k] == "" {
			first[k] = v
		}
	}
	settable := slices.Collect(maps.Values(attributeFields(s)))
	// undo is what takes back the last write.
	undo := MikrotikItem{}
	write := func(fields MikrotikItem) bool {
		all, item, replaced := maps.Clone(undo), maps.Clone(fields), []string{}
		for k := range fields {
			for _, other := range oneOfFields(s, k) { // Some menus refuse two (/interface/vpls).
				if _, both := fields[other]; !both && first[other] != "" {
					item["!"+other], replaced = "", append(replaced, other)
				}
			}
		}
		for k := range fields {
			delete(all, "!"+k)
			for _, other := range oneOfFields(s, k) { // It goes by itself, and RouterOS takes the two in any order.
				delete(all, other)
				delete(all, "!"+other)
			}
		}
		maps.Copy(all, item)
		if _, err := UpdateItem(&ItemId{Id, u.id}, path, u.own(all), c); err != nil {
			if len(undo) == 0 {
				return false
			}
			// It may be the undo that does not go with the item.
			if _, err := UpdateItem(&ItemId{Id, u.id}, path, u.own(undo), c); err != nil {
				u.renew(t, c, path)
			}
			undo = MikrotikItem{}
			if _, err := UpdateItem(&ItemId{Id, u.id}, path, u.own(item), c); err != nil {
				return false
			}
		}
		undo = MikrotikItem{}
		for _, other := range replaced {
			undo[other] = first[other]
		}
		for k := range fields {
			if v, ok := first[k]; ok {
				undo[k] = v
			} else if k == KeyComment {
				undo[k] = ""
			} else {
				undo["!"+k] = ""
			}
		}
		return true
	}

	refused, accepted, start := []string{}, map[string]bool{}, time.Now()
	deciding := decidingFields(readSyntaxDumps(t), path, s)
	for _, by := range slices.Sorted(maps.Keys(deciding)) {
		hidden := map[string][]string{} // field: words of by
		for _, word := range deciding[by] {
			need := MikrotikItem{by: word}
			maps.Copy(need, decidingNeeds[""][by+"="+word])
			maps.Copy(need, decidingNeeds[path][by+"="+word])
			if !write(need) {
				// RouterOS may keep a part of a write it refuses, such as use-ipsec of an unmanaged
				// l2tp-ether, and refuse all that follow.
				u.renew(t, c, path)
				if undo = (MikrotikItem{}); !write(need) {
					refused = append(refused, by+"="+word)
				}
			}
			for _, field := range slices.Sorted(maps.Keys(fields)) {
				if _, ok := fields[field][by]; ok {
					continue // it needs a value of its own there
				}
				item := maps.Clone(need)
				maps.Copy(item, fields[field])
				if !write(item) {
					continue
				}
				pairs++
				accepted[field] = true
				top := topField(field, settable)
				shown := reports(u.read(), top)
				// RouterOS sets one after the other, and the API client sends them in any
				// order: once more with the word as the last one.
				if shown {
					last := MikrotikItem{by: need[by]}
					// Not hidden, but gone from the router without it.
					if slices.Contains(sentWithEveryUpdate[path], field) {
						maps.Copy(last, fields[field])
					}
					_, err := UpdateItem(&ItemId{Id, u.id}, path, u.own(last), c)
					shown = err != nil || reports(u.read(), top)
				}
				with, known := reportedWith[path][field]
				if !shown && (!known || SnakeToKebab(with.attribute) != by || slices.Contains(with.values, word)) {
					hidden[field] = append(hidden[field], word)
				}
			}
		}
		// The fields that are hidden by the same words, in one line.
		same := map[string][]string{}
		for _, field := range slices.Sorted(maps.Keys(hidden)) {
			words := strings.Join(hidden[field], ",")
			same[words] = append(same[words], field)
		}
		for _, words := range slices.Sorted(maps.Keys(same)) {
			for _, l := range wrapFields(path, same[words]) {
				t.Errorf("hidden with %s=%s: %s", by, words, l)
			}
		}
	}

	// Without this, a router that refuses every write would pass.
	never := []string{}
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		if !accepted[field] && hasPairs(deciding, fields[field]) && !slices.Contains(neverAccepted[path], field) {
			never = append(never, field)
		}
	}
	if len(never) > 0 {
		t.Errorf("refused with every word of every other field: %s", strings.Join(wrapFields(path, never), "\n"))
	}

	// One field after the other, for one that hides another by having a value.
	// Each write has all of them, as an update of the provider.
	write(MikrotikItem{})
	undo = MikrotikItem{}
	set := MikrotikItem{}
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		item := maps.Clone(set)
		if slices.ContainsFunc(slices.Collect(maps.Keys(fields[field])), func(k string) bool {
			v, ok := set[k]
			return ok && v != fields[field][k] || slices.ContainsFunc(oneOfFields(s, k), func(other string) bool { return set[other] != "" })
		}) {
			continue
		}
		maps.Copy(item, fields[field])
		if _, err := UpdateItem(&ItemId{Id, u.id}, path, u.own(item), c); err != nil {
			continue
		}
		set = item
		got := u.read()
		for _, k := range slices.Sorted(maps.Keys(set)) {
			if top := topField(k, settable); fields[k] != nil && !reports(got, top) {
				t.Errorf("hidden next to %s: %s %s", field, path, k)
				delete(set, k)
			}
		}
	}
	t.Logf("%s: %d pairs in %s, %d fields; refused alone: %v", path, pairs, time.Since(start).Round(time.Millisecond), len(fields), refused)
	return pairs
}

// The same for a container, on its own for make check-container: the routers of
// the other tests have no device-mode container.
func TestAccUnsettableContainerFields(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	if os.Getenv("ROS_TEST_CONTAINER_FILE") == "" {
		t.Skip("needs device-mode container and ROS_TEST_CONTAINER_FILE")
	}
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			low := testUserWithoutSensitive(t, c, "read,api,rest-api")
			t.Run("container", func(t *testing.T) { testUnsettableMenu(t, c, low, "/container", ResourceContainer().Schema) })
			t.Run("app", func(t *testing.T) { testUnsettableMenu(t, c, low, "/app", ResourceApp().Schema) })
		})
	}
}

// noValues are the values that mean "nothing" for some field.
var noValues = []string{"0", "0s", "none", "no", "0.0.0.0", "::", "0.0.0.0/0", "::/0", "00:00:00:00:00:00"}

// compoundNoValues are the same for the fields that take none of the others.
var compoundNoValues = []string{"0-0", "0,0", "0:0", "0/0", "0s,0", "0s-0s", "0s..0s", "0,32", "0,64", "0,128", "0,0:packet",
	"1,0:packet", "0,0,dst-address/1s", "0,0s,0,0", "0s-1d,sun", "equal:0", "in,none", "out,none", "both-addresses:1/0",
	"00", "0x0", "0x00000000", "00:00", "::/96", "00:00:00:00:00:00/00:00:00:00:00:00"}

// sweepValues returns the values to try for the field of a menu: every keyword
// the syntax dumps have for it on any release, and noValues. RouterOS refuses
// the ones of another type.
func sweepValues(t *testing.T, dumps []syntaxKeywords, key string) []string {
	t.Helper()
	values := slices.Clone(noValues)
	for _, d := range dumps {
		for _, words := range d[key].Completion {
			values = append(values, words...)
		}
		for _, node := range d[key].Syntax {
			if len(node) != 4 {
				t.Fatalf("%s: unknown form of a syntax dump: %v", key, node)
			}
			for _, w := range strings.Split(fmt.Sprint(node[3]), " | ") {
				if reFieldName.MatchString(w) {
					values = append(values, w)
				}
			}
		}
	}
	slices.Sort(values)
	return slices.Compact(values)
}

// syntaxKeywords is a file of tools/schema_changes/syntax.
type syntaxKeywords map[string]struct {
	Syntax     [][]any             `json:"syntax"`
	Completion map[string][]string `json:"completion"`
}

func readSyntaxDumps(t *testing.T) []syntaxKeywords {
	t.Helper()
	files, err := filepath.Glob(syntaxDir + "/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no syntax dumps: %v", err)
	}
	var dumps []syntaxKeywords
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var d syntaxKeywords
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		dumps = append(dumps, d)
	}
	return dumps
}

// sweepFields returns the fields RouterOS has for an attribute, with their
// types: itself, or the ones of a block or a map.
func sweepFields(dumps []syntaxKeywords, path, field string, attr *schema.Schema) map[string]schema.ValueType {
	if block, ok := attr.Elem.(*schema.Resource); ok {
		res := map[string]schema.ValueType{}
		for name, sub := range block.Schema {
			if !sub.Computed || sub.Optional {
				res[field+"."+SnakeToKebab(name)] = sub.Type
			}
		}
		return res
	}
	res := map[string]schema.ValueType{field: attr.Type}
	if attr.Type == schema.TypeMap {
		for _, d := range dumps {
			for key := range d {
				if f, ok := strings.CutPrefix(key, path+" "); ok && strings.HasPrefix(f, field+".") {
					res[f] = schema.TypeString
				}
			}
		}
	}
	return res
}

// emptyValue tells whether the value is none in the state, where nothing can
// be cleared, or no value of the type at all.
func emptyValue(ty schema.ValueType, v string) bool {
	switch ty {
	case schema.TypeInt, schema.TypeFloat:
		return strings.Trim(v, "123456789") == v // 0, and what is no number
	case schema.TypeBool:
		return v != "yes" && v != "true"
	}
	return v == ""
}

// Every attribute a read can clear has values to try, with the keywords of the
// field and the ones that mean nothing.
func TestSweepValues(t *testing.T) {
	staticTestSetVersion(t)
	dumps := readSyntaxDumps(t)
	for path, want := range map[string][]string{
		"/ip/route check-gateway":                          {"arp", "bfd", "none", "ping"},
		"/routing/ospf/instance originate-default":         {"always", "if-installed", "never"},
		"/routing/bgp/connection output.default-originate": {"always", "if-installed", "never"},
		"/ip/dhcp-server/network next-server":              {"0.0.0.0"},
		"/interface/bonding forced-mac-address":            {"00:00:00:00:00:00"},
		"/ppp/secret remote-ipv6-prefix":                   {"::/0"},
	} {
		values := sweepValues(t, dumps, path)
		for _, v := range want {
			if !slices.Contains(values, v) {
				t.Errorf("%s: %s is not in %v", path, v, values)
			}
		}
	}
	connection := ResourceRoutingBgpConnection().Schema["output"]
	if f := sweepFields(dumps, "/routing/bgp/connection", "output", connection); f["output.default-originate"] != schema.TypeString {
		t.Errorf("no output.default-originate in %v", f)
	}
	aaa := ResourceWifiConfiguration().Schema["aaa"]
	if f := sweepFields(dumps, "/interface/wifi/configuration", "aaa", aaa); len(f) < 2 {
		t.Errorf("only %v of a map", f)
	}
}

// testUserWithoutSensitive returns a client of a new user with the policy, which
// must not see secrets, and has the test use its login from then on. RouterOS
// shows them as *****; if it left them out, a read would take them for unset.
func testUserWithoutSensitive(t *testing.T, c Client, policy string) Client {
	t.Helper()
	password := rand.Text()
	for _, add := range []unsettableNeed{
		{"/user/group", MikrotikItem{"name": "t047low", "policy": policy}},
		{"/user", MikrotikItem{"name": "t047low", "group": "t047low", "password": password}},
	} {
		res, err := CreateItem(t.Context(), add.item, add.path, c)
		if err != nil {
			t.Fatalf("adding %s t047low: %v", add.path, err)
		}
		t.Cleanup(func() {
			if err := DeleteItem(&ItemId{Id, res.GetID(Id)}, add.path, c); err != nil {
				t.Errorf("removing %s t047low: %v", add.path, err)
			}
		})
	}
	t.Setenv("ROS_USERNAME", "t047low")
	t.Setenv("ROS_PASSWORD", password)
	low, closeLow, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeLow)
	return low
}

// low is a client of a user without the policy sensitive.
// unsettableItem is an item of a menu to try the fields on.
type unsettableItem struct {
	menu unsettableMenu
	id   string
	own  func(MikrotikItem) MikrotikItem // with the names of this menu
	read func() MikrotikItem
}

// renew puts a new item in the place of this one.
func (u *unsettableItem) renew(t *testing.T, c Client, path string) {
	t.Helper()
	if err := DeleteItem(&ItemId{Id, u.id}, path, c); err != nil {
		t.Fatalf("removing %s %s: %v", path, u.id, err)
	}
	res, err := CreateItem(t.Context(), u.own(u.menu.item), path, c)
	if err != nil {
		t.Fatalf("adding %s %v: %v", path, u.menu.item, err)
	}
	u.id = res.GetID(Id)
}

// fieldsOfPackages are the fields that name an item in the menu of a package that the test routers do
// not have. The rest of such a menu is tested without the package.
var fieldsOfPackages = map[string]struct{ menu, field string }{
	"/interface/wifi/network": {"/openflow", "datapath.openflow-switch"},
}

// withoutMissingPackage returns the menu without the field of fieldsOfPackages, and without the items that the
// field needs, for a router that has no such package.
func withoutMissingPackage(t *testing.T, c Client, path string, menu unsettableMenu) unsettableMenu {
	p, ok := fieldsOfPackages[path]
	if !ok {
		return menu
	}
	_, err := ReadItems(nil, p.menu, c)
	if err == nil {
		return menu
	}
	t.Logf("without %s, as this router has no %s: %v", p.field, p.menu, err)
	return menu.without(p.menu, p.field)
}

func (m unsettableMenu) without(need, field string) unsettableMenu {
	m.needs = slices.DeleteFunc(slices.Clone(m.needs), func(n unsettableNeed) bool { return n.path == need })
	m.fields = strings.Join(slices.DeleteFunc(strings.Split(m.fields, "\n"), func(line string) bool {
		return strings.HasPrefix(strings.TrimSpace(line), field+"=")
	}), "\n")
	return m
}

// The field and its needs are in the table, and nothing else goes with them.
func TestFieldsOfPackages(t *testing.T) {
	for path, p := range fieldsOfPackages {
		menu := unsettableMenus[path]
		less := menu.without(p.menu, p.field)
		if len(menu.needs) == len(less.needs) || slices.ContainsFunc(less.needs, func(n unsettableNeed) bool { return n.path == p.menu }) {
			t.Errorf("%s: needs %v, and without %s %v", path, menu.needs, p.menu, less.needs)
		}
		if all, rest := strings.Fields(menu.fields), strings.Fields(less.fields); len(rest) != len(all)-1 || strings.Contains(less.fields, p.field) {
			t.Errorf("%s: %d fields, and %d without %s", path, len(all), len(rest), p.field)
		}
		if clearedAnyway[path+" "+p.field] == "" {
			t.Errorf("%s: clearedAnyway does not have %s", path, p.field)
		}
	}
}

// addUnsettableItem adds an item to the menu and what it needs, until the end
// of the test. It skips a menu the router does not have.
func addUnsettableItem(t *testing.T, c Client, path string, menu unsettableMenu) *unsettableItem {
	if path == "/app" { // TestAccUnsettableContainerFields has it on a router with that mode.
		testRequireDeviceMode(t, "container")
	}
	if path == "/routing/pimsm/igmp-interface-template" && !testCheckMinVersion(t, "7.25") {
		t.Skip("7.24.8 has the menu without an add, and answers a print with an error of its own")
	}
	menu = withoutMissingPackage(t, c, path, menu)
	image := os.Getenv("ROS_TEST_CONTAINER_FILE")
	items, err := ReadItems(nil, path, c)
	skipWithout := func(path string, err error) {
		if strings.Contains(err.Error(), "no such command") {
			t.Skipf("no %s on this router", path)
		}
		// REST of 7.24.8 answers so for a menu that it does not have: a read of /ip/ssh/known-hosts, and an add to
		// /interface/xfrm. The API says what it is.
		if c.GetTransport() == TransportREST && (strings.Contains(err.Error(), "Internal Server Error") ||
			strings.Contains(err.Error(), "missing or invalid resource identifier")) {
			testSetTransportEnv(t, "API")
			testSkipWithoutMenu(t, path)
		}
	}
	if err != nil {
		skipWithout(path, err)
		t.Fatal(err)
	}
	// A virtual router has the WiFi menus, but no radio.
	if master, ok := menu.item["master-interface"]; ok && !slices.ContainsFunc(*items, func(item MikrotikItem) bool {
		return item["name"] == master
	}) {
		t.Skipf("no interface %s on this router", master)
	}
	if name, ok := menu.item["switch"]; ok {
		switches, err := ReadItems(nil, "/interface/ethernet/switch", c)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(*switches, func(item MikrotikItem) bool { return item["name"] == name }) {
			t.Skipf("no switch %s on this router", name)
		}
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
	u := &unsettableItem{menu: menu, own: own}
	add := func(path string, item MikrotikItem, id *string) {
		ctx := t.Context()
		if path == "/ip/ipsec/key/rsa" {
			ctx = ctxSetCrudMethod(ctx, crudGenerateKey)
		}
		res, err := CreateItem(ctx, own(item), path, c)
		if err != nil {
			skipWithout(path, err) // An item can refer to one of a menu that is newer than its own.
			t.Fatalf("adding %s %v: %v", path, item, err)
		}
		*id = res.GetID(Id)
		for start := time.Now(); *id == ""; time.Sleep(time.Second) { // a key, which takes a while
			items, err := ReadItems(&ItemId{Name, own(item)["name"]}, path, c)
			if err == nil && len(*items) == 1 {
				*id = (*items)[0].GetID(Id)
			} else if time.Since(start) > time.Minute {
				t.Fatalf("no %s %v: %v", path, item, err)
			}
		}
		t.Cleanup(func() {
			if err := DeleteItem(&ItemId{Id, *id}, path, c); err != nil {
				t.Errorf("removing %s %s: %v", path, *id, err)
			}
		})
	}
	item := maps.Clone(menu.item)
	if path == "/container" {
		if image == "" {
			t.Skip("needs device-mode container and ROS_TEST_CONTAINER_FILE")
		}
		item["file"] = image
	}
	for _, need := range menu.needs {
		add(need.path, need.item, new(string))
	}
	add(path, item, &u.id)
	u.read = func() MikrotikItem {
		res, err := ReadItems(&ItemId{Id, u.id}, path, c)
		if err != nil || len(*res) != 1 {
			t.Fatalf("reading %s %s: %d items (%v)", path, u.id, len(*res), err) // not the items: they can have keys
		}
		return (*res)[0]
	}
	if path == "/container" { // it can be changed only when the image is unpacked
		for start := time.Now(); !BoolFromMikrotikJSON(u.read()["stopped"]); time.Sleep(time.Second) {
			if time.Since(start) > 2*time.Minute {
				t.Fatalf("the container is not ready: %v", u.read())
			}
		}
	}
	return u
}

// reports tells whether the item has the field, or one of its sub-fields.
func reports(item MikrotikItem, field string) bool {
	for k := range item {
		if k == field || strings.HasPrefix(k, field+".") {
			return true
		}
	}
	return false
}

func testUnsettableMenu(t *testing.T, c, low Client, path string, s map[string]*schema.Schema) {
	u := addUnsettableItem(t, c, path, unsettableMenus[path])
	menu, id, own, read := u.menu, u.id, u.own, u.read
	d := (&schema.Resource{Schema: s}).TestResourceData()
	d.SetId(id)
	refresh := func() MikrotikItem {
		item := read()
		if diags := MikrotikResourceDataToTerraform(maps.Clone(item), s, d); diags.HasError() {
			t.Fatalf("%s: %v", path, diags)
		}
		return item
	}
	write := func(item MikrotikItem) error {
		_, err := UpdateItem(&ItemId{Id, id}, path, own(item), c)
		return err
	}
	attributes := map[string]string{}
	for name, field := range unsettableAttributes(s) {
		attributes[field] = name
	}

	for _, field := range refusedUnset[path] {
		if err := write(MikrotikItem{"!" + field: ""}); err == nil || !regexp.MustCompile("must be (specified|configured)").MatchString(err.Error()) {
			t.Errorf("%s: RouterOS takes the unset of %s: %v", path, field, err)
		}
		delete(attributes, field)
	}

	settable := slices.Collect(maps.Values(attributeFields(s)))
	fields := parseUnsettableFields(t, menu.fields)
	if p, ok := fieldsOfPackages[path]; ok && fields[p.field] == nil { // see withoutMissingPackage
		delete(attributes, p.field)
	}
	// Of the attributes of ExactlyOneOf RouterOS wants one, so it takes the unset of one only with another. Some menus refuse
	// two, too (/interface/vpls): base, which sets the field again, unsets that other one.
	withAnother := func(unset, base MikrotikItem, field string) {
		for _, other := range oneOfFields(s, field) {
			if v := cmp.Or(menu.item[other], fields[other][other]); v != "" {
				unset[other] = v
				if _, ok := base[field]; ok {
					base["!"+other] = ""
				}
				return
			}
		}
	}
	// alone unsets the others of ExactlyOneOf with the field.
	alone := func(item MikrotikItem, field string) MikrotikItem {
		item = maps.Clone(item)
		for _, other := range oneOfFields(s, field) {
			item["!"+other] = ""
		}
		return item
	}
	if c.GetTransport() == TransportAPI { // both transports report the same fields
		dumps := readSyntaxDumps(t)
		for _, top := range slices.Sorted(maps.Keys(attributes)) {
			if top == KeyComment {
				continue
			}
			for field, ty := range sweepFields(dumps, path, top, s[attributes[top]]) {
				// A value alone, with what RouterOS wants to be set with the field.
				item, unset := maps.Clone(fields[field]), MikrotikItem{"!" + field: ""}
				if item == nil {
					item = MikrotikItem{}
				}
				base := MikrotikItem{}
				for k := range item {
					unset["!"+k] = ""
				}
				for k := range unset {
					if v, ok := menu.item[k[1:]]; ok {
						base[k[1:]] = v
					}
				}
				if field == top {
					withAnother(unset, base, field)
				}
				taken := 0
				values := sweepValues(t, dumps, path+" "+field)
				for i := 0; i < len(values); i++ {
					v := values[i]
					item[field] = v
					// Some values cannot be set together with the other fields.
					if !emptyValue(ty, v) && (write(alone(item, field)) == nil || len(item) > 1 && write(alone(MikrotikItem{field: v}, field)) == nil) {
						taken++
					} else {
						if i == len(values)-1 && taken == 0 && !slices.Contains(values, compoundNoValues[0]) {
							values = append(values, compoundNoValues...)
						}
						continue
					}
					if !reports(read(), top) && !slices.Contains(unreportedValues[path][top], v) {
						t.Errorf("%s: RouterOS takes %s=%s and reports nothing, so a read clears it: add it to unreportedValues", path, field, v)
					}
				}
				if taken == 0 {
					t.Logf("%s: RouterOS refused every value tried for %s", path, field)
					continue
				}
				if err := write(unset); err != nil {
					t.Errorf("%s: %v: %v", path, unset, err)
				}
				if len(base) > 0 {
					if err := write(base); err != nil {
						t.Errorf("%s: %v: %v", path, base, err)
					}
				}
			}
		}
	}
	if _, ok := attributes[KeyComment]; ok {
		fields[KeyComment] = MikrotikItem{KeyComment: "t047"}
	}
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		top := topField(field, settable)
		name, ok := attributes[top]
		if !ok {
			continue // a firewall matcher this menu does not have
		}
		if min := minVersionAttributes[path][name]; min != "" && !testCheckMinVersion(t, min) {
			continue
		}
		if err := write(alone(fields[field], field)); err != nil && strings.Contains(err.Error(), "no such command") {
			t.Logf("%s: RouterOS cannot change an item, so nobody can clear %s on the router", path, field)
			continue
		} else if err != nil {
			t.Errorf("%s: setting %v: %v", path, fields[field], err)
			continue
		}
		if item := refresh(); !reports(item, field) {
			t.Errorf("%s: RouterOS took %v and does not report %s: %v", path, fields[field], field, item)
		}
		if res, err := ReadItems(&ItemId{Id, id}, path, low); err != nil || len(*res) != 1 {
			t.Errorf("reading %s %s without the policy sensitive: %v (%v)", path, id, res, err)
		} else if !reports((*res)[0], field) {
			t.Errorf("%s: RouterOS does not report %s to a user without the policy sensitive", path, field)
		}
		if v, ok := d.GetOk(name); strings.HasPrefix(path, "/interface/wifi/") && strings.HasSuffix(field, "owe-transition-interface") && !ok && testTransitionInterfaceLost(t, c) {
			t.Logf("%s: RouterOS does not show %s any more, see testTransitionInterfaceLost", path, field)
		} else if !ok || hasNoValue(v) && !hasNumbers(path, v) {
			t.Errorf("%s: %s is %v after setting %v, and RouterOS has %q", path, name, v, fields[field], read()[top])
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
		} else if field == top {
			withAnother(unset, base, field)
		}
		if err := write(unset); err != nil {
			t.Errorf("%s: %v: %v", path, unset, err)
			continue
		}
		if item := refresh(); reports(item, top) {
			t.Logf("%s: %s reported also after the unset: %v", path, top, item[top])
		} else if v, ok := d.GetOk(name); ok && (!hasNoValue(v) || hasNumbers(path, v)) {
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
				t.Errorf("%s: RouterOS reports %s=%s by now (%q): remove it from unreportedValues, or only for this release", path, field, v, item[field])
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
		{"an ID RouterOS hides while the relay does not add it", ResourceDhcpRelay(),
			map[string]interface{}{"name": "r", "add_relay_info": false, "relay_info_remote_id": "x"},
			MikrotikItem{".id": "*1", "name": "r", "add-relay-info": "false"},
			nil, []string{"relay_info_remote_id"}},
		{"a timeout RouterOS hides while the cookie is off", ResourceIpHotspotUserProfile(),
			map[string]interface{}{"name": "p", "add_mac_cookie": false, "mac_cookie_timeout": "5d", "idle_timeout": "5m"},
			MikrotikItem{".id": "*1", "name": "p", "add-mac-cookie": "false"},
			[]string{"idle_timeout"}, []string{"mac_cookie_timeout"}},
		{"a realm RouterOS reports with the action lookup only", ResourceRoutingRule(),
			map[string]interface{}{"action": "drop", "realm": "7", "src_address": "192.0.2.0/24"},
			MikrotikItem{".id": "*1", "action": "drop"}, []string{"src_address"}, []string{"realm"}},
		{"a realm removed from a rule with the action lookup", ResourceRoutingRule(),
			map[string]interface{}{"action": "lookup", "realm": "7"},
			MikrotikItem{".id": "*1", "action": "lookup"}, []string{"realm"}, nil},
		{"a realm removed from a rule without an action", ResourceRoutingRule(),
			map[string]interface{}{"realm": "7"}, MikrotikItem{".id": "*1"}, []string{"realm"}, nil},
		{"a realm of a rule that got another action on the router", ResourceRoutingRule(),
			map[string]interface{}{"action": "lookup", "realm": "7"},
			MikrotikItem{".id": "*1", "action": "unreachable"}, nil, []string{"realm"}},
		{"a port removed from a peer", ResourceInterfaceWireguardPeer(),
			map[string]interface{}{"interface": "w", "client_listen_port": 5555, "comment": "c"},
			MikrotikItem{".id": "*1", "interface": "w"}, []string{"comment", "client_listen_port"}, nil},
		{"hardware nobody can try", ResourceInterfaceEthernetSwitchRule(),
			map[string]interface{}{"switch": "s", "comment": "c", "dst_port": "80"}, MikrotikItem{".id": "*1", "switch": "s"},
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

// A read leaves alone what the release cannot unset, and what it does not have:
// the plan of a destroy fails when the configuration gives that a new value.
func TestClearUnsetFieldsOlderRelease(t *testing.T) {
	staticTestSetVersion(t)
	peer := map[string]interface{}{"interface": "w", "client_dns": []interface{}{"192.0.2.53"},
		"client_address": []interface{}{"192.0.2.2/32"}, "client_allowed_address": []interface{}{"0.0.0.0/0"}}
	port := map[string]interface{}{"interface": "w", "client_listen_port": 5555}
	vlan := map[string]interface{}{"name": "v", "forced_mac_address": "02:00:00:00:01:01"}
	for _, tt := range []struct {
		version string
		r       *schema.Resource
		state   map[string]interface{}
		names   []string
		cleared bool
	}{
		{"7.25.3", ResourceInterfaceWireguardPeer(), peer, []string{"client_dns", "client_address", "client_allowed_address"}, false},
		{"7.26", ResourceInterfaceWireguardPeer(), peer, []string{"client_dns", "client_address", "client_allowed_address"}, true},
		{"7.24.8", ResourceInterfaceWireguardPeer(), port, []string{"client_listen_port"}, true},
		{"7.24.8", ResourceInterfaceVlan(), vlan, []string{"forced_mac_address"}, false},
		{"7.25.3", ResourceInterfaceVlan(), vlan, []string{"forced_mac_address"}, true},
	} {
		RouterOSVersion = tt.version
		d := clearTest(t, tt.r, tt.state, MikrotikItem{".id": "*1"})
		for _, name := range tt.names {
			if _, ok := d.GetOk(name); ok == tt.cleared {
				t.Errorf("%s: %s = %v, want it cleared: %v", tt.version, name, d.Get(name), tt.cleared)
			}
		}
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

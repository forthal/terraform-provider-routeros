package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func dataSourceFacts(t *testing.T) (*facts, []*generated) {
	t.Helper()
	f, err := loadFacts(".")
	if err != nil {
		t.Fatal(err)
	}
	all, err := f.fromDir("resources")
	if err != nil {
		t.Fatal(err)
	}
	return f, all
}

const secretsPart = `data_source: routeros_ppp_secrets
menu: /ppp/secret
example: |
  data "routeros_ppp_secrets" "all" {}
`

const poolsPart = `data_source: routeros_ip_pools
menu: /ip/pool
attributes:
  available: {type: Int, description: how many are left}
  total: {type: Int, description: how many it has}
  used: {type: Int, description: x}
example: |
  data "routeros_ip_pools" "all" {}
`

// The resource has no private_key: the name alone says that it is a secret.
const keysPart = `data_source: routeros_ip_ipsec_keys
menu: /ip/ipsec/key/rsa
left_out: {rsa: x}
example: |
  data "routeros_ip_ipsec_keys" "all" {}
`

// RouterOS takes a comment here, and never shows it.
const groupsPart = `data_source: routeros_ip_ipsec_policy_groups
menu: /ip/ipsec/policy/group
left_out: {interface: x}
example: |
  data "routeros_ip_ipsec_policy_groups" "all" {}
`

// The resource has vni as a number, and RouterOS takes a range, too.
const evpnPart = `data_source: routeros_routing_bgp_evpns
menu: /routing/bgp/evpn
left_out: {export.route_targets: x, import.route_targets: x}
example: |
  data "routeros_routing_bgp_evpns" "all" {}
`

// What a data source has comes from the dumps and the resource, and the own part has to
// answer the rest: every mistake in it has an error that says what to write.
func TestGenerateDataSource(t *testing.T) {
	t.Parallel()
	f, all := dataSourceFacts(t)
	generate := func(part string) (*dataSource, error) {
		name, _, _ := strings.Cut(strings.TrimPrefix(part, "data_source: "), "\n")
		own, err := readOwnDataSource(name+".yaml", []byte(part))
		if err != nil {
			return nil, err
		}
		return f.dataSource(own, all)
	}
	with := func(part string, change ...string) string {
		for i := 0; i < len(change); i += 2 {
			if strings.Count(part, change[i]) == 0 {
				t.Fatalf("no %q in %s", change[i], part)
			}
			part = strings.ReplaceAll(part, change[i], change[i+1])
		}
		return part
	}
	addresses := `data_source: routeros_ip_addresses
menu: /ip/address
left_out:
  broadcast: x
  netmask: x
example: |
  data "routeros_ip_addresses" "all" {}
`
	arp := `data_source: routeros_ip_arp
menu: /ip/arp
test: TestX
example: |
  data "routeros_ip_arp" "all" {}
`
	routes := `data_source: routeros_ipv6_routes
menu: /ipv6/route
left_out: {bgp: x, bgp_mpls_vpn: x, connect: x, dhcp: x, is_is: x, modem: x, ospf: x, rip: x, slaac: x, vpn: x}
example: |
  data "routeros_ipv6_routes" "all" {}
`
	for name, tt := range map[string]struct{ part, want string }{
		"a field of the resource alone": {routes, "gap: attributes: suppress_hw_offload: the resource has it, and no release"},
		"right":                         {poolsPart, ""},
		"a secret":                      {secretsPart, ""},
		"left out":                      {addresses, ""},
		"a resource by hand":            {arp, ""},
		"another key":                   {poolsPart + "x: y\n", "field x not found"},
		"another name":                  {with(poolsPart, "data_source: routeros_ip_pools", "data_source: ip_pools"), "data_source: the name of the file"},
		"no menu":                       {with(poolsPart, "/ip/pool", "ip pool"), "menu: the menu of"},
		"a file for one system":         {poolsPart + "file: ip_windows\n", "file: a name that Go builds on every system"},
		"a file of a test":              {poolsPart + "file: ip_test\n", "file: the part between"},
		"a list":                        {poolsPart + "list: Pools\n", "list: the name of an attribute"},
		"a list as without it":          {poolsPart + "list: pools\n", "list: this is the name without the entry"},
		"a function as without it":      {poolsPart + "function: DatasourceIpPools\n", "function: this is the name without the entry"},
		"an unknown menu":               {with(poolsPart, "/ip/pool", "/ip/pond"), "no dump has the menu /ip/pond"},
		"settings":                      {with(poolsPart, "/ip/pool", "/ip/upnp"), "has settings and no items"},
		"no type":                       {with(poolsPart, "  used: {type: Int, description: x}\n", ""), "gap: attributes: used: the type"},
		"a wrong type":                  {with(poolsPart, "used: {type: Int, description: x}", "used: {type: Map}"), "used: type is one of"},
		"no such field":                 {with(poolsPart, "used: {type: Int, description: x}", "used: {type: Int, description: x}\n  free: {type: Int}"), "no release has free"},
		"a type that is the standard":   {with(poolsPart, "used: {type: Int, description: x}", "used: {type: Int, description: x}\n  name: {type: String}"), "name has this type without the entry"},
		"another type, and no reason":   {with(poolsPart, "used: {type: Int, description: x}", "used: {type: Int, description: x}\n  name: {type: Int}"), "why it is Int, and not String"},
		"another type, and why":         {with(poolsPart, "used: {type: Int, description: x}", "used: {type: Int, description: x}\n  name: {type: Int, why: x}"), ""},
		"no description":                {with(poolsPart, "used: {type: Int, description: x}", "used: {type: Int}"), "gap: attributes: used: the description"},
		"a description too many":        {with(poolsPart, "total:", "name: {description: x}\n  total:"), "attributes: name: the description is in the resource"},
		"a secret that only sounds so":  {with(keysPart, "example:", "attributes: {private_key: {type: String, description: x}}\nexample:"), "private_key is a secret"},
		"never shown":                   {with(groupsPart, "example:", "attributes: {comment: {type: String, why: x}}\nexample:"), "comment is a secret, or RouterOS never shows it"},
		"left out and not":              {with(poolsPart, "attributes:", "left_out: {used: x}\nattributes:"), "used is in left_out, too"},
		"left out without a reason":     {with(addresses, "netmask: x", `netmask: ""`), "left_out: netmask"},
		"left out, and no such field":   {with(addresses, "netmask: x", "netmask: x\n  mask: x"), "left_out: mask: no such field"},
		"a secret by force":             {with(secretsPart, "example:", "attributes: {password: {type: String, why: x}}\nexample:"), "password is a secret"},
		"no example":                    {with(poolsPart, "example: |\n  data \"routeros_ip_pools\" \"all\" {}\n", ""), "gap: example"},
		"an example of something else":  {with(poolsPart, `data "routeros_ip_pools"`, `data "routeros_pools"`), `no data source "routeros_ip_pools"`},
		"an example that is not HCL":    {with(poolsPart, `"all" {}`, `"all" {`), "example: "},
		"an example that is not tidy":   {with(poolsPart, `"all" {}`, `"all"   {}`), "not as terraform fmt writes it"},
		"no test":                       {with(arp, "test: TestX\n", ""), "test: the name of a test by hand"},
		"a test next to the common one": {poolsPart + "test: TestX\n", "test: the name of a test by hand"},
	} {
		if _, err := generate(tt.part); (err != nil) != (tt.want != "") || err != nil && !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", name, err, tt.want)
		}
	}

	d, err := generate(secretsPart)
	if err != nil {
		t.Fatal(err)
	}
	src, err := d.source()
	if err != nil {
		t.Fatal(err)
	}
	if text := string(src); strings.Contains(text, `"password":`) || !strings.Contains(text, "`password`") ||
		!strings.Contains(text, `DatasourceRead(resSchema, "secrets")`) || !strings.Contains(text, "func DatasourcePppSecrets()") {
		t.Errorf("the password, its name in the description, the function or the list:\n%s", text)
	}
	if !slices.Equal(d.leftOut, []string{"password"}) {
		t.Errorf("left out: %v", d.leftOut)
	}
	// What the resource does not have is on the page.
	if d, err = generate(poolsPart); err != nil {
		t.Fatal(err)
	}
	if want := "Only the data source has `available` (how many are left), `total` (how many it has) and `used` (x)."; !strings.Contains(d.description(), want) {
		t.Errorf("no %s in %s", want, d.description())
	}
	for part, want := range map[string]struct {
		secrets, leftOut []string
		attribute        dataAttribute
	}{
		keysPart:   {[]string{"private_key"}, []string{"private_key", "rsa"}, dataAttribute{"key_size", "Int", ""}},
		groupsPart: {nil, []string{"comment", "interface"}, dataAttribute{"name", "String", ""}},
		evpnPart:   {nil, []string{"export.route_targets", "import.route_targets"}, dataAttribute{"vni", "String", ""}},
	} {
		if d, err = generate(part); err != nil {
			t.Error(err)
			continue
		}
		if !slices.Equal(d.secrets, want.secrets) || !slices.Equal(d.leftOut, want.leftOut) || !slices.Contains(d.attributes, want.attribute) {
			t.Errorf("%s: secrets %v, left out %v, %v", d.own.DataSource, d.secrets, d.leftOut, d.attributes)
		}
	}
	// One that was there gets the secret, and drops it.
	if d, err = generate(secretsPart + "existing: true\ndescription: As it was.\n"); err != nil {
		t.Fatal(err)
	}
	if src, err = d.source(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`PropSkipFields("password")`, `Description: "As it was."`, "DatasourceReadAllFields"} {
		if !strings.Contains(string(src), want) {
			t.Errorf("no %s in\n%s", want, src)
		}
	}
}

// A number of the resource is a text in the data source where RouterOS may report a word,
// a range in hexadecimal or a time: one such item fails the read of all.
func TestDataSourceNumbers(t *testing.T) {
	t.Parallel()
	f, all := dataSourceFacts(t)
	texts := 0
	for _, g := range all {
		if info, ok := f.info(g.own.Menu); !ok || !info.has("find") {
			continue
		}
		_, _, of := f.ofMenu(g.own.Menu, all)
		for name, a := range of {
			if a.kind == "Int" && !f.wholeNumber(g.own.Menu, strings.ReplaceAll(name, "_", "-")) {
				texts++
			}
		}
	}
	if texts == 0 {
		t.Error("no resource has such a number: the rule has no case")
	}
	for arg, want := range map[string]bool{"distance": true, "gateway": false} {
		if got := f.wholeNumber("/ipv6/route", arg); got != want {
			t.Errorf("%s: %v", arg, got)
		}
	}
}

func TestDataSourceFiles(t *testing.T) {
	t.Parallel()
	f, all := dataSourceFacts(t)
	dir := t.TempDir()
	write := func(root, path, src string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(dir, "routeros_ip_pools.yaml", poolsPart)
	data, err := f.dataSources(dir, all)
	if err != nil {
		t.Fatal(err)
	}
	const file = "routeros/datasource_ip_pools.go"
	root := t.TempDir()
	write(root, "routeros/provider.go", "package routeros\n")
	files, err := dataSourceChanges(root, data)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"examples/data-sources/routeros_ip_pools/data-source.tf", file, dataSourceTable, dataSourceTestTable}
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	for path, src := range files {
		write(root, path, src)
	}
	if again, err := dataSourceChanges(root, data); err != nil || len(again) != 0 {
		t.Errorf("a second time: %v %v", again, err)
	}
	gone, err := dataSourceChanges(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if src, ok := gone[file]; !ok || src != "" {
		t.Errorf("without the own part the data source stays: %v", gone)
	}
	// The generator of the resources leaves it alone, and this one the resources.
	resources, err := f.changes(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := resources[file]; ok {
		t.Error("the generator of the resources removes the data source")
	}
	write(root, "routeros/resource_x.go", generatedMark+"resources/routeros_x.yaml; DO NOT EDIT.\n\npackage routeros\n")
	if again, err := dataSourceChanges(root, data); err != nil || len(again) != 0 {
		t.Errorf("with a resource: %v %v", again, err)
	}

	for name, tt := range map[string]struct{ path, src, want string }{
		"by hand":        {file, "package routeros\n", "written by hand"},
		"in provider.go": {"routeros/provider.go", "\t\"routeros_ip_pools\":   DatasourceIpPools(),\n", "provider.go has it, too"},
	} {
		root := t.TempDir()
		write(root, "routeros/provider.go", "package routeros\n")
		write(root, tt.path, tt.src)
		if _, err := dataSourceChanges(root, data); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := dataSourceChanges(root, append(data, data...)); err == nil || !strings.Contains(err.Error(), "two data sources have this file") {
		t.Errorf("twice: %v", err)
	}
	data[0].own.Test = "TestNobodyHas"
	if _, err := dataSourceChanges(root, data); err == nil || !strings.Contains(err.Error(), "nothing in routeros/ has TestNobodyHas") {
		t.Errorf("no such test: %v", err)
	}

	write(dir, "routeros_ip_pool_list.yaml", strings.ReplaceAll(poolsPart, "routeros_ip_pools", "routeros_ip_pool_list"))
	if _, err := f.dataSources(dir, all); err == nil || !strings.Contains(err.Error(), "has the menu /ip/pool, too") {
		t.Errorf("two for a menu: %v", err)
	}
}

// The files in the repository are what the generator writes.
func TestGeneratedDataSourcesUpToDate(t *testing.T) {
	t.Parallel()
	f, all := dataSourceFacts(t)
	data, err := f.dataSources("data_sources", all)
	if err != nil {
		t.Fatal(err)
	}
	files, err := dataSourceChanges("../..", data)
	if err != nil || len(files) != 0 {
		t.Errorf("run make generate: %v %v", slices.Sorted(maps.Keys(files)), err)
	}
}

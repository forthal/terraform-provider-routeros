package main

import (
	"bytes"
	"fmt"
	"go/format"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// -list-tests writes acceptance tests of list attributes from what the
// probe saw (ADR-0005, decision 5): two values applied, then the other way
// round, an empty plan after each; for a TypeList the order read back from
// the router; and two equal values. The values are the probe's samples, and
// what the router should read back is what the probe read back of them, so
// a test fails when RouterOS or the attribute stops behaving as the probe
// files say. They run over the API and REST, as the rest of the suite.
const listTestsFile = "routeros/list_order_gen_test.go"

// listTest is a list attribute to test, with the configuration of the
// resource without it (the attributes RouterOS requires).
type listTest struct {
	resource, attr string
	base           string // HCL lines of the resource besides the attribute
}

// listTests are the attributes tested so far. Add one with the lines its
// resource needs; -list-tests takes the rest from the probe files.
var listTests = []listTest{
	{"routeros_dns", "servers", ""},
	{"routeros_ip_dhcp_server_network", "dns_server", `address = "192.0.2.0/24"`},
	{"routeros_ip_pool", "ranges", `name = "t012-list-pool"`},
	{"routeros_ppp_profile", "dns_server", `name = "t012-list-profile"`},
	{"routeros_ip_ipsec_proposal", "auth_algorithms", `name = "t012-list-auth"`},
	{"routeros_ip_ipsec_proposal", "enc_algorithms", `name = "t012-list-enc"`},
}

// listCase is what the probe files say of a list attribute, the same in
// every release that has it.
type listCase struct {
	listTest
	path, arg  string
	set        bool
	values     []string // the two samples
	read       []string // what RouterOS reads back of each
	order, dup string
	dupErr     string // RouterOS's refusal of a duplicate (dup refused)
}

// listCaseOf finds what the probe saw of a list attribute in every release,
// and fails where releases disagree: one test runs on all of them.
func listCaseOf(lt listTest, probes map[string]probeDump) (listCase, error) {
	res, ok := routeros.Provider().ResourcesMap[lt.resource]
	if !ok {
		return listCase{}, fmt.Errorf("%s: no such resource", lt.resource)
	}
	attr, ok := res.Schema[lt.attr]
	if !ok || (attr.Type != schema.TypeList && attr.Type != schema.TypeSet) {
		return listCase{}, fmt.Errorf("%s %s: not a list attribute", lt.resource, lt.attr)
	}
	c := listCase{listTest: lt, path: res.Schema[routeros.MetaResourcePath].Default.(string),
		set: attr.Type == schema.TypeSet}
	var from string
	for _, v := range sortVersions(mapKeys(probes)) {
		arg := providerArgs(res.Schema, routeros.AttributeDrift(reNumeric.FindString(v), c.path))[lt.attr]
		b, ok := probes[v].Args[c.path+" "+arg]
		if !ok || b.verdict() == obsSingle || b.Order == "" {
			continue
		}
		got := listCase{listTest: lt, path: c.path, arg: arg, set: c.set, values: b.Values, read: b.readBack(),
			order: b.Order, dup: b.Dup, dupErr: b.DupErr}
		if from == "" {
			c, from = got, v
			continue
		}
		if fmt.Sprint(got) != fmt.Sprint(c) {
			return listCase{}, fmt.Errorf("%s %s: RouterOS %s and %s differ (%+v, %+v)", lt.resource, lt.attr,
				from, v, c, got)
		}
	}
	if from == "" {
		return listCase{}, fmt.Errorf("%s %s: no probe file has the order of %s", lt.resource, lt.attr, c.path)
	}
	if len(c.values) != 2 {
		return listCase{}, fmt.Errorf("%s %s: want two sample values, the probe has %q", lt.resource, lt.attr,
			c.values)
	}
	// A set is sent in Terraform's order, without duplicates: what RouterOS
	// does with either does not matter. A list is sent as written.
	if !c.set && c.order != "kept" {
		return listCase{}, fmt.Errorf("%s %s: a TypeList RouterOS does not keep in the order given (order %s): "+
			"list-sorted in known_types.txt, no test until the attribute is fixed", lt.resource, lt.attr, c.order)
	}
	if !c.set && !slices.Contains([]string{"kept", "dropped", "refused"}, c.dup) {
		return listCase{}, fmt.Errorf("%s %s: duplicates %s: the probe files do not say what RouterOS reads "+
			"back, no test", lt.resource, lt.attr, c.dup)
	}
	if !c.set && c.dup == "refused" && c.dupErr == "" {
		return listCase{}, fmt.Errorf("%s %s: RouterOS refuses a duplicate, but the probe files lack its answer "+
			"(duperr=): probe again", lt.resource, lt.attr)
	}
	return c, nil
}

// goName turns routeros_ip_pool and ranges into IpPool_ranges.
func goName(resource, attr string) string {
	var b strings.Builder
	for _, w := range strings.Split(strings.TrimPrefix(resource, "routeros_"), "_") {
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String() + "_" + attr
}

func hclList(v ...string) string {
	q := make([]string, len(v))
	for i, s := range v {
		q[i] = strconv.Quote(s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// errorPattern matches RouterOS's message in Terraform's error output, which
// may break a line where the message has a space.
func errorPattern(msg string) string {
	return strings.Join(strings.Fields(regexp.QuoteMeta(msg)), `\s+`)
}

// writeListTest writes the test of one list attribute. The state holds what
// RouterOS reads back (the provider reads it after each apply), so both the
// state and the router are checked against that.
func writeListTest(b *bytes.Buffer, c listCase) {
	name := goName(c.resource, c.attr)
	addr := c.resource + ".test"
	a, z := c.values[0], c.values[1]
	ra, rz := c.read[0], c.read[1]
	kind := "TypeList"
	if c.set {
		kind = "TypeSet"
	}
	fmt.Fprintf(b, "\n// %s %s (%s %s, %s). The probe files: order %s, duplicates %s.\n", c.resource,
		c.attr, c.path, c.arg, kind, c.order, c.dup)
	fmt.Fprintf(b, "func TestAccListOrder_%s(t *testing.T) {\n", name)
	fmt.Fprintf(b, "config := func(v string) string {\nreturn providerConfig + `\nresource %q \"test\" {\n", c.resource)
	if c.base != "" {
		fmt.Fprintf(b, "\t%s\n", c.base)
	}
	fmt.Fprintf(b, "\t%s = ` + v + `\n}`\n}\n", c.attr)
	b.WriteString("for _, name := range testNames {\nt.Run(name, func(t *testing.T) {\n")
	b.WriteString("resource.Test(t, resource.TestCase{\n")
	b.WriteString("PreCheck: func() { testAccPreCheck(t); testSetTransportEnv(t, name) },\n")
	b.WriteString("ProtoV5ProviderFactories: testAccProviderFactories,\nSteps: []resource.TestStep{\n")
	// step applies v, checks the state and the router, and plans again:
	// the plan must be empty.
	step := func(v []string, router []string, extra string) {
		cfg := "config(`" + hclList(v...) + "`)"
		checks := []string{fmt.Sprintf("resource.TestCheckResourceAttr(%q, %q, %q)", addr, c.attr+".#",
			strconv.Itoa(len(router)))}
		if c.set {
			for _, s := range slices.Compact(slices.Clone(router)) {
				checks = append(checks, fmt.Sprintf("resource.TestCheckTypeSetElemAttr(%q, %q, %q)", addr,
					c.attr+".*", s))
			}
			checks = append(checks, fmt.Sprintf("testCheckRouterItemList(%q, %q, %q, %s, false)", addr, c.path,
				c.arg, goStrings(router)))
		} else {
			for i, s := range router {
				checks = append(checks, fmt.Sprintf("resource.TestCheckResourceAttr(%q, %q, %q)", addr,
					fmt.Sprintf("%s.%d", c.attr, i), s))
			}
			checks = append(checks, fmt.Sprintf("testCheckRouterItemList(%q, %q, %q, %s, true)", addr, c.path,
				c.arg, goStrings(router)))
		}
		if extra != "" {
			fmt.Fprintf(b, "// %s\n", extra)
		}
		fmt.Fprintf(b, "{\nConfig: %s,\nCheck: resource.ComposeTestCheckFunc(\n%s,\n),\n},\n", cfg,
			strings.Join(checks, ",\n"))
		fmt.Fprintf(b, "{Config: %s, PlanOnly: true},\n", cfg)
	}
	step([]string{a, z}, []string{ra, rz}, "Two values.")
	if c.set {
		step([]string{z, a}, []string{ra, rz}, "The other way round: the same set, no change.")
	} else {
		step([]string{z, a}, []string{rz, ra}, "The other way round: RouterOS keeps the new order.")
	}
	switch {
	case c.set:
		step([]string{a, a}, []string{ra}, "The same value twice: one value of the set.")
	case c.dup == "kept":
		step([]string{a, a}, []string{ra, ra}, "The same value twice: RouterOS keeps both.")
	case c.dup == "refused":
		fmt.Fprintf(b, "// The same value twice: RouterOS refuses it (%s).\n", c.dupErr)
		fmt.Fprintf(b, "{\nConfig: config(`%s`),\nExpectError: regexp.MustCompile(`%s`),\n},\n", hclList(a, a),
			errorPattern(c.dupErr))
	case c.dup == "dropped":
		// RouterOS drops the duplicate: the plan cannot be empty
		// (list-sorted in known_types.txt).
		b.WriteString("// The same value twice: RouterOS drops one, the list shows a change (list-sorted).\n")
		fmt.Fprintf(b, "{\nConfig: config(`%s`),\nExpectNonEmptyPlan: true,\n},\n", hclList(a, a))
	}
	b.WriteString("},\n})\n})\n}\n}\n")
}

func goStrings(v []string) string {
	q := make([]string, len(v))
	for i, s := range v {
		q[i] = strconv.Quote(s)
	}
	return "[]string{" + strings.Join(q, ", ") + "}"
}

// listTestsSource is the Go source of the generated tests.
func listTestsSource(probes map[string]probeDump) ([]byte, error) {
	var tests bytes.Buffer
	needsRegexp := false
	for _, lt := range listTests {
		c, err := listCaseOf(lt, probes)
		if err != nil {
			return nil, err
		}
		needsRegexp = needsRegexp || !c.set && c.dup == "refused"
		writeListTest(&tests, c)
	}
	var b bytes.Buffer
	b.WriteString("// Code generated by go run ./tools/schema_changes -list-tests; DO NOT EDIT.\n\n")
	b.WriteString("package routeros\n\nimport (\n")
	if needsRegexp {
		b.WriteString("\"regexp\"\n")
	}
	b.WriteString("\"testing\"\n\n\"github.com/hashicorp/terraform-plugin-testing/helper/resource\"\n)\n")
	b.Write(tests.Bytes())
	src, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("generated tests: %w", err)
	}
	return src, nil
}

// listTestsCmd writes listTestsFile from the probe files.
func listTestsCmd() error {
	probes, err := loadProbeDumps(listsDir, addedDir)
	if err != nil {
		return err
	}
	src, err := listTestsSource(probes)
	if err != nil {
		return err
	}
	return os.WriteFile(listTestsFile, src, 0o644)
}

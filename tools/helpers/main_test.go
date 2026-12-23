package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// checkAttributes checks a resource with the attributes src.
func checkAttributes(t *testing.T, file, src string) ([]finding, []string) {
	t.Helper()
	findings, problems, err := check(map[string][]byte{
		"keys.go": []byte("package routeros\nconst (\n\tKeyName = \"name\"\n\tKeyVlanId = \"vlan_id\"\n)\n"),
		file: []byte("package routeros\nvar reNamed = regexp.MustCompile(`^(auto|\\d{1,10})$`)\n" +
			"func ResourceX() *schema.Resource {\n\tresSchema := map[string]*schema.Schema{\n" + src + "\n\t}\n}\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return findings, problems
}

const funcHead = "func(k, old, new string, d *schema.ResourceData) bool "

// Every rule has to report the first form, with the helper in the message, and
// to accept the others.
func TestRules(t *testing.T) {
	for _, c := range []struct {
		rule         *rule
		helper       string // in the message
		bad          []string
		good         []string
		goodInSource []string // good in a data source only
	}{
		{rule: timeRegexp, helper: "ValidationTime",
			bad: []string{
				"\"x\": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(regexp.MustCompile(`^(\\d+(ms|s|m)?)+$`), \"\")}",
				"\"x\": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(regexp.MustCompile(`^([0-9]+[smhdw]?)+$`), \"\")}",
			},
			good: []string{
				`"x": {Type: schema.TypeString, ValidateFunc: ValidationTime}`,
				`"x": {Type: schema.TypeString, ValidateFunc: ValidationTimeOr("none")}`,
				"\"x\": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(regexp.MustCompile(`^[a-zA-Z0-9:._-]{2,255}$`), \"\")}",
			}},
		{rule: macRegexp, helper: "validateMac",
			bad: []string{
				"\"x\": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`), \"\")}",
				"\"x\": {Type: schema.TypeString, ValidateFunc: validation.Any(validation.IsIPAddress, validation.StringMatch(regexp.MustCompile(`^([[:xdigit:]]{2}[:-]){5}[[:xdigit:]]{2}$`), \"\"))}",
			},
			good: []string{
				`"x": {Type: schema.TypeString, ValidateFunc: validateMac}`,
				`"x": {Type: schema.TypeString, ValidateFunc: ValidationMacAddress}`,
				"\"x\": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(regexp.MustCompile(`^([[:xdigit:]]{2}){32,}$`), \"\")}",
			}},
		{rule: numberRegexp, helper: "ValidationNumber",
			bad: []string{
				"\"x\": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(regexp.MustCompile(`^(\\d+|clamp-to-pmtu)$`), \"\")}",
				`"x": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(reNamed, "")}`,
			},
			good: []string{
				`"x": {Type: schema.TypeString, ValidateFunc: ValidationNumber(0, 255, "auto")}`,
				"\"range\": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(regexp.MustCompile(`^\\d+(-\\d+)?$`), \"\")}",
				"\"hex\": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(regexp.MustCompile(`^(0[xX])?[0-9a-fA-F]+$`), \"\")}",
				"\"id\": {Type: schema.TypeString, ValidateFunc: validation.StringMatch(regexp.MustCompile(`^\\*\\d+$`), \"\")}",
			}},
		{rule: macValidator, helper: "validateMac",
			bad: []string{
				`"x": {Type: schema.TypeString, ValidateFunc: validation.IsMACAddress}`,
				`"x": {Type: schema.TypeString, ValidateFunc: validation.Any(validation.IsMACAddress, validation.StringIsEmpty)}`,
			},
			good: []string{`"x": {Type: schema.TypeString, ValidateFunc: validateMac}`}},
		{rule: portRange, helper: "Validation64k",
			bad: []string{
				`"x": {Type: schema.TypeInt, ValidateFunc: validation.IntBetween(0, 65535)}`,
				`"x": {Type: schema.TypeInt, ValidateFunc: validation.IntBetween(0, 0xFFFF)}`,
				`"x": {Type: schema.TypeInt, ValidateFunc: validation.IntBetween(0, math.MaxUint16)}`,
			},
			good: []string{
				`"x": {Type: schema.TypeInt, ValidateFunc: Validation64k}`,
				`"x": {Type: schema.TypeInt, ValidateFunc: validation.IntBetween(1, 65535)}`,
				`"x": {Type: schema.TypeInt, ValidateFunc: validation.IntBetween(0, 65536)}`,
			}},
		{rule: secretLen, helper: "ValidationSecretLen",
			bad: []string{`"x": {Type: schema.TypeString, Sensitive: true, ValidateFunc: validation.StringLenBetween(8, 63)}`},
			good: []string{
				`"x": {Type: schema.TypeString, Sensitive: true, ValidateFunc: ValidationSecretLen(8, 63)}`,
				`"ssid": {Type: schema.TypeString, ValidateFunc: validation.StringLenBetween(0, 32)}`,
			}},
		{rule: notUserProvided, helper: "NotUserProvidedOr",
			bad: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return AlwaysPresentNotUserProvided(k, old, new, d) || same(old, new) }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return d.GetRawConfig().GetAttr(k).IsNull() }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return d.GetRawConfig().GetAttr("x").IsNull() }}`,
			},
			good: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: AlwaysPresentNotUserProvided}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: NotUserProvidedOr(` + funcHead + `{ return strings.EqualFold(old, new) })}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return old == strings.ReplaceAll(new, "\t", " ") }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return d.GetRawConfig().GetAttr("other").IsNull() }}`,
			}},
		{rule: listElem, helper: "ListElem",
			bad: []string{
				`"x": {Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}}`,
				`"x": {Type: schema.TypeSet, Required: true, Elem: &schema.Schema{Type: schema.TypeString, ValidateFunc: validation.IsCIDR}}`,
			},
			good: []string{
				`"x": {Type: schema.TypeList, Optional: true, Elem: ListElem("ip", "ipv6")}`,
				`"x": {Type: schema.TypeList, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}}`,
				`"x": {Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeInt}}`,
				`"x": {Type: schema.TypeSet, Optional: true, Elem: &schema.Schema{Type: schema.TypeString, ValidateDiagFunc: ValidationValInSlice(words, false, true)}}`,
			}},
		{rule: ownCompare, helper: "BitsEqual",
			bad: []string{`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := ParseBitValues(old); n, _ := ParseBitValues(new); return o == n }}`},
			good: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: BitsEqual}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return old == new+":latest" }}`,
			}},
		{rule: ownCompare, helper: "TimeEqual",
			bad: []string{`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := time.ParseDuration(old); n, _ := time.ParseDuration(new); return o == n }}`}},
		{rule: ownCompare, helper: "BytesEqual",
			bad: []string{`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := ParseByteValues(old); return o == 0 }}`}},
		{rule: ownCompare, helper: "MacAddressEqual",
			bad: []string{`"x": {Type: schema.TypeString, DiffSuppressFunc: NotUserProvidedOr(` + funcHead + `{ return normalizeMac(old) == normalizeMac(new) })}`}},
		{rule: ownValidator, helper: "ValidationDurationBetween",
			bad: []string{`"x": {Type: schema.TypeString, ValidateFunc: func(i interface{}, k string) ([]string, []error) { ParseDuration(i.(string), time.Second); return nil, nil }}`},
			good: []string{
				`"x": {Type: schema.TypeString, ValidateFunc: ValidationDurationBetween(0, 60)}`,
				`"x": {Type: schema.TypeString, ValidateDiagFunc: func(i interface{}, p cty.Path) diag.Diagnostics { n, _ := strconv.Atoi(i.(string)); return multipleOf(16, n) }}`,
			}},
		{rule: ownValidator, helper: "validateMac",
			bad: []string{`"x": {Type: schema.TypeString, ValidateDiagFunc: func(i interface{}, p cty.Path) diag.Diagnostics { net.ParseMAC(i.(string)); return nil }}`}},
		{rule: sharedField, helper: "PropCommentRw",
			bad: []string{`"comment": {Type: schema.TypeString, Optional: true, Description: "A comment."}`},
			good: []string{
				`"comment": PropCommentRw`,
				`"comment": {Type: schema.TypeString, Optional: true, ForceNew: true, Description: "Changing it replaces the key."}`,
			}},
		{rule: sharedField, helper: "PropDisabledRw",
			bad: []string{
				`"disabled": {Type: schema.TypeBool, Optional: true, Description: "Whether it is disabled."}`,
				`"disabled": {Type: schema.TypeBool, Optional: true, DiffSuppressFunc: AlwaysPresentNotUserProvided}`,
			},
			good: []string{
				`"disabled": {Type: schema.TypeBool, Optional: true, Default: true}`,
				`"disabled": {Type: schema.TypeBool, Optional: true, Description: "RouterOS adds it disabled.", DiffSuppressFunc: AlwaysPresentNotUserProvided}`,
				`"peer": {Type: schema.TypeList, Optional: true, Elem: &schema.Resource{Schema: map[string]*schema.Schema{"disabled": {Type: schema.TypeBool, Optional: true}}}}`,
			}},
		{rule: sharedField, helper: "PropEnabled",
			bad: []string{`"enabled": {Type: schema.TypeBool, Optional: true, Description: "Whether it is on."}`},
			good: []string{
				`"enabled": PropEnabled("Whether it is on.")`,
				`"enabled": {Type: schema.TypeString, Optional: true, ValidateFunc: ValidationAutoYesNo}`,
			}},
		{rule: sharedField, helper: "PropName",
			bad: []string{`KeyName: {Type: schema.TypeString, Required: true, Description: "Name of the list."}`},
			good: []string{
				`KeyName: PropName("Name of the list.")`,
				`KeyName: {Type: schema.TypeString, Required: true, ForceNew: true, Description: "Name of the helper."}`,
				`"user_name": {Type: schema.TypeString, Required: true}`,
			}},
		{rule: sharedField, helper: "PropInvalidRo",
			bad: []string{`"invalid": {Type: schema.TypeBool, Computed: true}`},
			good: []string{
				`"invalid": PropInvalidRo`,
				`"invalid": {Type: schema.TypeBool, Computed: true, Description: "The interface is gone."}`,
			},
			goodInSource: []string{`"invalid": {Type: schema.TypeBool, Computed: true}`}},
		{rule: sharedField, helper: "PropDynamicRo", bad: []string{`"dynamic": {Type: schema.TypeBool, Computed: true}`}},
		{rule: sharedField, helper: "PropRunningRo", bad: []string{`"running": {Type: schema.TypeBool, Computed: true}`}},
		{rule: sharedField, helper: "PropInactiveRo", bad: []string{`"inactive": {Type: schema.TypeBool, Computed: true}`}},
		{rule: sharedField, helper: "PropMacAddressRw(description, true)",
			bad: []string{`"mac_address": {Type: schema.TypeString, Required: true, ValidateFunc: validateMac, DiffSuppressFunc: MacAddressEqual}`},
			good: []string{
				`"mac_address": PropMacAddressRw("MAC address.", true)`,
				// Left out, it shows a change, which PropMacAddressRw hides.
				`"mac_address": {Type: schema.TypeString, Optional: true, ValidateFunc: validateMac, DiffSuppressFunc: MacAddressEqual}`,
			}},
		{rule: sharedField, helper: "PropMacAddressRw(description, false)",
			bad: []string{`"mac_address": {Type: schema.TypeString, Optional: true, ValidateFunc: validateMac, DiffSuppressFunc: NotUserProvidedOr(macEqual)}`}},
		{rule: sharedField, helper: "PropVlanIdRw(description, true)",
			bad: []string{`KeyVlanId: {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntBetween(1, 4094)}`},
			good: []string{
				`KeyVlanId: PropVlanIdRw("VLAN ID.", true)`,
				`KeyVlanId: {Type: schema.TypeInt, Optional: true, ValidateFunc: validation.IntBetween(0, 4095)}`, // a matcher
				`KeyVlanId: {Type: schema.TypeString, Optional: true, ValidateFunc: ValidateSwitchVlanIdOrAuto, DiffSuppressFunc: AlwaysPresentNotUserProvided}`,
			}},
		{rule: sharedField, helper: "PropVlanIdRw(description, false)",
			bad:  []string{`"new_vlan_id": {Type: schema.TypeInt, Optional: true, ValidateFunc: validation.IntBetween(0, 4095), DiffSuppressFunc: AlwaysPresentNotUserProvided}`},
			good: []string{`"pvid": {Type: schema.TypeInt, Optional: true, ValidateFunc: validation.IntBetween(1, 4094), DiffSuppressFunc: AlwaysPresentNotUserProvided}`}},
	} {
		for _, src := range c.bad {
			findings, _ := checkAttributes(t, "resource_x.go", src+",")
			i := slices.IndexFunc(findings, func(f finding) bool { return f.rule == c.rule.name })
			if i < 0 {
				t.Errorf("%s: not reported: %s", c.rule.name, src)
			} else if !strings.Contains(findings[i].message, c.helper) {
				t.Errorf("%s: the message has no %s: %s", c.rule.name, c.helper, findings[i].message)
			}
			if findings, _ := checkAttributes(t, "resource_x_v0.go", src+","); len(findings) > 0 {
				t.Errorf("%s: reported in an old schema: %s", c.rule.name, src)
			}
		}
		for _, src := range c.good {
			if findings, _ := checkAttributes(t, "resource_x.go", src+","); len(findings) > 0 {
				t.Errorf("%s: correct code is reported: %s\n%v", c.rule.name, src, findings)
			}
		}
		for _, src := range c.goodInSource {
			if findings, _ := checkAttributes(t, "datasource_x.go", src+","); len(findings) > 0 {
				t.Errorf("%s: correct code is reported in a data source: %s\n%v", c.rule.name, src, findings)
			}
		}
	}
}

func TestEveryRuleIsTested(t *testing.T) {
	src, err := os.ReadFile("main_test.go")
	if err != nil {
		t.Fatal(err)
	}
	names := map[*rule]string{timeRegexp: "timeRegexp", macRegexp: "macRegexp", numberRegexp: "numberRegexp",
		macValidator: "macValidator", portRange: "portRange", secretLen: "secretLen", notUserProvided: "notUserProvided",
		listElem: "listElem", ownCompare: "ownCompare", ownValidator: "ownValidator", sharedField: "sharedField"}
	for _, r := range rules {
		if names[r] == "" || !strings.Contains(string(src), "{rule: "+names[r]+",") {
			t.Errorf("%s has no case in TestRules", r.name)
		}
	}
}

func TestAllow(t *testing.T) {
	const bad = `"x": {Type: schema.TypeInt, ValidateFunc: validation.IntBetween(0, 65535)},`
	for name, c := range map[string]struct {
		src      string
		findings int
		problem  string
	}{
		"line above":   {src: "//helpers:allow port-range the router says so\n" + bad},
		"same line":    {src: bad + " //helpers:allow port-range the router says so"},
		"no reason":    {src: "//helpers:allow port-range\n" + bad, findings: 1, problem: "<reason>"},
		"unknown rule": {src: "//helpers:allow ports the router says so\n" + bad, findings: 1, problem: "<rule>"},
		"other rule": {src: "//helpers:allow time-regexp the router says so\n" + bad, findings: 1,
			problem: "matches nothing"},
		"nothing to allow": {src: "//helpers:allow port-range the router says so\n\"x\": PropCommentRw,",
			problem: "matches nothing"},
	} {
		findings, problems := checkAttributes(t, "resource_x.go", c.src)
		if len(findings) != c.findings {
			t.Errorf("%s: %d findings, want %d: %v", name, len(findings), c.findings, findings)
		}
		if got := strings.Join(problems, "\n"); c.problem == "" && got != "" || !strings.Contains(got, c.problem) {
			t.Errorf("%s: problems %q, want %q", name, got, c.problem)
		}
	}
}

func TestKnown(t *testing.T) {
	const content = "# comment\nport-range a.go x\nport-range a.go x\nlist-elem b.go y.z\n"
	list := parseKnown(content)
	x, y := finding{rule: "port-range", file: "a.go", attribute: "x"}, finding{rule: "list-elem", file: "b.go", attribute: "y.z"}

	if fresh, stale := compare([]finding{x, x, y}, list); len(fresh)+len(stale) != 0 {
		t.Errorf("the same findings: fresh %v, stale %v", fresh, stale)
	}
	if fresh, stale := compare([]finding{x, x, x, y}, list); len(fresh) != 1 || len(stale) != 0 {
		t.Errorf("one more of a known one: fresh %v, stale %v", fresh, stale)
	}
	_, stale := compare([]finding{x, y}, list)
	if len(stale) != 1 {
		t.Fatalf("one less: stale %v", stale)
	}
	if got, want := without(content, stale), "# comment\nport-range a.go x\nlist-elem b.go y.z\n"; got != want {
		t.Errorf("update wrote %q, want %q", got, want)
	}

	if res := added(list, parseKnown("port-range renamed.go x\nlist-elem b.go y.z\n")); len(res) != 0 {
		t.Errorf("a renamed file and a removed line count as new: %v", res)
	}
	if res := added(list, append(list, known{"port-range", "a.go", "new"})); len(res) != 1 {
		t.Errorf("a new line is not found: %v", res)
	}
}

// The helpers that the messages name exist, and AGENTS.md lists them.
func TestHelpersExist(t *testing.T) {
	names, err := filepath.Glob("../../routeros/*.go")
	if err != nil || len(names) == 0 {
		t.Fatal(names, err)
	}
	declared := map[string]bool{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				declared[d.Name.Name] = true
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if s, ok := s.(*ast.ValueSpec); ok {
						for _, n := range s.Names {
							declared[n.Name] = true
						}
					}
				}
			}
		}
	}
	agents, err := os.ReadFile("../../AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		for _, h := range r.helpers {
			if !declared[h] {
				t.Errorf("%s: the package routeros has no %s", r.name, h)
			}
			if !regexp.MustCompile("`" + h + `\b`).Match(agents) {
				t.Errorf("%s: AGENTS.md does not list %s", r.name, h)
			}
		}
	}
}

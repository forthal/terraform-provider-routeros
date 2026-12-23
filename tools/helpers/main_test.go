package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// checkAttributes checks a resource with the attributes src.
func checkAttributes(t *testing.T, file, src string) ([]finding, []problem) {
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
		without      string // not in the message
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
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if old == new { return true }; if AlwaysPresentNotUserProvided(k, old, new, d) { return true }; return same(old, new) }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if old != "" && d.GetRawConfig().GetAttr(k).IsNull() { return true }; return same(old, new) }}`,
			},
			good: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: AlwaysPresentNotUserProvided}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: NotUserProvidedOr(` + funcHead + `{ return strings.EqualFold(old, new) })}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return old == strings.ReplaceAll(new, "\t", " ") }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return d.GetRawConfig().GetAttr("other").IsNull() }}`,
				// The state, a value that is there, and one that counts only in some cases.
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return d.GetRawState().GetAttr(k).IsNull() }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return !AlwaysPresentNotUserProvided(k, old, new, d) && same(old, new) }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if old == "" { return false }; return AlwaysPresentNotUserProvided(k, old, new, d) || same(old, new) }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if AlwaysPresentNotUserProvided(k, old, new, d) { return false }; return same(old, new) }}`,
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
		{rule: ownCompare, helper: "use BitsEqual, which also keeps",
			bad: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := ParseBitValues(old); n, _ := ParseBitValues(new); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := ParseBitValues(old); n, _ := ParseBitValues(new); return AlwaysPresentNotUserProvided(k, old, new, d) || o == n }}`,
			},
			good: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: BitsEqual}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return old == new+":latest" }}`,
				// A word behind a name, and no comparison at all.
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); return o == n || new == defaultRate }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); return o == n && new == defaultRate }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); return o == defaultRate }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); if new == defaultRate { return false }; return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); word := defaultRate; return o == n || new == word }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); return err == nil }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); word := defaultRate; return o == n || o == word }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); base, _ := ParseBitValues("30M"); return o == base }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); return o == n*scale }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); return o == -n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseBitValues(old); n, _ := ParseBitValues(new); return o[first] == n[first] }}`,
			}},
		{rule: ownCompare, helper: "use BytesEqual, which also keeps",
			bad: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := ParseByteValues(old); n, _ := ParseByteValues(new); return o == n }}`,
			},
			good: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := ParseByteValues(old); return o == 0 }}`,
			}},
		{rule: ownCompare, helper: "use TimeEqual",
			bad: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if AlwaysPresentNotUserProvided(k, old, new, d) { return true }; o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); return err == nil && err2 == nil && o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if old == new { return true }; o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); return AlwaysPresentNotUserProvided(k, old, new, d) || o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: NotUserProvidedOr(` + funcHead + `{ o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); return o == n })}`,
			}},
		{rule: ownCompare, helper: "use TimeValueEqual, which shows a change",
			bad: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := time.ParseDuration(old); n, _ := time.ParseDuration(new); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); if err != nil || err2 != nil { return false }; return o == n }}`,
			},
			good: []string{
				// Another unit, a range, a pair, a limit, a word, another attribute and another result.
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := ParseDuration(old, time.Minute); n, _ := ParseDuration(new, time.Minute); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ a, b, _ := strings.Cut(old, "-"); o, _ := ParseDuration(a, time.Second); n, _ := ParseDuration(b, time.Second); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ a := strings.Split(old, sep); b := strings.Split(new, sep); o, _ := ParseDuration(a, time.Second); n, _ := ParseDuration(b, time.Second); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); return o >= n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if old == "none" { return true }; o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if d.Id() == "" { return false }; o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if old == "" { return true }; o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); if err != nil { return true }; return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ for old == new { return true }; o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if old == "" { return false }; if AlwaysPresentNotUserProvided(k, old, new, d) { return true }; o, err := ParseDuration(old, time.Second); n, err2 := ParseDuration(new, time.Second); return o == n }}`,
				// A function of another field, or inside of another one, has other parameters.
				`"x": {Type: schema.TypeString, ValidateFunc: ` + funcHead + `{ o, _ := ParseDuration(old, time.Second); n, _ := ParseDuration(new, time.Second); return o == n }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ListEqual(func(s string) string { o, _ := ParseDuration(s, time.Second); return o == n })}`,
			}},
		{rule: ownCompare, helper: "use MacAddressEqual",
			bad: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return normalizeMac(old) == normalizeMac(new) }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ o, _ := net.ParseMAC(old); n, _ := net.ParseMAC(new); return o.String() == n.String() }}`,
			},
			good: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return normalizeMac(old) == normalizeMac(new) || ParseBitValues(old) == ParseBitValues(new) }}`,
			}},
		{rule: ownCompare, helper: "use NotUserProvidedOr(MacAddressEqual)",
			bad: []string{
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ return AlwaysPresentNotUserProvided(k, old, new, d) || normalizeMac(old) == normalizeMac(new) }}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: NotUserProvidedOr(` + funcHead + `{ return normalizeMac(old) == normalizeMac(new) })}`,
				`"x": {Type: schema.TypeString, DiffSuppressFunc: ` + funcHead + `{ if old != "" && d.GetRawConfig().GetAttr(k).IsNull() { return true }; return normalizeMac(old) == normalizeMac(new) }}`,
			}},
		{rule: sharedField, helper: "PropCommentRw",
			bad: []string{`"comment": {Type: schema.TypeString, Optional: true, Description: "A comment."}`},
			good: []string{
				`"comment": PropCommentRw`,
				`"comment": {Type: schema.TypeString, Optional: true, ForceNew: true, Description: "Changing it replaces the key."}`,
				`"comment": {Type: schema.TypeString, Optional: true, Computed: true}`,
			}},
		{rule: sharedField, helper: "PropDisabledRw. It changes the plan",
			bad: []string{`"disabled": {Type: schema.TypeBool, Optional: true, Description: "Whether it is disabled."}`}},
		{rule: sharedField, helper: "PropDisabledRw", without: "the plan",
			bad: []string{`"disabled": {Type: schema.TypeBool, Optional: true, DiffSuppressFunc: AlwaysPresentNotUserProvided}`},
			good: []string{
				`"disabled": {Type: schema.TypeBool, Optional: true, Computed: true}`,
				`"disabled": {Type: schema.TypeBool, Optional: true, DiffSuppressFunc: hiddenWhenDynamic}`,
				`"disabled": {Type: schema.TypeBool, Optional: true, Default: true}`,
				`"disabled": {Type: schema.TypeBool, Optional: true, Description: "RouterOS adds it disabled.", DiffSuppressFunc: AlwaysPresentNotUserProvided}`,
				`"peer": {Type: schema.TypeList, Optional: true, Elem: &schema.Resource{Schema: map[string]*schema.Schema{"disabled": {Type: schema.TypeBool, Optional: true}}}}`,
			}},
		{rule: sharedField, helper: "PropEnabled(description). It changes the plan",
			bad: []string{`"enabled": {Type: schema.TypeBool, Optional: true, Description: "Whether it is on."}`}},
		{rule: sharedField, helper: "PropEnabled(description)", without: "the plan",
			bad: []string{`"enabled": {Type: schema.TypeBool, Optional: true, Description: "On.", DiffSuppressFunc: AlwaysPresentNotUserProvided}`},
			good: []string{
				`"enabled": {Type: schema.TypeBool, Optional: true, Description: "On.", DiffSuppressFunc: hiddenWhenDynamic}`,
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
		{rule: sharedField, helper: "PropRunningRo", bad: []string{`"running": {Type: schema.TypeBool, Computed: true}`},
			good: []string{`"running": {Type: schema.TypeBool, Optional: true, Computed: true}`}},
		{rule: sharedField, helper: "PropInactiveRo", bad: []string{`"inactive": {Type: schema.TypeBool, Computed: true}`}},
		{rule: sharedField, helper: "PropMacAddressRw(description, true)",
			bad: []string{`"mac_address": {Type: schema.TypeString, Required: true, ValidateFunc: validateMac, DiffSuppressFunc: MacAddressEqual}`},
			good: []string{
				`"mac_address": PropMacAddressRw("MAC address.", true)`,
				// Left out, it shows a change, which PropMacAddressRw hides.
				`"mac_address": {Type: schema.TypeString, Optional: true, ValidateFunc: validateMac, DiffSuppressFunc: MacAddressEqual}`,
				// PropMacAddressRw compares in its own way.
				`"mac_address": {Type: schema.TypeString, Required: true, ValidateFunc: validateMac}`,
				`"mac_address": {Type: schema.TypeString, Required: true, ValidateFunc: validateMac, DiffSuppressFunc: maskedMacEqual}`,
			}},
		{rule: sharedField, helper: "PropMacAddressRw(description, false)",
			bad: []string{
				`"mac_address": {Type: schema.TypeString, Optional: true, ValidateFunc: validateMac, DiffSuppressFunc: NotUserProvidedOr(macEqual)}`,
				`"mac_address": {Type: schema.TypeString, Optional: true, ValidateFunc: validateMac, DiffSuppressFunc: NotUserProvidedOr(MacAddressEqual)}`,
			}},
		{rule: sharedField, helper: "PropVlanIdRw(description, true)",
			bad: []string{`KeyVlanId: {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntBetween(0, 4094)}`},
			good: []string{
				`KeyVlanId: {Type: schema.TypeInt, Required: true, ValidateFunc: validation.IntBetween(1, 4094)}`,
				`KeyVlanId: {Type: schema.TypeInt, Optional: true, ValidateFunc: validation.IntBetween(1, 4094), DiffSuppressFunc: AlwaysPresentNotUserProvided}`,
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
			} else if c.without != "" && strings.Contains(findings[i].message, c.without) {
				t.Errorf("%s: the message has %s: %s", c.rule.name, c.without, findings[i].message)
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

// Each value that a rule excludes has to do so by itself.
func TestRegexpRule(t *testing.T) {
	for _, c := range []struct {
		rule *rule
		form string // of the regular expression
		none []string
	}{
		{timeRegexp, `(\d+(ms|s|m)?)+`, notTimes},
		{macRegexp, `([0-9A-F]{2}:){5}[0-9A-F]{2}`, notMacs},
		{numberRegexp, `\d+`, notNumbers},
	} {
		if r := regexpRule(regexp.MustCompile("^(" + c.form + ")$")); r != c.rule {
			t.Errorf("%s does not report its own form", c.rule.name)
		}
		for _, v := range append(anyText, c.none...) {
			if r := regexpRule(regexp.MustCompile("^(" + c.form + "|" + regexp.QuoteMeta(v) + ")$")); r != nil {
				t.Errorf("%s: %s is advised for one that takes %q, too", c.form, r.name, v)
			}
		}
	}
	for _, form := range []string{
		`^(\d+[smh]?)+(-(\d+[smh]?)+)?$`, `^(\d+[smh])+(\.\.(\d+[smh])+)?$`, `^(\d+[smh]?)+(/(\d+[smh]?)+)?$`, `^!?(\d+[smh]?)+$`, // times
		`^([0-9A-F]{2}:){5}[0-9A-F]{2}(/([0-9A-F]{2}:){5}[0-9A-F]{2})?$`,
		`^-?\d+$`, `^!?\d+$`, `^\d+%?$`, `^-?\d+(\.\.-?\d+)?$`, // numbers
	} {
		if r := regexpRule(regexp.MustCompile(form)); r != nil {
			t.Errorf("%s is advised for %s", r.name, form)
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
		listElem: "listElem", ownCompare: "ownCompare", sharedField: "sharedField"}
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
		"line above": {src: "//helpers:allow port-range the router says so\n" + bad},
		"same line":  {src: bad + " //helpers:allow port-range the router says so"},
		"two lines above": {src: "//helpers:allow port-range the router says so\n\n" + bad, findings: 1,
			problem: "matches nothing"},
		"end of the line above": {src: "\"y\": PropCommentRw, //helpers:allow port-range the router says so\n" + bad,
			findings: 1, problem: "matches nothing"},
		"end of a line, and the next one": {src: bad + " //helpers:allow port-range the router says so\n" +
			strings.Replace(bad, "x", "y", 1), findings: 1},
		"with another comment": {src: "//helpers:allow port-range the router says so\n// A port.\n" + bad},
		"no reason":            {src: "//helpers:allow port-range\n" + bad, findings: 1, problem: "<reason>"},
		"unknown rule":         {src: "//helpers:allow ports the router says so\n" + bad, findings: 1, problem: "<rule>"},
		"other rule": {src: "//helpers:allow time-regexp the router says so\n" + bad, findings: 1,
			problem: "matches nothing"},
		"nothing to allow": {src: "//helpers:allow port-range the router says so\n\"x\": PropCommentRw,",
			problem: "matches nothing"},
	} {
		findings, problems := checkAttributes(t, "resource_x.go", c.src)
		if len(findings) != c.findings {
			t.Errorf("%s: %d findings, want %d: %v", name, len(findings), c.findings, findings)
		}
		if got := strings.Join(keys(problems, problem.String), "\n"); c.problem == "" && got != "" || !strings.Contains(got, c.problem) {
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
	z := finding{rule: "list-elem", file: "a.go", attribute: "z"}
	if got, want := rewrite(content, stale, []finding{z}),
		"# comment\nlist-elem a.go z\nlist-elem b.go y.z\nport-range a.go x\n"; got != want {
		t.Errorf("update wrote %q, want %q", got, want)
	}

	for name, c := range map[string]struct {
		list    string
		missing []finding
		files   []string
		want    int
	}{
		"a removed line":                    {list: "list-elem b.go y.z\n", files: []string{"a.go", "b.go"}},
		"a renamed file":                    {list: "port-range new.go x\nlist-elem b.go y.z\n", files: []string{"new.go", "b.go"}},
		"moved to another file":             {list: "port-range new.go x\n", files: []string{"a.go", "new.go"}, want: 1},
		"another attribute":                 {list: content + "port-range a.go new\n", files: []string{"a.go"}, want: 1},
		"another rule":                      {list: "mac-regexp new.go x\n", files: []string{"new.go"}, want: 1},
		"one more of the same":              {list: content + "port-range a.go x\n", files: []string{"a.go"}, want: 1},
		"a place that the list missed":      {list: content + "list-elem a.go z\n", missing: []finding{z}, files: []string{"a.go"}},
		"two for one place the list missed": {list: "list-elem a.go z\nlist-elem a.go z\n", missing: []finding{z}, files: []string{"a.go"}, want: 1},
	} {
		exists := func(file string) bool { return slices.Contains(c.files, file) }
		if res := added(list, c.missing, parseKnown(c.list), exists); len(res) != c.want {
			t.Errorf("%s: %v count as new, want %d", name, res, c.want)
		}
	}
}

// The process ends with the exit code of run.
func TestExitCode(t *testing.T) {
	if os.Getenv("HELPERS_MAIN") != "" {
		os.Args = []string{"helpers", "-x"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestExitCode$")
	cmd.Env = append(os.Environ(), "HELPERS_MAIN=1")
	if err := cmd.Run(); cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 2 {
		t.Errorf("a wrong flag ends with %v, want exit code 2", err)
	}
}

// TestRun runs the command in a repository of its own.
func TestRun(t *testing.T) {
	const (
		head  = "package routeros\n\nvar x = map[string]*schema.Schema{\n"
		port  = "\t\"%s\": {Type: schema.TypeInt, ValidateFunc: validation.IntBetween(0, 65535)},\n"
		fixed = "\t\"%s\": {Type: schema.TypeInt, ValidateFunc: Validation64k},\n"
		a, b  = "routeros/resource_a.go", "routeros/resource_b.go"
	)
	resource := func(form string, names ...string) string {
		res := head
		for _, n := range names {
			res += strings.ReplaceAll(form, "%s", n)
		}
		return res + "}\n"
	}
	// The merge base: a has a listed place, b none.
	right := map[string]string{a: resource(port, "p"), b: resource(fixed, "q"), knownFile: "# list\nport-range resource_a.go p\n",
		"tools/helpers/rules.go": "package main\n"}
	// The same with a list that is wrong: a line too many and one too few.
	wrong := map[string]string{a: resource(fixed, "p"), b: resource(port, "q"), knownFile: "# list\nport-range resource_a.go p\n",
		"tools/helpers/rules.go": "package main\n"}
	// A listed place with two lines, and an exception that nothing needs.
	twice := map[string]string{a: right[a], knownFile: right[knownFile] + "port-range resource_a.go p\n", "tools/helpers/rules.go": "package main\n"}
	badAllow := map[string]string{a: right[a], b: resource("\t//helpers:allow port-range so\n"+fixed, "q"), knownFile: right[knownFile],
		"tools/helpers/rules.go": "package main\n"}
	noRules := map[string]string{a: resource(port, "p"), b: resource(fixed, "q")}

	for name, c := range map[string]struct {
		base   map[string]string
		change map[string]string // "" deletes the file
		args   []string
		code   int
		want   []string // in the output
		list   string   // after -update
	}{
		"nothing changed":           {base: right, args: []string{"-base", "main"}},
		"without a base":            {base: right},
		"a new place":               {base: right, change: map[string]string{b: resource(port, "q")}, args: []string{"-base", "main"}, code: 1, want: []string{"resource_b.go:4: q: ", "Validation64k", "1 problems"}},
		"a new file":                {base: right, change: map[string]string{"routeros/resource_c.go": resource(port, "r")}, args: []string{"-base", "main"}, code: 1, want: []string{"resource_c.go:4"}},
		"a new line":                {base: right, change: map[string]string{b: resource(port, "q"), knownFile: "port-range resource_a.go p\nport-range resource_b.go q\n"}, args: []string{"-base", "main"}, code: 1, want: []string{"is new", "1 problems"}},
		"a line without use":        {base: right, change: map[string]string{knownFile: right[knownFile] + "port-range resource_b.go q\n"}, args: []string{"-base", "main"}, code: 1, want: []string{"no longer matches", "1 problems"}},
		"a corrected place":         {base: right, change: map[string]string{a: resource(fixed, "p")}, args: []string{"-base", "main"}, code: 1, want: []string{"no longer matches", "-update"}},
		"corrected, updated":        {base: right, change: map[string]string{a: resource(fixed, "p")}, args: []string{"-base", "main", "-update"}, list: "# list\n"},
		"updated, no base":          {base: right, change: map[string]string{a: resource(fixed, "p")}, args: []string{"-update"}, list: "# list\n"},
		"new, not updated":          {base: right, change: map[string]string{b: resource(port, "q")}, args: []string{"-base", "main", "-update"}, code: 1, want: []string{"resource_b.go"}, list: right[knownFile]},
		"a renamed file":            {base: right, change: map[string]string{a: "", "routeros/resource_c.go": right[a], knownFile: "port-range resource_c.go p\n"}, args: []string{"-base", "main"}},
		"a wrong exception":         {base: right, change: map[string]string{b: resource("\t//helpers:allow port-range so\n"+fixed, "q")}, args: []string{"-base", "main"}, code: 1, want: []string{"matches nothing"}},
		"a wrong exception on main": {base: badAllow, args: []string{"-base", "main"}, want: []string{"warning", "resource_b.go:4", "matches nothing"}},
		"another wrong exception there": {base: badAllow, change: map[string]string{b: strings.Replace(badAllow[b], "port-range so", "port-range", 1)},
			args: []string{"-base", "main"}, code: 1, want: []string{"<reason>", "1 problems"}},
		"the same, a line lower": {base: badAllow, change: map[string]string{b: strings.Replace(badAllow[b], "\n\n", "\n\n\n", 1)},
			args: []string{"-base", "main"}, want: []string{"warning", "resource_b.go:5", "matches nothing"}},
		"a copy again, with a line left over": {base: wrong, change: map[string]string{a: right[a]}, args: []string{"-base", "main"}, code: 1,
			want: []string{"resource_a.go:4", "left over", "1 problems"}},
		"the same, updated": {base: wrong, change: map[string]string{a: right[a]}, args: []string{"-base", "main", "-update"}, code: 1,
			want: []string{"resource_a.go:4", "left over", "1 problems"}},
		"the same, without its line": {base: wrong, change: map[string]string{a: right[a], knownFile: "# list\n"}, args: []string{"-base", "main"},
			code: 1, want: []string{"resource_a.go:4", "1 problems"}},
		"one line too many removed": {base: twice, change: map[string]string{knownFile: right[knownFile]}, args: []string{"-base", "main"}},
		"wrong on main":             {base: wrong, args: []string{"-base", "main"}, want: []string{"warning", "no longer matches", "resource_b.go:4", "-base origin/main -update"}},
		"wrong, without base":       {base: wrong, code: 1, want: []string{"no longer matches", "resource_b.go:4", "2 problems"}},
		"wrong, and one more":       {base: wrong, change: map[string]string{b: resource(port, "q", "r")}, args: []string{"-base", "main"}, code: 1, want: []string{"warning", "r: ", "1 problems"}},
		"wrong, new rules":          {base: wrong, change: map[string]string{"tools/helpers/rules.go": "package main\n\n"}, args: []string{"-base", "main"}, code: 1, want: []string{"2 problems"}},
		"wrong, a new file of rules": {base: wrong, change: map[string]string{"tools/helpers/more.go": "package main\n"},
			args: []string{"-base", "main"}, code: 1, want: []string{"2 problems"}},
		"wrong, only a test": {base: wrong, change: map[string]string{"tools/helpers/a_test.go": "package main\n"},
			args: []string{"-base", "main"}, want: []string{"warning"}},
		"wrong, updated": {base: wrong, args: []string{"-base", "main", "-update"}, list: "# list\nport-range resource_b.go q\n"},
		"the first list": {base: noRules, change: map[string]string{knownFile: "# list\n", "tools/helpers/rules.go": "package main\n"},
			args: []string{"-base", "main", "-update"}, list: "# list\nport-range resource_a.go p\n"},
		"no such base": {base: right, args: []string{"-base", "nowhere"}, code: 2, want: []string{"merge-base"}},
		"no such flag": {base: right, args: []string{"-x"}, code: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			write := func(files map[string]string) {
				for name, content := range files {
					if content == "" {
						if err := os.Remove(name); err != nil {
							t.Fatal(err)
						}
						continue
					}
					if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."},
				{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "base"}} {
				if args[0] == "add" {
					write(c.base)
				}
				if _, err := git(args...); err != nil {
					t.Fatal(err)
				}
			}
			write(c.change)
			var out strings.Builder
			if code := run(c.args, &out); code != c.code {
				t.Errorf("exit code %d, want %d", code, c.code)
			}
			for _, w := range c.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("no %q in the output", w)
				}
			}
			if len(c.want) == 0 && c.code == 0 && out.Len() > 0 {
				t.Error("it reports something")
			}
			if c.list != "" {
				if got, err := os.ReadFile(knownFile); err != nil || string(got) != c.list {
					t.Errorf("the list is %q, want %q (%v)", got, c.list, err)
				}
			}
			if t.Failed() {
				t.Log(out.String())
			}
		})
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

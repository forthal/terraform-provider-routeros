package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The arguments that the rules of a firewall match packets by: many menus have
// the same ones, and the dumps show a part of what they take.

// matcher is how the provider has such an argument. An empty kind: not one of them.
type matcher struct{ kind, validate, compare, elem string }

var reFirewallMenu = regexp.MustCompile(`^/ip(v6)?/firewall/(filter|nat|mangle|raw)$`)

// firewallMatchers are arguments whose syntax the console cuts off after the
// first part: dst-limit is no number, but 10,5,dst-address.
var firewallMatchers = map[string]matcher{
	"connection-bytes": {kind: "String"},
	"dst-limit":        {kind: "String"},
	"ipsec-policy": {kind: "String", validate: "validation.StringMatch(regexp.MustCompile(`^(in|out)\\s?,\\s?(ipsec|none)$`), " +
		`"Value must be written in the following format: direction, policy.")`},
	"psd":    {kind: "String"},
	"random": {kind: "String", validate: "firewallRuleIntBetween(1, 99)"},
}

// bridgeMatchers are those of the rules of a bridge. Most of the values are a name
// or its number.
var bridgeMatchers = map[string]matcher{
	"arp-gratuitous":  {kind: "String", validate: "firewallRuleBoolValidate", compare: "firewallRuleBoolSuppress"}, // yes, no and not set
	"arp-opcode":      named("arpOpcodes"),
	"arp-packet-type": named("arpPacketTypes"),
	"ip-protocol":     named("ipProtocols"),
	"mac-protocol":    named("macProtocols"),
	"new-priority":    named("newPriorities"),
	"stp-flags":       named("stpFlags"),
	"stp-type":        named("stpTypes"),
	"vlan-encap":      named("macProtocols"),
}

func named(names string) matcher {
	return matcher{kind: "String", validate: names + ".Validate", compare: names + ".Equal"}
}

var (
	rePortList  = regexp.MustCompile(`Range\[,Port\].*\n(?s:.*)Start\[-End\]`)
	rePortRange = regexp.MustCompile(`^\[!\]Min\[-Max\]\n(Num\n0\.\.65535\s+\(integer number\)\n){2}$`)
	reTypeList  = regexp.MustCompile(`^\[!\]\w+\n([a-z|-]+)\[,\w+\*\]\n$`)
)

// matcherOf knows them by the name in a menu of a firewall, and elsewhere by a !
// in the syntax, which stands for everything else. What it does not know stays a
// gap.
func matcherOf(menu, arg string, t rosType, syntax argSyntax, list, words, mac bool) matcher {
	if reFirewallMenu.MatchString(menu) {
		if m, ok := firewallMatchers[arg]; ok {
			return m
		}
	}
	if regexp.MustCompile(`^/interface/bridge/(filter|nat)$`).MatchString(menu) {
		if m, ok := bridgeMatchers[arg]; ok {
			return m
		}
	}
	text := syntaxText(syntax)
	if !strings.Contains(text, "[!]") {
		return matcher{}
	}
	numbers := len(t.Ints) > 0 && len(t.Words) == 0 && !t.Other && !t.String && !t.Hex
	lo, hi := int64(0), int64(0)
	if len(t.Ints) > 0 {
		lo, hi = bounds(t.Ints)
	}
	types := reTypeList.FindStringSubmatch(text)
	switch {
	case mac && !list && strings.Contains(text, "/Mask"):
		return matcher{kind: "String", validate: "ValidationMacAddressWithMask", compare: "macEqual"}
	case mac && !list:
		return matcher{kind: "String", validate: "ValidationMacAddress", compare: "MacAddressEqual"}
	case rePortList.MatchString(text):
		return matcher{kind: "Set", elem: "PortListElem(0)"}
	case rePortRange.MatchString(text):
		return matcher{kind: "String", validate: "numberRange{negated: true}.Validate", compare: "numberRange{negated: true}.Equal"}
	case strings.HasPrefix(text, "[!]Start-End,Day\n"):
		return matcher{kind: "Set", elem: "TimeMatcherElem()", compare: "TimeMatcherEqual"}
	case types != nil:
		return matcher{kind: "Set", elem: "NegatableListElem(" + goWords(strings.Split(types[1], "|")) + ")"}
	case strings.HasPrefix(text, "[!]Address/Netmask\nA.B.C.D    (IP address)\n"):
		return matcher{kind: "String", validate: "ValidationIpAddress"}
	case strings.HasSuffix(text, "    (IP address range)\n"):
		return matcher{kind: "String", compare: "ImplicitSingleHostCIDR4"}
	case strings.HasSuffix(text, "    (IPv6 prefix)\n"):
		return matcher{kind: "String", compare: "ImplicitSingleHostCIDR6"}
	case list && words && !strings.Contains(text, "..."):
		return matcher{kind: "Set", elem: "NegatableListElem(" + goWords(t.Words) + ")"}
	case list || lo != 0:
	case numbers:
		n := fmt.Sprintf("bridgeFilterNumber(%d)", hi)
		return matcher{kind: "String", validate: n + ".Validate", compare: n + ".Equal"}
	case words && !strings.Contains(text, "..."): // the console cuts a long list
		var all []string
		for _, w := range t.Words {
			all = append(all, w, "!"+w)
		}
		return matcher{kind: "String", validate: "validation.StringInSlice([]string{" + goWords(all) + "}, false)"}
	}
	return matcher{}
}

// takesNegated tells whether a validation knows the ! itself.
func takesNegated(validate string) bool {
	return regexp.MustCompile(`^(ValidationMacAddress|ValidationIpAddress|\w+\.Validate$|firewallRuleBool|numberRange\{negated|bridgeFilterNumber|firewallRuleIntBetween|validation.StringMatch)|"!`).MatchString(validate)
}

var reLength = regexp.MustCompile(`^string value(?:, min length (\d+))?, max length (\d+)$`)

// lengthOf is the length of a text that the syntax gives.
func lengthOf(syntax argSyntax) (lo, hi int, ok bool) {
	if len(syntax.Syntax) != 1 {
		return 0, 0, false
	}
	m := reLength.FindStringSubmatch(strings.TrimSpace(syntax.Syntax[0].Text))
	if m == nil {
		return 0, 0, false
	}
	lo, _ = strconv.Atoi(m[1])
	hi, err := strconv.Atoi(m[2])
	return lo, hi, err == nil
}

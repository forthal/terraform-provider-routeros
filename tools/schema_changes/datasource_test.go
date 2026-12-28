package main

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// datasourceLeftOut are arguments of a menu that the data source of the menu
// has no attribute for on purpose, with the reason.
var datasourceLeftOut = map[string]string{
	"/ip/address broadcast":                "only taken: an address is reported with its prefix length",
	"/ip/address netmask":                  "only taken: an address is reported with its prefix length",
	"/interface/bridge/filter 802.3-sap":   "no name of an attribute can have a dot; the resource does not have it either",
	"/interface/bridge/filter 802.3-type":  "no name of an attribute can have a dot; the resource does not have it either",
	"/interface/bridge/filter passthrough": "never reported for mark-packet, so nobody can tell yes from no",
}

// resourceOnly are attributes of resources that RouterOS does not report.
var resourceOnly = []string{"numbers", "place_before"}

// A data source has an attribute for everything that can be set in its menu.
// What is set, RouterOS reports, and a field without an attribute is a warning
// for the user, and lost. The dumps do not have fields that are only read: those
// that the resource of the menu has are compared, too.
func TestDatasourceFields(t *testing.T) {
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	firewalls := map[string]string{"routeros_firewall": "/ip/firewall/", "routeros_ip_firewall": "/ip/firewall/",
		"routeros_ipv6_firewall": "/ipv6/firewall/"}
	leftOut := map[string]bool{}
	compared, negatable := 0, 0
	for name, ds := range routeros.Provider().DataSourcesMap {
		for list, attr := range ds.Schema {
			items, ok := attr.Elem.(*schema.Resource)
			if !ok || list == routeros.KeyMatch {
				continue
			}
			path, ok := firewalls[name]
			switch p := ds.Schema[routeros.MetaResourcePath]; {
			case ok && list == "rules":
				path += "filter"
			case ok:
				path += routeros.SnakeToKebab(list)
			case p != nil:
				path = p.Default.(string)
			default:
				t.Errorf("%s: no menu for %s", name, list)
				continue
			}
			missing := map[string]bool{}
			negated := map[string]bool{}
			skipped := ""
			// A generated one does not ask for a secret, and says so.
			secret := func(res *schema.Resource, a string) bool {
				return res.Schema[a] != nil && res.Schema[a].Sensitive && strings.Contains(ds.Description, "`"+a+"`")
			}
			secrets := map[string]bool{}
			if skip := ds.Schema[routeros.MetaSkipFields]; skip != nil {
				skipped = skip.Default.(string)
			}
			for _, res := range routeros.Provider().ResourcesMap {
				if p := res.Schema[routeros.MetaResourcePath]; p == nil || p.Default != path {
					continue
				}
				for a := range res.Schema {
					if secret(res, a) {
						secrets[a] = true
						continue
					}
					if items.Schema[a] == nil && !strings.HasPrefix(a, "___") && !slices.Contains(resourceOnly, a) &&
						!strings.Contains(skipped, `"`+a+`"`) {
						missing[a] = true
					}
				}
			}
			for version, dump := range dumps {
				renamed := routeros.AttributeDrift(reNumeric.FindString(version), path)
				has := map[string]bool{}
				for a := range items.Schema {
					has[routeros.SnakeToKebab(a)] = true
					has[renamed[a]] = true
				}
				for _, arg := range dump.args(path) {
					compared++
					if attr := items.Schema[routeros.KebabToSnake(arg)]; attr != nil && takesNegation(dump[path+" "+arg]) {
						negatable++
						negated[arg] = attr.Type == schema.TypeInt || attr.Type == schema.TypeFloat || attr.Type == schema.TypeBool
					}
					switch key := path + " " + arg; {
					case has[arg]:
					case secrets[routeros.KebabToSnake(arg)]:
					case datasourceLeftOut[key] != "":
						leftOut[key] = true
					default:
						missing[arg] = true
					}
				}
			}
			maps.DeleteFunc(negated, func(_ string, fails bool) bool { return !fails })
			if len(negated) > 0 {
				t.Errorf("%s: %s: %s of %s can have a ! in front: make it a string, or one such item fails the read", name, list,
					strings.Join(slices.Sorted(maps.Keys(negated)), ", "), path)
			}
			if len(missing) > 0 {
				t.Errorf("%s: %s has no attribute for %s of %s", name, list,
					strings.Join(slices.Sorted(maps.Keys(missing)), ", "), path)
			}
		}
	}
	for key := range datasourceLeftOut {
		if !leftOut[key] {
			t.Errorf("%s: remove it from datasourceLeftOut", key)
		}
	}
	if negatable < 100 {
		t.Errorf("only %d arguments that take a !: the comparison does not work", negatable)
	}
	// 16 lists with a menu, in six dumps.
	if compared < 1000 {
		t.Errorf("only %d arguments compared: the comparison does not work", compared)
	}
}

// takesNegation tells whether the value of an argument can have a '!' in front.
func takesNegation(a argSyntax) bool {
	return len(a.Syntax) > 0 && strings.HasPrefix(strings.TrimSpace(a.Syntax[0].Text), "[!]")
}

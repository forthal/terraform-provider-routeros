package routeros

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// KeyMatch is the block next to every 'filter' of a data source. It looks for
// one of several values, which the map of strings of 'filter' cannot hold:
//
//	match {
//		property = "name"
//		values   = ["ether1", "ether2"]
//	}
const (
	KeyMatch         = "match"
	keyMatchProperty = "property"
	keyMatchValues   = "values"
)

// addMatchBlocks gives every data source with a 'filter' the block KeyMatch, also
// inside a block that has a 'filter' of its own (the sections of the firewall).
func addMatchBlocks(dataSources map[string]*schema.Resource) {
	for _, r := range dataSources {
		var items []string // the attributes of the items in the lists of the data source
		for _, attr := range r.Schema {
			block, ok := attr.Elem.(*schema.Resource)
			if !ok {
				continue
			}
			names := slices.Collect(maps.Keys(block.Schema))
			items = append(items, names...)
			if _, ok := block.Schema[KeyFilter]; ok {
				// Terraform returns the items in the same block.
				names = slices.DeleteFunc(names, func(name string) bool { return name == KeyFilter })
				block.Schema[KeyMatch] = propMatch(names)
			}
		}
		if _, ok := r.Schema[KeyFilter]; ok {
			r.Schema[KeyMatch] = propMatch(items)
		}
	}
}

// propMatch is the schema of the block KeyMatch for items with these attributes.
// A property that is none of them is an error in the plan: RouterOS would find
// nothing and not say why.
func propMatch(attributes []string) *schema.Schema {
	slices.Sort(attributes)
	attributes = slices.Compact(attributes)

	return &schema.Schema{
		Type:     schema.TypeList,
		Optional: true,
		Description: "Returns only the items that have one of several values. An item has to fit every block, " +
			"and `filter` as well.",
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				keyMatchProperty: {
					Type:         schema.TypeString,
					Required:     true,
					ValidateFunc: validation.StringInSlice(attributes, false),
					Description: "Name of an attribute of the returned items, for example `id`. Another name is an " +
						"error.",
				},
				keyMatchValues: {
					Type:     schema.TypeList,
					Required: true,
					MinItems: 1,
					// Not ListElem: a comma and a space are part of a value here.
					Elem: &schema.Schema{
						Type:         schema.TypeString,
						ValidateFunc: validation.StringIsNotEmpty,
					},
					Description: "The values, of which the item has to have one. An empty list and an empty value are " +
						"errors. Each value is looked for as in `filter`: a comma is part of it, no character needs URL " +
						"(percent) encoding, and `false` finds every item that the data source shows with `false`, " +
						"unless the description of the attribute says otherwise. " +
						"Where RouterOS has a list, such as the connection states of a firewall rule, a value is the " +
						"whole list as RouterOS shows it: `established,related`.",
				},
			},
		},
	}
}

// DatasourceRead reads the items of a data source into the attribute list. It asks the
// router only for the fields that the items have there: a large menu costs less, and what
// is left out, such as a secret, stays on the router.
func DatasourceRead(s map[string]*schema.Schema, list string) schema.ReadContextFunc {
	return datasourceRead(s, list, true)
}

// DatasourceReadAllFields is for the data sources that ask for no fields and get all of them.
func DatasourceReadAllFields(s map[string]*schema.Schema, list string) schema.ReadContextFunc {
	return datasourceRead(s, list, false)
}

func datasourceRead(s map[string]*schema.Schema, list string, onlyFields bool) schema.ReadContextFunc {
	return func(_ context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		path := s[MetaResourcePath].Default.(string)
		var args MikrotikItem
		attributes := s[list].Elem.(*schema.Resource).Schema
		if onlyFields {
			for name := range d.Get(KeyFilter).(map[string]any) {
				if attributes[name] == nil {
					return diag.Errorf("filter: %q is no attribute of the returned items", name)
				}
			}
			args = MikrotikItem{".proplist": strings.Join(datasourceProperties(attributes, path), ",")}
		}
		res, err := readDatasourceFields(d.Get(KeyFilter), d.Get(KeyMatch), s[list], path, args, m.(Client))
		if err != nil {
			return diag.FromErr(err)
		}
		for _, item := range *res {
			for name, a := range attributes {
				// RouterOS reports a flag that is set, and nothing else, without a value.
				if v, ok := item[routerPropertyName(path, name)]; ok && v == "" && onlyFields && a.Type == schema.TypeBool {
					item[routerPropertyName(path, name)] = "true"
				}
			}
		}
		return MikrotikResourceDataToTerraformDatasource(res, list, s, d)
	}
}

// datasourceProperties are the names that RouterOS has for the attributes of the items.
func datasourceProperties(attributes map[string]*schema.Schema, path string) (names []string) {
	for name := range attributes {
		names = append(names, routerPropertyName(path, name))
	}
	slices.Sort(names)
	return names
}

// readDatasourceItems reads the items of the menu at path that the 'filter' and
// the blocks KeyMatch of a data source find. list is the attribute that the
// items go into.
func readDatasourceItems(filter, match any, list *schema.Schema, path string, c Client) (*[]MikrotikItem, error) {
	return readDatasourceFields(filter, match, list, path, nil, c)
}

// readDatasourceFields is the same with arguments for print (.proplist).
func readDatasourceFields(filter, match any, list *schema.Schema, path string, args MikrotikItem, c Client) (*[]MikrotikItem, error) {
	attributes := list.Elem.(*schema.Resource).Schema
	var query []string
	found := map[string][][]string{} // the values an item may have, by property
	plain := true                    // only name=value, which ReadItemsFiltered can send

	m, _ := filter.(map[string]any)
	for name, value := range m {
		v := fmt.Sprint(value)
		words := valueWords(attributes, path, name, v)
		plain = plain && len(words) == 1 && strings.Contains(words[0], "=")
		query = append(query, words...)
		property := routerPropertyName(path, name)
		found[property] = append(found[property], []string{v})
	}
	blocks, _ := match.([]any)
	if len(blocks) == 0 && plain && len(args) == 0 {
		return ReadItemsFiltered(query, path, c)
	}

	// The same query on both transports. RouterOS puts the result of each
	// comparison on a stack, '#|' joins the upper two with "or", and at the end
	// all that is left has to be true. The '#|' comes after each further value,
	// so the stack stays short however many values there are.
	for _, block := range blocks {
		b, _ := block.(map[string]any)
		property, _ := b[keyMatchProperty].(string)
		elems, _ := b[keyMatchValues].([]any)
		if property == "" || len(elems) == 0 {
			// The schema refuses it. Without the block the query would find too much.
			return &[]MikrotikItem{}, fmt.Errorf("a block %q needs a %s and %s", KeyMatch, keyMatchProperty, keyMatchValues)
		}
		values := make([]string, len(elems))
		for i, elem := range elems {
			values[i] = fmt.Sprint(elem)
			query = append(query, valueWords(attributes, path, property, values[i])...)
			if i > 0 {
				query = append(query, "#|")
			}
		}
		name := routerPropertyName(path, property)
		found[name] = append(found[name], values)
	}

	items, err := PrintItems(path, query, args, c)
	if err != nil {
		return &[]MikrotikItem{}, err
	}
	for name, all := range found {
		for _, values := range all {
			if err := checkFoundItems(items, path, name, values...); err != nil {
				return &[]MikrotikItem{}, err
			}
		}
	}
	return &items, nil
}

// flagWords are the query words that find the items with a flag, and those
// without it, each with one result on the stack of RouterOS.
type flagWords struct{ yes, no []string }

// datasourceFlagWords are the bools of data sources that do not follow the rule
// of valueWords, by menu and attribute.
var datasourceFlagWords = map[string]flagWords{
	// RouterOS reports this flag without a value, and only for a blackhole route.
	// blackhole=true finds these alone, but not next to another condition; the
	// word without a value asks whether the item has the flag. The negation of
	// blackhole=true is right in both cases (RouterOS 7.24.8 to 7.26rc4).
	"/ip/route blackhole": {[]string{"blackhole"}, []string{"blackhole=true", "#!"}},
	// Other flags without a value: the syntax dumps have none for them. -name asks
	// whether the item lacks the flag, and is right next to every other word.
	// name=true with #! is not: it also finds an area with no-summaries.
	"/ipv6/route blackhole":           flagWithoutValue("blackhole"),
	"/routing/ospf/area no_summaries": flagWithoutValue("no-summaries"),
	"/routing/table fib":              flagWithoutValue("fib"),

	// A rule without it matches both, and with no only what is no fragment
	// (ADR-0005).
	"/ip/firewall/filter fragment": exactFlag("fragment"),
	"/ip/firewall/mangle fragment": exactFlag("fragment"),
	"/ip/firewall/nat fragment":    exactFlag("fragment"),
	// RouterOS can unset it, so "not set" is something else than no.
	"/ip/dhcp-server/lease allow_dual_stack_queue": exactFlag("allow-dual-stack-queue"),
	// Only for action=fasttrack-connection. Not measured: a virtual router does
	// not know it. So false stays what it was.
	"/ip/firewall/filter hw_offload": exactFlag("hw-offload"),

	// Always reported. Without '#!', a data source without conditions sends a
	// plain GET.
	"/ip/service dynamic": exactFlag("dynamic"),
}

// flagWithoutValue is for a flag that RouterOS reports without a value, and only
// where it is set (TestAccDatasourceFlagWords).
func flagWithoutValue(name string) flagWords {
	return flagWords{[]string{name}, []string{"-" + name}}
}

// exactFlag is for a flag where "not set" is something else than no.
func exactFlag(name string) flagWords {
	return flagWords{[]string{name + "=true"}, []string{name + "=false"}}
}

// notSetIsNotFalse is in the description of a flag that a data source shows as
// false also where it is not set, and that has exactFlag for this reason.
const notSetIsNotFalse = "It is `false` also where it is not set. `false` in `filter` and `" + KeyMatch +
	"` finds only the items where it is set to `no`."

// negatableNumber is the description of a number that RouterOS also takes with a
// '!' in front (tools/schema_changes compares these with the syntax dumps).
const negatableNumber = "A number as text, `3`, or with a `!` in front if the rule matches every other number, `!3`. " +
	"It is empty where it is not set."

// valueWords returns the query words for the items that have the value: one
// result on the stack of RouterOS.
//
// A bool of the data source is false for all items where RouterOS does not
// report true, so false is "not true". RouterOS leaves many flags out of its
// reply while they are not set (disabled of a route, log of a firewall rule),
// and name=false does not find these. datasourceFlagWords has the exceptions.
func valueWords(attributes map[string]*schema.Schema, path, name, value string) []string {
	word := routerPropertyName(path, name) + "="
	attr, ok := attributes[name]
	if !ok || attr.Type != schema.TypeBool {
		return []string{word + value}
	}
	words, ok := datasourceFlagWords[path+" "+name]
	if !ok {
		words = flagWords{[]string{word + "true"}, []string{word + "true", "#!"}}
	}
	switch value {
	case "true", "yes":
		return words.yes
	case "false", "no":
		return words.no
	}
	return []string{word + value}
}

// routerPropertyName returns the name that RouterOS has for an attribute of the
// items of a data source: MikrotikResourceDataToTerraformDatasource the other
// way round.
func routerPropertyName(path, name string) string {
	if name == "id" {
		return Id.String()
	}
	if renamed, ok := AttributeDrift(RouterOSVersion, path)[name]; ok {
		return renamed
	}
	return SnakeToKebab(name)
}

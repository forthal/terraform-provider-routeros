package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"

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
						"errors. Each value is looked for as in `filter`: a comma is part of it, and no character needs " +
						"URL (percent) encoding. Where RouterOS has a list, such as the connection states of a firewall " +
						"rule, a value is the whole list as RouterOS shows it: `established,related`.",
				},
			},
		},
	}
}

// readDatasourceItems reads the items of the menu at path that the 'filter' and
// the blocks KeyMatch of a data source find.
func readDatasourceItems(filter, match any, path string, c Client) (*[]MikrotikItem, error) {
	words := datasourceFilterWords(filter, path)
	blocks, _ := match.([]any)
	if len(blocks) == 0 {
		return ReadItemsFiltered(words, path, c)
	}

	// The same query on both transports. RouterOS puts the result of each
	// comparison on a stack, '#|' joins the upper two with "or", and at the end
	// all that is left has to be true. The '#|' comes after each further value,
	// so the stack stays short however many values there are.
	query := slices.Clone(words)
	found := map[string][][]string{} // the values an item may have, by property
	for _, word := range words {
		name, value, _ := strings.Cut(word, "=")
		found[name] = append(found[name], []string{value})
	}
	for _, block := range blocks {
		b, _ := block.(map[string]any)
		property, _ := b[keyMatchProperty].(string)
		elems, _ := b[keyMatchValues].([]any)
		if property == "" || len(elems) == 0 {
			// The schema refuses it. Without the block the query would find too much.
			return &[]MikrotikItem{}, fmt.Errorf("a block %q needs a %s and %s", KeyMatch, keyMatchProperty, keyMatchValues)
		}
		name := routerPropertyName(path, property)
		values := make([]string, len(elems))
		for i, elem := range elems {
			values[i] = fmt.Sprint(elem)
			query = append(query, name+"="+values[i])
			if i > 0 {
				query = append(query, "#|")
			}
		}
		found[name] = append(found[name], values)
	}

	items, err := PrintItems(path, query, nil, c)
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

// datasourceFilterWords returns the 'filter' of a data source as name=value,
// with the names that RouterOS has.
func datasourceFilterWords(filter any, path string) []string {
	var words []string
	m, _ := filter.(map[string]any)
	for name, value := range m {
		words = append(words, fmt.Sprintf("%s=%v", routerPropertyName(path, name), value))
	}
	return words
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

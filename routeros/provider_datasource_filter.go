package routeros

import (
	"fmt"
)

// readDatasourceItems reads the items of the menu at path that the filter of a
// data source finds.
func readDatasourceItems(filter any, path string, c Client) (*[]MikrotikItem, error) {
	return ReadItemsFiltered(datasourceFilterWords(filter, path), path, c)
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

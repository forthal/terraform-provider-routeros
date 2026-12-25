package routeros

import (
	"fmt"
	"maps"
)

// inBothTables are the menus that a table by hand and the generated one have.
var inBothTables []string

// withGenerated adds to a table what the generated resources have for it
// (provider_generated.go, ADR-0007). A menu is in one of the two: when a resource
// moves to the generator, its entries by hand go (TestGeneratedTables).
func withGenerated[V any](byHand, generated map[string]V) map[string]V {
	for path := range generated {
		if _, ok := byHand[path]; ok {
			inBothTables = append(inBothTables, fmt.Sprintf("%s in a %T", path, byHand))
		}
	}
	maps.Copy(byHand, generated)
	return byHand
}

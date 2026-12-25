package main

import (
	"slices"
	"testing"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// The menus that a probe of the existing resources goes through: those where a
// removal goes unseen, until a measurement answers it.
func TestUnsourced(t *testing.T) {
	resources := routeros.Provider().ResourcesMap
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	info, err := loadMenus("menus/7.25.3.txt")
	if err != nil {
		t.Fatal(err)
	}
	stable := dumps["7.25.3"]
	all := unsourced(resources, stable, info, nil)
	n := 0
	for _, args := range all {
		n += len(args)
	}
	if n == 0 {
		t.Fatal("nothing to measure in the provider")
	}
	t.Logf("%d arguments of %d menus", n, len(all))
	// A measured one is not measured again.
	for menu, args := range all {
		less := unsourced(resources, stable, info, map[string]clearBehavior{menu + " " + args[0]: {Obs: clearDone, Ways: []string{"empty"}}})
		if slices.Contains(less[menu], args[0]) {
			t.Errorf("%s %s again", menu, args[0])
		}
		break
	}
}

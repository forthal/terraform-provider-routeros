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
	// A measured one is not measured again, and one without a verdict is.
	for menu, args := range all {
		for obs, again := range map[clearObservation]bool{clearDone: false, clearDiffers: false, clearNever: false, clearUnknown: true} {
			less := unsourced(resources, stable, info, map[string]clearBehavior{menu + " " + args[0]: {Obs: obs}})
			if slices.Contains(less[menu], args[0]) != again {
				t.Errorf("%s %s, %s: want it again %v", menu, args[0], obs, again)
			}
		}
		break
	}
}

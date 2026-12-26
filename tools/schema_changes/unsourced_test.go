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

// The two names of -menu: the menus with something left to measure, and all of them,
// where a verdict in cleared/ leaves nothing out. Neither has a menu that locks somebody out.
func TestProviderMenus(t *testing.T) {
	resources := routeros.Provider().ResourcesMap
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	info, err := loadMenus("menus/7.25.3.txt")
	if err != nil {
		t.Fatal(err)
	}
	dump := dumps["7.25.3"]
	done := map[string]clearBehavior{}
	for key := range dump {
		done[key] = clearBehavior{Obs: clearNever}
	}
	some, n := providerMenus(existingMenus, resources, dump, info, nil)
	none, _ := providerMenus(existingMenus, resources, dump, info, done)
	every, all := providerMenus(everyMenu, resources, dump, info, done)
	if len(some) == 0 || len(none) != 0 || len(every) <= len(some) || all <= n {
		t.Errorf("%d menus with %d arguments, %d when all are measured, %d menus with %d arguments again", len(some), n, len(none), len(every), all)
	}
	for _, path := range every {
		if skipPath(path) || hardwareSkip(path, "") || freshSkip[path] {
			t.Errorf("%s is left alone, and is among them", path)
		}
	}
	for _, path := range some {
		if !slices.Contains(every, path) {
			t.Errorf("%s is not among all", path)
		}
	}
	t.Logf("%d menus again", len(every))
}

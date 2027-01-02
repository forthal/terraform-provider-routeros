package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// writeOnlySteps are the steps for the secrets of the test that have a write-only twin, or none:
//
//  1. created with the first values, and the secrets through their twins
//  2. everything else changed, and not the version: the router keeps the first secrets, also where another one is in the
//     configuration. That shows an update that needs the secret next to the others, or a RouterOS that clears it without it
//  3. another version: the router has the second secrets
//
// The state never has a secret.
func (r *lifecycleRun) writeOnlySteps(t *testing.T, create, update map[string]any) []resource.TestStep {
	t.Helper()
	first, second, plain, changed := map[string]any{}, map[string]any{}, maps.Clone(create), maps.Clone(update)
	for _, name := range writeOnlyTable[r.resource] {
		if _, ok := create[name].(string); ok {
			first[name], second[name] = create[name], update[name]
			delete(plain, name)
			delete(changed, name)
		}
	}
	if len(first) == 0 {
		return nil
	}
	for name := range r.replaced {
		if v, ok := plain[name]; ok {
			changed[name] = v
		}
	}
	step := func(others, secrets, onRouter map[string]any, version int, action plancheck.ResourceActionType) resource.TestStep {
		var twins strings.Builder
		for _, name := range slices.Sorted(maps.Keys(secrets)) {
			fmt.Fprintf(&twins, "  %[1]s_wo = %[2]s\n  %[1]s_wo_version = %[3]d\n", name, hclValue(secrets[name]), version)
		}
		want := maps.Clone(others)
		maps.Copy(want, onRouter)
		s := r.step(others, r.expectSet(want))
		s.Config = strings.TrimSuffix(s.Config, "}\n") + twins.String() + "}\n"
		s.Check = resource.ComposeAggregateTestCheckFunc(s.Check, r.checkNoSecret(first, second))
		return r.action(s, action)
	}
	steps := []resource.TestStep{step(plain, first, first, 1, plancheck.ResourceActionCreate)}
	if _, skipped := r.own.skip[stepUpdate]; skipped || sameValues(first, second) {
		return steps
	}
	if !sameValues(plain, changed) {
		steps = append(steps, step(changed, second, first, 1, plancheck.ResourceActionUpdate))
	}
	return append(steps, step(changed, second, second, 2, plancheck.ResourceActionUpdate))
}

// checkNoSecret checks that no attribute of the resource has one of the secrets.
func (r *lifecycleRun) checkNoSecret(secrets ...map[string]any) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for attribute, v := range s.RootModule().Resources[r.address()].Primary.Attributes {
			for _, some := range secrets {
				for name, secret := range some {
					if attribute == name || v == secret && len(v) > 3 {
						return fmt.Errorf("the state has %s, which should have been %s_wo only", attribute, name)
					}
				}
			}
		}
		return nil
	}
}

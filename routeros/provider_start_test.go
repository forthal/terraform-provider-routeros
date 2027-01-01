package routeros

import (
	"fmt"
	"maps"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Every command of Terraform starts the provider, some more than once. So what the start does for an
// attribute must not depend on how many others its resource has, as when it reads the whole schema for each of
// them. This counts allocations and not time: a busy machine has the same number.
func TestProviderStartReadsEachSchemaOnce(t *testing.T) {
	resources := 0
	allocations := func(more int) float64 {
		p := Provider()
		resources = len(p.ResourcesMap)
		for name, r := range p.ResourcesMap {
			larger := *r // Resources can share a schema.
			larger.Schema = maps.Clone(r.Schema)
			for i := range more {
				larger.Schema[fmt.Sprintf("one_more_%d", i)] = &schema.Schema{Type: schema.TypeString, Optional: true, DiffSuppressFunc: AlwaysPresentNotUserProvided}
			}
			p.ResourcesMap[name] = &larger
		}
		return testing.AllocsPerRun(1, func() {
			if _, err := providerServer(p).GetProviderSchema(t.Context(), &tfprotov5.GetProviderSchemaRequest{}); err != nil { // With the descriptions.
				t.Error(err)
			}
		})
	}
	none, some, many := allocations(0), allocations(25), allocations(125)
	first, next := (some-none)/float64(25*resources), (many-some)/float64(100*resources)
	t.Logf("allocations for each of the first 25 attributes more: %.1f, for each of the next 100: %.1f", first, next)
	if next > 2*first {
		t.Errorf("with 25 attributes more in each resource, the start of the provider makes %.1f allocations for each of them, and %.1f for each of "+
			"the next 100: something reads a whole schema for each of its attributes", first, next)
	}
}

func BenchmarkProviderStart(b *testing.B) {
	for b.Loop() {
		providerServer(Provider())
	}
}

func BenchmarkProviderSchema(b *testing.B) {
	s := NewProviderServer()
	for b.Loop() {
		if _, err := s.GetProviderSchema(b.Context(), &tfprotov5.GetProviderSchemaRequest{}); err != nil {
			b.Fatal(err)
		}
	}
}

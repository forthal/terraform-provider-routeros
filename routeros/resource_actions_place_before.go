package routeros

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// DefaultUpdateSkipPlaceBefore updates an item without sending place_before:
// RouterOS takes place-before only when an item is added, and rejects it in a
// set ("unknown parameter place-before").
func DefaultUpdateSkipPlaceBefore(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		return ResourceUpdate(ctx, schemaWithSkipFields(s, KeyPlaceBefore), d, m)
	}
}

// schemaWithSkipFields returns a copy of the schema whose MetaSkipFields also
// lists the fields; the schema itself is not changed. Terraform updates items
// in parallel, and changing the shared schema for one call would change it for
// the calls running at the same time.
func schemaWithSkipFields(s map[string]*schema.Schema, fields ...string) map[string]*schema.Schema {
	c := make(map[string]*schema.Schema, len(s)+1)
	for k, v := range s {
		c[k] = v
	}

	skip := PropSkipFields(fields...)
	if sf, ok := s[MetaSkipFields]; ok && sf != nil {
		copied := *sf
		if def, _ := copied.Default.(string); def != "" {
			copied.Default = def + "," + skip.Default.(string)
		} else {
			copied.Default = skip.Default
		}
		skip = &copied
	}
	c[MetaSkipFields] = skip

	return c
}

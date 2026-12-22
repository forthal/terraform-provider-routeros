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

// updateWithoutLeftOut sends only what the configuration has or the plan
// changes. The other attributes are in the state with the values of the router,
// which a change of another attribute can replace (the network of a ZeroTier
// instance): they are read again and not sent back.
func updateWithoutLeftOut(s map[string]*schema.Schema, read crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		leftOut := unchangedLeftOut(s, d)
		if diags := ResourceUpdate(ctx, schemaWithSkipFields(s, leftOut...), d, m); diags.HasError() {
			d.Partial(true) // the state must not have the values that were not written
			return diags
		}
		return readAnew(s, read, leftOut...)(ctx, d, m)
	}
}

// unchangedLeftOut returns the optional attributes that are not in the
// configuration and that the plan does not change.
func unchangedLeftOut(s map[string]*schema.Schema, d *schema.ResourceData) (names []string) {
	config := d.GetRawConfig()
	if config.IsNull() {
		return nil
	}
	for name, attr := range s {
		if !reMetadataFields.MatchString(name) && attr.Optional && attr.Default == nil && config.GetAttr(name).IsNull() &&
			!d.HasChange(name) {
			names = append(names, name)
		}
	}
	return names
}

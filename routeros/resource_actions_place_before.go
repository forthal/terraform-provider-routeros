package routeros

import (
	"context"
	"slices"

	"github.com/hashicorp/go-cty/cty"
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
// the calls running at the same time. Without fields it is a copy all the same,
// as queueTypeUpdate changes an attribute in it.
func schemaWithSkipFields(s map[string]*schema.Schema, fields ...string) map[string]*schema.Schema {
	c := make(map[string]*schema.Schema, len(s)+1)
	for k, v := range s {
		c[k] = v
	}

	if len(fields) == 0 {
		return c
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
// configuration and that the plan does not change. An empty text is a value for
// those whose removal a plan shows: leftOutServer plans a new one.
func unchangedLeftOut(s map[string]*schema.Schema, d *schema.ResourceData) (names []string) {
	config := d.GetRawConfig()
	if config.IsNull() {
		return nil
	}
	shown := shownWhenLeftOut(s)
	for name, attr := range s {
		if !reMetadataFields.MatchString(name) && attr.Optional && attr.Default == nil && isLeftOut(config.GetAttr(name)) &&
			(config.GetAttr(name).IsNull() || !slices.Contains(shown, name)) &&
			!d.HasChange(name) && !removedFromConfig(d, name) { // HasChange does not see the removal of a false or 0.
			names = append(names, name)
		}
	}
	return names
}

// isLeftOut reports whether an attribute has no value in the configuration. An
// empty text, such as that of a variable, is none.
func isLeftOut(config cty.Value) bool {
	return config.IsNull() || config.IsKnown() && config.Type() == cty.String && config.AsString() == ""
}

// staysLeftOut reports whether an update does not send an attribute because it
// is not in the configuration and the plan does not change it (isEmpty). What
// writes another form of a value into the attributes before an update has to
// leave it alone: isEmpty takes a value that the plan does not have for one
// that the resource itself has set, and sends it.
func staysLeftOut(d *schema.ResourceData, name string) bool {
	config := d.GetRawConfig()
	return d.Id() != "" && !d.IsNewResource() && !config.IsNull() && config.GetAttr(name).IsNull() && !d.HasChange(name)
}

// createWithoutEmpty does not send the attributes that are empty, so that
// RouterOS picks their value as if they were left out.
func createWithoutEmpty(s map[string]*schema.Schema, names ...string) schema.CreateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		names := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return d.Get(name).(string) != "" })
		if len(names) == 0 {
			return ResourceCreate(ctx, s, d, m)
		}
		if diags := ResourceCreate(ctx, schemaWithSkipFields(s, names...), d, m); diags.HasError() {
			return diags
		}
		return ResourceRead(ctx, s, d, m) // the skipped ones are not read either
	}
}

// unknownWith is for an attribute that RouterOS derives from another one: left
// out, it is not known before the apply when the other one changes.
func unknownWith(name, source string) schema.CustomizeDiffFunc {
	return func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
		config := d.GetRawConfig()
		// HasChange is true for a value that is only written in another form (DiffSuppressFunc).
		changed := len(d.GetChangedKeysPrefix(source)) > 0
		if d.Id() == "" || config.IsNull() || !changed || !isLeftOut(config.GetAttr(name)) {
			return nil
		}
		return d.SetNewComputed(name)
	}
}

package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// explain returns the text of the error for an attribute that was removed from
// the configuration and cannot be cleared: what the router has, why the provider
// does not clear it, what to do, and apart from that a note for a destroy.
// Terraform breaks the lines at the width of the terminal, but not those that
// start with a space: the ones to copy.
func (c clearing) explain(s map[string]*schema.Schema, name string, now cty.Value) string {
	has, keep := "a value for "+name+", which is not shown here", "To keep it, put "+name+" back into the resource, with the value it had."
	if line, ok := configuredLine(s, name, now); ok {
		has, keep = line, "To keep it, put this line back into the resource:\n  "+line
	}
	parts := []string{fmt.Sprintf("The router has %s. %s Nothing of this resource was changed on the router.", has, c.refused), keep}
	if now.Type() == cty.Bool && now.True() {
		parts = append(parts, "Or turn it off:\n  "+name+" = false")
	}
	if c.or != "" {
		parts = append(parts, c.or)
	}
	return strings.Join(append(parts, "Only if you want to destroy the resource: terraform destroy -refresh=false does it without a change of the configuration."), "\n\n")
}

// removalErrors has an error for each removed attribute that RouterOS cannot clear.
func (r leftOutResource) removalErrors(removed removedValues, refused map[string]clearing) (diags []*tfprotov5.Diagnostic) {
	for _, name := range slices.Sorted(maps.Keys(refused)) {
		diags = append(diags, &tfprotov5.Diagnostic{
			Severity:  tfprotov5.DiagnosticSeverityError,
			Summary:   name + " cannot be removed from the configuration",
			Detail:    refused[name].explain(r.schema, name, removed[name]),
			Attribute: tftypes.NewAttributePath().WithAttributeName(name),
		})
	}
	return diags
}

// firstApplyWarning names what the first apply after an import, or after the
// update from a release before this, takes away from the router, and what it
// cannot. Terraform shows the full text of only one of several warnings with
// the same summary, so the names are in it.
func (r leftOutResource) firstApplyWarning(removed removedValues, refused map[string]clearing, replaced bool) *tfprotov5.Diagnostic {
	lines := func(names []string) string {
		var b strings.Builder
		for _, name := range names {
			line, ok := configuredLine(r.schema, name, removed[name])
			if !ok {
				line = name + " (its value is not shown here)"
			}
			b.WriteString("\n  " + line)
		}
		return b.String()
	}
	names := slices.Sorted(maps.Keys(removed))
	detail := "Only the router has these values, not the configuration:" + lines(names) +
		"\n\nThe first apply after an import or an update of the provider clears them on the router. " +
		"To keep a value, write its line into the configuration before."
	if len(refused) > 0 && !replaced {
		detail += "\n\nThe provider cannot clear " + strings.Join(slices.Sorted(maps.Keys(refused)), ", ") +
			". The router keeps what it has there, and Terraform does not manage it."
	}
	return &tfprotov5.Diagnostic{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  "Not in the configuration, and cleared on the router: " + strings.Join(names, ", "),
		Detail:   detail,
	}
}

// configuredLine returns the line that a configuration has for a value, or false
// where it must not show: a secret, or a map or block, which can have one.
func configuredLine(s map[string]*schema.Schema, name string, v cty.Value) (string, bool) {
	if s[name].Sensitive || secretField(s[MetaResourcePath].Default.(string), attributeFields(s)[name]) {
		return "", false
	}
	value, ok := configuredValue(v)
	return name + " = " + value, ok
}

func configuredValue(v cty.Value) (string, bool) {
	if v.IsNull() || !v.IsKnown() {
		return "", false
	}
	switch t := v.Type(); {
	case t == cty.String:
		return hclString(v.AsString()), true
	case t == cty.Bool:
		return fmt.Sprint(v.True()), true
	case t == cty.Number:
		return v.AsBigFloat().Text('f', -1), true
	case t.IsListType() || t.IsSetType():
		values := []string{}
		for _, e := range v.AsValueSlice() {
			value, ok := configuredValue(e)
			if !ok {
				return "", false
			}
			values = append(values, value)
		}
		return "[" + strings.Join(values, ", ") + "]", true
	}
	return "", false
}

var hclEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`, "${", "$${", "%{", "%%{")

// hclString quotes a string for a configuration. The escapes of strconv.Quote are others.
func hclString(s string) string {
	var b strings.Builder
	for _, r := range hclEscapes.Replace(s) {
		if r < ' ' || r == 0x7f {
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return `"` + b.String() + `"`
}

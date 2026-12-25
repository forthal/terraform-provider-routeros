package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// explain returns the text of the error for an attribute that was removed from
// the configuration and cannot be cleared: why the provider does not clear it,
// what to do, and apart from that a note for a destroy. Terraform breaks the
// lines at the width of the terminal, but not those that start with a space: the
// ones to copy.
func (c clearing) explain(s map[string]*schema.Schema, name string, now cty.Value) string {
	field, path := attributeFields(s)[name], s[MetaResourcePath].Default.(string)
	has := "a value for " + name + ". It is not shown here, as it could be a secret"
	keep := "To keep it, put the line of " + name + " back into the resource, as it was before. If you do not have the line any more, " +
		"look the value up on the router: it is " + field + " in the menu " + path + "."
	if value, ok := harmlessValue(s[name], name, now); ok {
		has, keep = name+" = "+value, "To keep it, put this line back into the resource:\n  "+name+" = "+value
	}
	parts := []string{fmt.Sprintf("The router has %s. %s Nothing of this resource was changed on the router.", has, c.refused), keep}
	if now.Type() == cty.Bool && now.True() && c.refused != noWayToClear {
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
// update from a release before this, takes away from the router, what it maybe
// does, and what it cannot. Terraform shows the full text of only one of several
// warnings with the same summary, so the names are in it. The values are only in
// the plan: Terraform hides there what comes from a sensitive variable, which the
// provider cannot know.
func firstApplyWarning(removed removedValues, undecided map[string]cty.Value, refused map[string]clearing, replaced bool) *tfprotov5.Diagnostic {
	var cleared, maybe, summary []string
	for _, name := range slices.Sorted(maps.Keys(removed)) {
		if _, ok := undecided[name]; ok {
			maybe = append(maybe, name)
		} else {
			cleared = append(cleared, name)
		}
	}
	detail := "Only the router has a value there, and the plan shows it. The first apply after an import or an update of the provider " +
		"clears it on the router. To keep a value, write it into the configuration before."
	if len(cleared) > 0 {
		summary = append(summary, "cleared on the router: "+strings.Join(cleared, ", "))
	}
	if len(maybe) > 0 {
		names := strings.Join(maybe, ", ")
		summary = append(summary, "maybe cleared on the router: "+names)
		detail += "\n\nWhether the provider can clear " + names + " depends on a value that is known only in the apply. If it cannot, the router keeps it."
	}
	if len(refused) > 0 && !replaced {
		detail += "\n\nThe provider cannot clear " + strings.Join(slices.Sorted(maps.Keys(refused)), ", ") +
			". The router keeps what it has there, and Terraform does not manage it."
	}
	return &tfprotov5.Diagnostic{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  "Not in the configuration, and " + strings.Join(summary, "; "),
		Detail:   detail,
	}
}

// harmlessValue returns a value as a configuration has it, or false if it must
// not show. It shows only what cannot have a secret: true and false, a number,
// and a word of a fixed list. Any text can come from a sensitive variable, and
// the provider does not learn that.
func harmlessValue(attr *schema.Schema, name string, v cty.Value) (string, bool) {
	if attr.Sensitive || v.IsNull() || !v.IsWhollyKnown() {
		return "", false
	}
	switch t := v.Type(); {
	case t == cty.String:
		return strconv.Quote(v.AsString()), isFixedWord(attr, name, v.AsString())
	case t == cty.Bool:
		return fmt.Sprint(v.True()), true
	case t == cty.Number:
		return v.AsBigFloat().Text('f', -1), true
	case t.IsListType() || t.IsSetType():
		elem, ok := attr.Elem.(*schema.Schema)
		if !ok {
			return "", false
		}
		values := []string{}
		for _, e := range v.AsValueSlice() {
			value, ok := harmlessValue(elem, name, e)
			if !ok {
				return "", false
			}
			values = append(values, value)
		}
		return "[" + strings.Join(values, ", ") + "]", true
	}
	return "", false
}

// isFixedWord tells whether the validator is validation.StringInSlice with this very
// word: its error for any other text lists the words. The validators of numbers,
// addresses and free text do not.
func isFixedWord(attr *schema.Schema, name, word string) bool {
	if attr.ValidateFunc == nil {
		return false
	}
	_, errs := attr.ValidateFunc("not a word of any list", name)
	if len(errs) != 1 {
		return false
	}
	_, words, ok := strings.Cut(errs[0].Error(), " to be one of [")
	words, _, end := strings.Cut(words, "], got ")
	return ok && end && word != "" && strings.Contains(" "+words+" ", " "+strconv.Quote(word)+" ")
}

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
	if c.keep != "" {
		keep = c.keep
	} else if value, ok := harmlessValue(s[name], name, now); ok {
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

// firstApply is what the first apply after an import, or after the update from a
// release before this, does with the values that only the router has.
type firstApply struct {
	path                  string
	cleared, maybe, stays []string // maybe: a value that is not known yet decides
	falses                []string // those of cleared and maybe that are false
	refused               []string // those of falses that the plan would refuse in the configuration
	defaults              []string // set to the default of the provider
}

// warning names them. Terraform shows the full text of only one of several warnings
// with the same summary, so the names are in it, and first those that protect the
// router or its clients. The values are only in the plan: Terraform hides there what
// comes from a sensitive variable, which the provider cannot know.
func (a firstApply) warning() []*tfprotov5.Diagnostic {
	if len(a.cleared)+len(a.maybe)+len(a.stays)+len(a.defaults) == 0 {
		return nil
	}
	protects := func(name string) bool {
		if slices.Contains(a.falses, name) {
			return slices.Contains(protectiveFalses[a.path], name)
		}
		return protects(a.path, name)
	}
	var protective, protectiveDefaults, cleared, maybe, defaults, summary, detail []string
	for _, name := range slices.Sorted(slices.Values(a.cleared)) {
		if protects(name) {
			protective = append(protective, name)
		} else {
			cleared = append(cleared, name)
		}
	}
	for _, name := range slices.Sorted(slices.Values(a.maybe)) {
		if protects(name) {
			protective = append(protective, name+" (maybe)")
		} else {
			maybe = append(maybe, name)
		}
	}
	for _, name := range slices.Sorted(slices.Values(a.defaults)) {
		if protects(name) {
			protectiveDefaults = append(protectiveDefaults, name)
		} else {
			defaults = append(defaults, name)
		}
	}
	if len(cleared) > 0 {
		summary = append(summary, "cleared on the router: "+strings.Join(cleared, ", "))
	}
	if len(maybe) > 0 {
		summary = append(summary, "maybe cleared on the router: "+strings.Join(maybe, ", "))
	}
	stays := strings.Join(slices.Sorted(slices.Values(a.stays)), ", ")
	if stays != "" {
		summary = append(summary, "kept on the router: "+stays)
	}
	const toDefault = "set to a default of the provider: "
	var sentences []string
	if len(protective) > 0 {
		sentences = append(sentences, "These protect the router or its clients, and are cleared: "+strings.Join(protective, ", "))
	}
	if len(protectiveDefaults) > 0 {
		they := "These protect the router or its clients, and are "
		if len(protective) > 0 {
			they = "These protect them, too, and are "
		}
		sentences = append(sentences, they+toDefault+strings.Join(protectiveDefaults, ", "))
	}
	if len(defaults) > 0 {
		defaults = []string{toDefault + strings.Join(defaults, ", ")}
	}
	if len(summary) > 0 {
		defaults = slices.Insert(defaults, 0, strings.Join(summary, "; "))
	}
	text := "Not in the configuration"
	for i, others := range defaults {
		if i == 0 && len(sentences) == 0 {
			text += ", and " + others
		} else {
			sentences = append(sentences, "Also "+others)
		}
	}
	text = strings.Join(slices.Insert(sentences, 0, text), ". ")
	if names := slices.Concat(protective, protectiveDefaults); len(names) > 0 {
		text, them := "These protect the router or its clients: "+strings.Join(names, ", ")+". Without the values they have now, the router can let through, "+
			"accept or block other things, or leave data without protection.", "them"
		if len(a.refused) > 0 {
			them = strings.Join(slices.DeleteFunc(names, func(name string) bool { return slices.Contains(a.refused, name) }), ", ")
		}
		if them != "" {
			text += " Write " + them + " into the configuration before the apply, unless you want that."
		}
		detail = append(detail, text)
	}
	if len(a.cleared)+len(a.maybe) > 0 {
		detail = append(detail, "Only the router has a value there, and the plan shows it. The first apply after an import or an update of the provider "+
			"clears it on the router. To keep a value, write it into the configuration before.")
	}
	if len(a.refused) > 0 {
		detail = append(detail, "But leave out "+strings.Join(a.refused, ", ")+": the start page is on while WebFig or the graphs are on over the same "+
			"protocol, and the plan refuses a false.")
	}
	if len(a.defaults) > 0 {
		detail = append(detail, "The provider has a default for "+strings.Join(slices.Sorted(slices.Values(a.defaults)), ", ")+". The first apply after an import or "+
			"an update of the provider sets it on the router, and the plan shows it as a change. To keep the value of the router, write it into the configuration before.")
	}
	if len(a.maybe) > 0 {
		detail = append(detail, "Whether the provider can clear "+strings.Join(slices.Sorted(slices.Values(a.maybe)), ", ")+
			" depends on a value that is known only in the apply. If it cannot, the router keeps it.")
	}
	if stays != "" {
		detail = append(detail, "The provider cannot clear "+stays+". The router keeps what it has there, and Terraform does not manage it.")
	}
	return []*tfprotov5.Diagnostic{{Severity: tfprotov5.DiagnosticSeverityWarning, Summary: text, Detail: strings.Join(detail, "\n\n")}}
}

// harmlessValue returns a value as a configuration has it, or false if it must
// not show. It shows only what is no secret: true and false, a word of a fixed
// list, and the numbers of publicNumbers. Any other can come from a sensitive
// variable, and the provider does not learn that.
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
		return v.AsBigFloat().Text('f', -1), slices.Contains(publicNumbers, name)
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

// publicNumbers are the attributes whose number is no secret: sizes, radio settings
// and what a firewall rule writes into a packet.
var publicNumbers = []string{
	"band", "l2mtu", "mtu", "new_dscp", "new_hop_limit", "new_mss", "new_priority", "new_ttl", "nr_band",
	"periodic_calibration_interval", "tx_power",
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

package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// A secret such as password has a twin, password_wo, that Terraform keeps neither in the
// state nor in a plan, and password_wo_version, a number in the state: another number sends
// the secret again (ADR-0005, amended 2027-01-02). writeOnlyTable says which secrets have
// them. The generator writes it (go run ./tools/schema_changes -write-only).
//
// The resources do not know the twins. This layer, between Terraform and the one of
// provider_left_out_attributes.go, gives them the value of password_wo as the one of
// password, and takes it out of every answer. So a twin is checked, sent, cleared and refused
// as its secret, also in a resource with functions of its own. Where nothing sends the secret
// again, they get writeOnlyPlaceholder: the router has one, and nobody knows it. Provider() has
// no twins either: the tools compare its schemas with RouterOS, which knows none.

const (
	writeOnlySuffix        = "_wo"
	writeOnlyVersionSuffix = "_wo_version"

	// writeOnlyPlaceholder stands for a secret that an apply before this one has sent. Nothing sends
	// it (leaveHidden, withoutPlaceholder), and no answer has it.
	writeOnlyPlaceholder = "(write-only: the router has this secret, and the provider does not know it)"

	// writeOnlyUnsure is the version in the state after an apply that failed. Maybe the router has
	// the new secret, maybe the old one: the next plan shows a change from it, and sends again.
	writeOnlyUnsure = 0
)

// writeOnlyResource are the secrets of a resource that have a twin.
type writeOnlyResource struct {
	stateType cty.Type
	secrets   []string // sorted
	// copies are what RouterOS makes of a secret, such as default_credentials of an app. Nobody
	// can tell which of them a twin is in, so they have no value next to one.
	copies []string
}

// withWriteOnly returns the provider that Terraform gets: with the twins in its schemas. The
// one that it is made from keeps its own, and has the same client after Terraform has configured it.
func withWriteOnly(p *schema.Provider, table map[string][]string) (*schema.Provider, map[string]writeOnlyResource) {
	served, added := *p, map[string]writeOnlyResource{}
	served.ResourcesMap = maps.Clone(p.ResourcesMap)
	for resource, secrets := range table {
		r, ok := p.ResourcesMap[resource]
		if !ok {
			continue // A test has only the resources that it needs.
		}
		with := *r
		with.Schema = maps.Clone(r.Schema)
		for _, name := range secrets {
			with.Schema[name], with.Schema[name+writeOnlySuffix], with.Schema[name+writeOnlyVersionSuffix] = writeOnlyTwin(name, *with.Schema[name])
			for other, attr := range with.Schema {
				if r.Schema[other] != nil && other != name {
					with.Schema[other] = orTwin(attr, name)
				}
			}
		}
		copies := []string{}
		for name, attr := range r.Schema {
			if attr.Sensitive && attr.Computed && !attr.Optional {
				copies = append(copies, name)
			}
		}
		served.ResourcesMap[resource] = &with
		added[resource] = writeOnlyResource{with.CoreConfigSchema().ImpliedType(), secrets, copies}
	}
	if p.ConfigureContextFunc != nil {
		served.ConfigureContextFunc = func(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
			client, diags := p.ConfigureContextFunc(ctx, d)
			p.SetMeta(client)
			return client, diags
		}
	}
	return &served, added
}

// orTwin returns an attribute whose rules take the twin of a secret for the secret: one of both is
// there, or none next to this attribute. The generator refuses a secret that another attribute requires.
func orTwin(attr *schema.Schema, secret string) *schema.Schema {
	with := *attr
	for _, rule := range []*[]string{&with.AtLeastOneOf, &with.ExactlyOneOf, &with.ConflictsWith} {
		if slices.Contains(*rule, secret) && !slices.Contains(*rule, secret+writeOnlySuffix) {
			*rule = append(slices.Clone(*rule), secret+writeOnlySuffix)
		}
	}
	return &with
}

// writeOnlyTwin returns a secret, its twin and the version. A secret that has to be there is
// optional next to a twin, which can stand in for it.
func writeOnlyTwin(name string, secret schema.Schema) (with, twin, version *schema.Schema) {
	twin = &schema.Schema{
		Type: schema.TypeString, Optional: true, Sensitive: true, WriteOnly: true,
		ConflictsWith: append(slices.Clone(secret.ConflictsWith), name),
		RequiredWith:  []string{name + writeOnlyVersionSuffix},
		Description: fmt.Sprintf("`%[1]s` for a secret that Terraform keeps neither in the state nor in a plan. Needs `%[1]s_wo_version`, and "+
			"Terraform 1.11 or OpenTofu 1.11, or newer. See [Secrets outside the state](../guides/write_only_secrets.md).", name),
	}
	if secret.ValidateDiagFunc != nil {
		twin.ValidateDiagFunc = validation.AllDiag(validation.ToDiagFunc(writeOnlyNotEmpty), secret.ValidateDiagFunc)
	} else if secret.ValidateFunc != nil {
		twin.ValidateFunc = validation.All(writeOnlyNotEmpty, secret.ValidateFunc)
	} else {
		twin.ValidateFunc = writeOnlyNotEmpty
	}
	if secret.Required {
		secret.Required, secret.Optional = false, true
		secret.ExactlyOneOf = []string{name, name + writeOnlySuffix}
	}
	return &secret, twin, &schema.Schema{
		Type: schema.TypeInt, Optional: true,
		RequiredWith: []string{name + writeOnlySuffix},
		ValidateFunc: validation.IntAtLeast(1),
		Description: fmt.Sprintf("A number of your choice, from 1 on. Another number sends `%[1]s_wo` to the router again: change it together "+
			"with the secret.", name),
	}
}

// writeOnlyNotEmpty refuses an empty secret, which no plan would show: where the secret comes
// from, something is missing.
func writeOnlyNotEmpty(v interface{}, name string) ([]string, []error) {
	if v == "" {
		return nil, []error{fmt.Errorf("%s is empty. To have no secret, remove %[1]s and %[1]s_version", name)}
	}
	if v == writeOnlyPlaceholder {
		return nil, []error{fmt.Errorf("%s is the text that the provider has in place of a secret it does not know", name)}
	}
	return nil, nil
}

// withoutWriteOnly returns the schema as the resource knows it.
func withoutWriteOnly(s map[string]*schema.Schema) map[string]*schema.Schema {
	s = maps.Clone(s)
	for name, attr := range s {
		if attr.WriteOnly {
			delete(s, name)
			delete(s, strings.TrimSuffix(name, writeOnlySuffix)+writeOnlyVersionSuffix)
		}
	}
	return s
}

// writeOnlyValues are what the resource gets in place of what Terraform has.
type writeOnlyValues struct {
	prior, config, planned map[string]cty.Value
	sent, removed          []string // the secrets that this change sends, also as the secret itself, and those whose twin has gone
	values                 []string // the secrets themselves, for hide
}

// values returns what to put into the state before the change, the configuration, and the plan
// or what Terraform proposes for it. Terraform has checked the configuration before, also in an
// apply with all values known: a twin has a version, and none is empty.
func (w writeOnlyResource) values(prior, config cty.Value) (out writeOnlyValues) {
	out.prior, out.config, out.planned = map[string]cty.Value{}, map[string]cty.Value{}, map[string]cty.Value{}
	out.values = []string{writeOnlyPlaceholder}
	placeholder := cty.StringVal(writeOnlyPlaceholder)
	for _, name := range w.secrets {
		value, version := config.GetAttr(name+writeOnlySuffix), config.GetAttr(name+writeOnlyVersionSuffix)
		if !value.IsNull() {
			out.config[name+writeOnlySuffix] = cty.NullVal(cty.String)
			if value.IsKnown() {
				out.values = append(out.values, value.AsString())
			}
		}
		managed := w.managed(prior, name)
		if managed {
			out.prior[name] = placeholder
		}
		switch {
		case value.IsNull() && !config.GetAttr(name).IsNull(): // The secret itself is in the configuration.
			if managed {
				out.sent = append(out.sent, name)
			}
			continue
		case managed && version.RawEquals(prior.GetAttr(name+writeOnlyVersionSuffix)): // Also with ignore_changes for it.
			value = placeholder
		case !value.IsNull():
			out.sent = append(out.sent, name)
		case !version.IsNull(): // A plan with ignore_changes for the twin: only the apply has the value.
			out.sent = append(out.sent, name)
			value = cty.UnknownVal(cty.String)
		case managed:
			out.removed = append(out.removed, name)
			continue
		default:
			continue
		}
		out.config[name], out.planned[name] = value, value
	}
	return out
}

// managed tells whether the router has the secret of a twin: the state has its version, and not
// the secret. It can have both, with ignore_changes for the version and the secret itself after that.
func (w writeOnlyResource) managed(state cty.Value, name string) bool {
	return !state.IsNull() && !state.GetAttr(name+writeOnlyVersionSuffix).IsNull() && state.GetAttr(name).IsNull()
}

// taken returns what takes the secrets out of a plan or a state, for a configuration or the state before a refresh.
func (w writeOnlyResource) taken(object, by cty.Value) map[string]cty.Value {
	taken := map[string]cty.Value{}
	for _, name := range w.secrets {
		version := by.GetAttr(name + writeOnlyVersionSuffix)
		taken[name+writeOnlyVersionSuffix] = version // The SDK has a 0 for a number that has gone.
		used := !version.IsNull() && (by.GetAttr(name).IsNull() || !by.GetAttr(name+writeOnlySuffix).IsNull())
		if used || object.GetAttr(name).RawEquals(cty.StringVal(writeOnlyPlaceholder)) {
			taken[name] = cty.NullVal(cty.String)
		}
		if used {
			for _, other := range w.copies {
				taken[other] = cty.NullVal(w.stateType.AttributeType(other))
			}
		}
	}
	return taken
}

// withoutShim takes the secrets out of the private data of a plan. The SDK has the value there
// that an attribute had before its StateFunc, and makes the same of it in the apply.
func (w writeOnlyResource) withoutShim(private []byte) ([]byte, error) {
	m, err := privateData(private)
	shim, ok := m["_new_extra_shim"].(map[string]any)
	if err != nil || !ok {
		return private, err
	}
	for _, name := range w.secrets {
		delete(shim, name)
	}
	return json.Marshal(m)
}

// hide takes the secrets out of what the provider says.
func (v writeOnlyValues) hide(diags []*tfprotov5.Diagnostic) {
	for _, d := range diags {
		d.Summary, d.Detail = hideSecrets(d.Summary, v.values...), hideSecrets(d.Detail, v.values...)
	}
}

// withoutPlaceholder returns a request without the secrets that the provider does not know. The
// serializer leaves them out already: this is for a function that puts one into a request itself.
func withoutPlaceholder(item MikrotikItem) MikrotikItem {
	if !slices.Contains(slices.Collect(maps.Values(item)), writeOnlyPlaceholder) {
		return item
	}
	item = maps.Clone(item)
	maps.DeleteFunc(item, func(_, value string) bool { return value == writeOnlyPlaceholder })
	return item
}

func (w writeOnlyResource) decode(v *tfprotov5.DynamicValue) (cty.Value, error) {
	return msgpack.Unmarshal(v.MsgPack, w.stateType)
}

func (w writeOnlyResource) encode(object cty.Value, values map[string]cty.Value) (*tfprotov5.DynamicValue, error) {
	b, err := msgpack.Marshal(withValues(object, values), w.stateType)
	return &tfprotov5.DynamicValue{MsgPack: b}, err
}

// ReadResource does not take a secret from the router into the state that has the version of its twin.
func (s *leftOutServer) ReadResource(ctx context.Context, req *tfprotov5.ReadResourceRequest) (*tfprotov5.ReadResourceResponse, error) {
	w, ok := s.writeOnly[req.TypeName]
	if !ok || isNullValue(req.CurrentState) {
		return s.readResource(ctx, req)
	}
	before, err := w.decode(req.CurrentState)
	if err != nil {
		return nil, err
	}
	known := map[string]cty.Value{}
	for _, name := range w.secrets {
		if w.managed(before, name) {
			known[name] = cty.StringVal(writeOnlyPlaceholder)
		}
	}
	with := *req
	if with.CurrentState, err = w.encode(before, known); err != nil {
		return nil, err
	}
	resp, err := s.readResource(ctx, &with)
	if err != nil || resp.NewState == nil {
		return resp, err
	}
	now, err := w.decode(resp.NewState)
	if err != nil || now.IsNull() {
		return resp, err
	}
	resp.NewState, err = w.encode(now, w.taken(now, before))
	return resp, err
}

// PlanResourceChange plans with the value of a twin as with the secret itself, and takes it out of the plan.
func (s *leftOutServer) PlanResourceChange(ctx context.Context, req *tfprotov5.PlanResourceChangeRequest) (*tfprotov5.PlanResourceChangeResponse, error) {
	w, ok := s.writeOnly[req.TypeName]
	if !ok || isNullValue(req.ProposedNewState) {
		return s.planResourceChange(ctx, req)
	}
	prior, config, proposed, err := w.decode3(req.PriorState, req.Config, req.ProposedNewState)
	if err != nil {
		return nil, err
	}
	v := w.values(prior, config)
	changed := *req
	if changed.PriorState, changed.Config, changed.ProposedNewState, err = w.encode3(v, prior, config, proposed); err != nil {
		return nil, err
	}
	resp, err := s.planResourceChange(ctx, &changed)
	if err != nil {
		return resp, err
	}
	v.hide(resp.Diagnostics)
	if resp.PlannedPrivate, err = w.withoutShim(resp.PlannedPrivate); err != nil || resp.PlannedState == nil {
		return resp, err
	}
	planned, err := w.decode(resp.PlannedState)
	if err != nil || planned.IsNull() {
		return resp, err
	}
	resp.PlannedState, err = w.encode(planned, w.taken(planned, config))
	for _, name := range v.removed {
		// The loss of an encryption has a warning of its own.
		if !hasError(resp.Diagnostics) && len(resp.RequiresReplace) == 0 && encryptions[s.resources[req.TypeName].path()].by != name {
			resp.Diagnostics = append(resp.Diagnostics, writeOnlyRemoved(req.TypeName, name))
		}
		for _, d := range resp.Diagnostics { // The configuration had other lines than clearing.explain knows.
			d.Detail = strings.ReplaceAll(d.Detail, "the line of "+name+" back into the resource, as it was before",
				fmt.Sprintf("the lines of %[1]s_wo and %[1]s_wo_version back into the resource, as they were before", name))
		}
	}
	return resp, err
}

// writeOnlyRemoved is the warning for a secret that is cleared: the plan shows only the number.
func writeOnlyRemoved(resource, name string) *tfprotov5.Diagnostic {
	return &tfprotov5.Diagnostic{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  name + " of " + resource + " is cleared on the router",
		Detail: fmt.Sprintf("The configuration has neither %[1]s_wo nor %[1]s any more, and the plan shows only %[1]s_wo_version. The apply takes the "+
			"secret off the router: what it protects is then open, or does not work.\n\nTo keep it, put %[1]s_wo and %[1]s_wo_version back.", name),
		Attribute: tftypes.NewAttributePath().WithAttributeName(name + writeOnlyVersionSuffix),
	}
}

// ApplyResourceChange sends the value of a twin as the secret itself, and takes it out of the
// state. After a change that failed, the version in the state is writeOnlyUnsure.
func (s *leftOutServer) ApplyResourceChange(ctx context.Context, req *tfprotov5.ApplyResourceChangeRequest) (*tfprotov5.ApplyResourceChangeResponse, error) {
	w, ok := s.writeOnly[req.TypeName]
	if !ok || isNullValue(req.PlannedState) {
		return s.applyResourceChange(ctx, req)
	}
	prior, config, planned, err := w.decode3(req.PriorState, req.Config, req.PlannedState)
	if err != nil {
		return nil, err
	}
	// With ignore_changes for a version, Terraform has the one of the state in the configuration of a
	// plan, and what somebody wrote in that of an apply. Only the first one was shown.
	shown := map[string]cty.Value{}
	for _, name := range w.secrets {
		shown[name+writeOnlyVersionSuffix] = planned.GetAttr(name + writeOnlyVersionSuffix)
	}
	config = withValues(config, shown)
	v := w.values(prior, config)
	changed := *req
	if changed.PriorState, changed.Config, changed.PlannedState, err = w.encode3(v, prior, config, planned); err != nil {
		return nil, err
	}
	resp, err := s.applyResourceChange(ctx, &changed)
	if err != nil {
		return resp, err
	}
	v.hide(resp.Diagnostics)
	if resp.NewState == nil {
		return resp, nil
	}
	now, err := w.decode(resp.NewState)
	if err != nil || now.IsNull() {
		return resp, err
	}
	taken := w.taken(now, config)
	if unsure := slices.Concat(v.sent, v.removed); hasError(resp.Diagnostics) && len(unsure) > 0 {
		for _, name := range unsure {
			taken[name], taken[name+writeOnlyVersionSuffix] = cty.NullVal(cty.String), cty.NumberIntVal(writeOnlyUnsure)
		}
		if resp.Private, err = s.resources[req.TypeName].recorded(resp.Private, unsure); err != nil {
			return resp, err
		}
	}
	resp.NewState, err = w.encode(now, taken)
	return resp, err
}

func (w writeOnlyResource) decode3(prior, config, planned *tfprotov5.DynamicValue) (a, b, c cty.Value, err error) {
	if a, err = w.decode(prior); err == nil {
		if b, err = w.decode(config); err == nil {
			c, err = w.decode(planned)
		}
	}
	return a, b, c, err
}

func (w writeOnlyResource) encode3(v writeOnlyValues, prior, config, planned cty.Value) (a, b, c *tfprotov5.DynamicValue, err error) {
	if prior.IsNull() {
		a, err = w.encodeNull()
	} else {
		a, err = w.encode(prior, v.prior)
	}
	if err == nil {
		if b, err = w.encode(config, v.config); err == nil {
			c, err = w.encode(planned, v.planned)
		}
	}
	return a, b, c, err
}

func (w writeOnlyResource) encodeNull() (*tfprotov5.DynamicValue, error) {
	b, err := msgpack.Marshal(cty.NullVal(w.stateType), w.stateType)
	return &tfprotov5.DynamicValue{MsgPack: b}, err
}

// recorded adds to the private data of a change that failed that the configuration had these
// secrets: maybe the router has one, and a later plan can remove it.
func (r leftOutResource) recorded(private []byte, secrets []string) ([]byte, error) {
	names, ok := configured(private)
	hidden := recordedHidden(private)
	for _, name := range secrets {
		if slices.Contains(r.hidden, name) {
			hidden[name] = nil
		} else if ok && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if ok {
		slices.Sort(names)
		var err error
		if private, err = withRecord(private, names, nil); err != nil {
			return private, err
		}
	}
	return withHidden(private, hidden)
}

// describeWriteOnly says on the page what the removal of a twin does: the same as that of the secret.
func (s *leftOutServer) describeWriteOnly(resource string, block *tfprotov5.SchemaBlock) {
	r, sentence := s.resources[resource], func(string) string { return "" }
	if r.schema != nil {
		sentence = r.removalSentences()
	}
	for _, attr := range block.Attributes {
		name, ok := strings.CutSuffix(attr.Name, writeOnlyVersionSuffix)
		if !ok || !slices.Contains(s.writeOnly[resource].secrets, name) {
			continue
		}
		says := strings.Replace(sentence(name), "Removing the line", "Removing both lines", 1)
		if says == "" {
			says = "Removing both lines clears `" + name + "` on the router, and the plan warns."
		}
		attr.Description = withSentence(attr.Description, says)
	}
}

// StaysWhenRemoved tells whether the router keeps the value of an attribute whose line was
// removed, and the plan shows nothing. It is for the tools.
func StaysWhenRemoved(s map[string]*schema.Schema, name string) bool {
	_, reset := resetsOf(s)[name]
	return !reset && slices.Contains(hiddenWhenLeftOut(s), name)
}

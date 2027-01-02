package routeros

import (
	"context"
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
// as its secret, also in a resource with functions of its own. Provider() has no twins either:
// the tools compare its schemas with RouterOS, which knows none.

const (
	writeOnlySuffix        = "_wo"
	writeOnlyVersionSuffix = "_wo_version"

	// writeOnlyPlaceholder stands for the secret that the last apply has sent, where a plan
	// removes it. Nobody knows the secret itself any more.
	writeOnlyPlaceholder = "(write-only)"
)

// writeOnlyResource are the secrets of a resource that have a twin.
type writeOnlyResource struct {
	stateType cty.Type
	secrets   []string // sorted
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
			with.Schema[name], with.Schema[name+writeOnlySuffix], with.Schema[name+writeOnlyVersionSuffix] = writeOnlyTwin(name, *r.Schema[name])
		}
		served.ResourcesMap[resource] = &with
		added[resource] = writeOnlyResource{with.CoreConfigSchema().ImpliedType(), secrets}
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
	used, removed          []string // the secrets whose twin is in the configuration, and those whose twin has gone
	values                 []string // the secrets themselves, for hide
}

// values returns what to put into the state before the change, the configuration, and the plan
// or what Terraform proposes for it. Terraform has checked the configuration before, also in an
// apply with all values known: a twin has a version, and none is empty.
func (w writeOnlyResource) values(prior, config cty.Value) (out writeOnlyValues) {
	out.prior, out.config, out.planned = map[string]cty.Value{}, map[string]cty.Value{}, map[string]cty.Value{}
	none := cty.NullVal(cty.String)
	for _, name := range w.secrets {
		value, version := config.GetAttr(name+writeOnlySuffix), config.GetAttr(name+writeOnlyVersionSuffix)
		sent := cty.NullVal(cty.Number) // the version that the router has
		if !prior.IsNull() {
			sent = prior.GetAttr(name + writeOnlyVersionSuffix)
		}
		switch {
		case !value.IsNull():
			out.used = append(out.used, name)
			out.config[name+writeOnlySuffix] = none
			if value.IsKnown() {
				out.values = append(out.values, value.AsString())
			}
			if !sent.IsNull() && sent.RawEquals(version) {
				value = none // The router has it.
				out.prior[name] = none
			}
			out.config[name], out.planned[name] = value, value
		case !sent.IsNull() && version.IsNull() && config.GetAttr(name).IsNull():
			out.removed = append(out.removed, name)
			out.prior[name] = cty.StringVal(writeOnlyPlaceholder)
		}
	}
	return out
}

// hide takes the secrets out of what the provider says.
func (v writeOnlyValues) hide(diags []*tfprotov5.Diagnostic) {
	for _, d := range diags {
		d.Summary, d.Detail = hideSecrets(d.Summary, v.values...), hideSecrets(d.Detail, v.values...)
	}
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
	resp, err := s.readResource(ctx, req)
	w, ok := s.writeOnly[req.TypeName]
	if !ok || err != nil || resp.NewState == nil {
		return resp, err
	}
	now, err := w.decode(resp.NewState)
	if err != nil || now.IsNull() {
		return resp, err
	}
	none := map[string]cty.Value{}
	for _, name := range w.secrets {
		if !now.GetAttr(name + writeOnlyVersionSuffix).IsNull() {
			none[name] = cty.NullVal(cty.String)
		}
	}
	resp.NewState, err = w.encode(now, none)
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
	if changed.PriorPrivate, err = s.resources[req.TypeName].recordsRemoved(req.PriorPrivate, v.removed); err != nil {
		return nil, err
	}
	resp, err := s.planResourceChange(ctx, &changed)
	if err != nil {
		return resp, err
	}
	v.hide(resp.Diagnostics)
	if resp.PlannedState == nil {
		return resp, nil
	}
	planned, err := w.decode(resp.PlannedState)
	if err != nil || planned.IsNull() {
		return resp, err
	}
	resp.PlannedState, err = w.encode(planned, v.taken(planned))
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
// state. After a change that failed the state has the version from before: the router may not
// have the secret.
func (s *leftOutServer) ApplyResourceChange(ctx context.Context, req *tfprotov5.ApplyResourceChangeRequest) (*tfprotov5.ApplyResourceChangeResponse, error) {
	w, ok := s.writeOnly[req.TypeName]
	if !ok || isNullValue(req.PlannedState) {
		return s.applyResourceChange(ctx, req)
	}
	prior, config, planned, err := w.decode3(req.PriorState, req.Config, req.PlannedState)
	if err != nil {
		return nil, err
	}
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
	taken := v.taken(now)
	for _, name := range w.secrets { // The SDK has a 0 for a number that has gone.
		taken[name+writeOnlyVersionSuffix] = config.GetAttr(name + writeOnlyVersionSuffix)
	}
	if hasError(resp.Diagnostics) && !prior.IsNull() {
		for _, name := range slices.Concat(v.used, v.removed) {
			taken[name], taken[name+writeOnlyVersionSuffix] = prior.GetAttr(name), prior.GetAttr(name+writeOnlyVersionSuffix)
		}
	}
	resp.NewState, err = w.encode(now, taken)
	return resp, err
}

// taken returns what takes the secrets out of a plan or a state.
func (v writeOnlyValues) taken(object cty.Value) map[string]cty.Value {
	taken := map[string]cty.Value{}
	for _, name := range v.used {
		taken[name] = cty.NullVal(cty.String)
	}
	for _, name := range v.removed {
		if object.GetAttr(name).RawEquals(cty.StringVal(writeOnlyPlaceholder)) {
			taken[name] = cty.NullVal(cty.String)
		}
	}
	return taken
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

// recordsRemoved adds to the private data that the configuration had these attributes.
func (r leftOutResource) recordsRemoved(private []byte, secrets []string) ([]byte, error) {
	if len(secrets) == 0 {
		return private, nil
	}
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

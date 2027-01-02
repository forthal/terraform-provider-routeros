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

	// writeOnlyLeftKey has the names of the secrets that a twin has sent, and that stayed on the router when its lines were
	// removed. Nothing else tells then that a secret is not to be read into the state. One is there until the configuration
	// has the secret or its twin again, or the item is a new one. In a plan it has those of after the change.
	writeOnlyLeftKey = "write_only_left"
	// writeOnlyLeftBeforeKey is only in a plan: writeOnlyLeftKey of before the change, which an apply does not get.
	writeOnlyLeftBeforeKey = "write_only_left_before"

	// shimKey is where the SDK has the values from before a StateFunc in the private data of a plan.
	shimKey = "_new_extra_shim"
)

// itemChosenBy are the menus where an attribute selects the item of the router in place, without a new
// resource: another item has not got the secret yet, whatever the version is. So has dropUnchanged.
var itemChosenBy = map[string]string{"/interface/lte": KeyName}

// cardPins are the secrets that lock a SIM card when they are wrong three times.
var cardPins = []string{"pin", "sim_pin"}

// twinChecks are more checks of the twins of a menu, with what they say on the page.
var twinChecks = map[string]struct {
	check func(any, string) ([]string, []error)
	page  string
}{wireguardPeersPath: {twinIsKey, "A key only: `auto` and `none` are for the attribute without `_wo`."}}

// writeOnlyResource are the secrets of a resource that have a twin.
type writeOnlyResource struct {
	chosenBy  string // of itemChosenBy
	stateType cty.Type
	secrets   []string // sorted
	computed  []string // those of secrets that are Computed: Terraform proposes the value of the state where a line is missing
	// required are those that were required before they had a twin. The records of older releases do not name them (carried).
	required []string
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
		required, computed := []string{}, []string{}
		for _, name := range secrets {
			if r.Schema[name].Required {
				required = append(required, name)
			}
			if r.Schema[name].Computed {
				computed = append(computed, name)
			}
			secret, twin, version := writeOnlyTwin(name, *with.Schema[name])
			if more, ok := twinChecks[GetMetadata(r.Schema).Path]; ok {
				twin.ValidateFunc, twin.Description = validation.All(more.check, twin.ValidateFunc), withSentence(twin.Description, more.page)
			}
			with.Schema[name], with.Schema[name+writeOnlySuffix], with.Schema[name+writeOnlyVersionSuffix] = secret, twin, version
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
		added[resource] = writeOnlyResource{itemChosenBy[GetMetadata(r.Schema).Path], with.CoreConfigSchema().ImpliedType(), secrets, computed, required, copies}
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
	if slices.Contains(cardPins, name) {
		twin.Description = withSentence(twin.Description, "Three wrong PINs lock the card, and after an apply that failed the next one always sends "+
			"the PIN again, also when the router has it: correct a wrong one before.")
	}
	twin.ValidateFunc, twin.ValidateDiagFunc = withCheck(secret, writeOnlyNotEmpty)
	secret.ValidateFunc, secret.ValidateDiagFunc = withCheck(secret, writeOnlyNoPlaceholder)
	if secret.Required {
		one := fmt.Sprintf("Exactly one of `%[1]s` and `%[1]s_wo` is required.", name)
		secret.Description, twin.Description = withSentence(secret.Description, one), withSentence(twin.Description, one)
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

// withCheck returns the check of a secret together with another one.
func withCheck(secret schema.Schema, check func(any, string) ([]string, []error)) (func(any, string) ([]string, []error), schema.SchemaValidateDiagFunc) {
	switch {
	case secret.ValidateDiagFunc != nil:
		return nil, validation.AllDiag(validation.ToDiagFunc(check), secret.ValidateDiagFunc)
	case secret.ValidateFunc != nil:
		return validation.All(check, secret.ValidateFunc), nil
	}
	return check, nil
}

// writeOnlyNotEmpty refuses an empty secret, which no plan would show: where the secret comes
// from, something is missing.
func writeOnlyNotEmpty(v interface{}, name string) ([]string, []error) {
	if v == "" {
		return nil, []error{fmt.Errorf("%s is empty. To have no secret, remove %[1]s and %[1]s_version", name)}
	}
	return writeOnlyNoPlaceholder(v, name)
}

// writeOnlyNoPlaceholder is hiddenSecretError for a secret with a twin. The resource can have the
// placeholder in its state, and would take the same one from a configuration for no change.
func writeOnlyNoPlaceholder(v interface{}, name string) ([]string, []error) {
	if v == writeOnlyPlaceholder {
		return nil, []error{refusedPlaceholder(name)}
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
	sent, removed          []string          // the secrets that this change sends, also as the secret itself, and those whose twin has gone
	left                   []string          // the secrets of writeOnlyLeftKey that the configuration still does not have
	twins                  []string          // the secrets that come from their twin after this change
	values                 map[string]string // the twins of the configuration, for hide and leaks
}

// values returns what to put into the state before the change, the configuration, and the plan
// or what Terraform proposes for it. Terraform has checked the configuration before, also in an
// apply with all values known: a twin has a version, and none is empty. left has the secrets of writeOnlyLeftKey.
func (w writeOnlyResource) values(prior, config cty.Value, left []string) (out writeOnlyValues) {
	out.prior, out.config, out.planned = map[string]cty.Value{}, map[string]cty.Value{}, map[string]cty.Value{}
	out.values = map[string]string{}
	placeholder := cty.StringVal(writeOnlyPlaceholder)
	for _, name := range w.secrets {
		value, version := config.GetAttr(name+writeOnlySuffix), config.GetAttr(name+writeOnlyVersionSuffix)
		if !value.IsNull() {
			out.config[name+writeOnlySuffix] = cty.NullVal(cty.String)
			if value.IsKnown() {
				out.values[name] = value.AsString()
			}
		}
		isLeft := !prior.IsNull() && !w.managed(prior, name) && slices.Contains(left, name)
		managed := isLeft || w.managed(prior, name)
		if managed {
			out.prior[name] = placeholder
		}
		same := version.IsNull() || !prior.IsNull() && version.RawEquals(prior.GetAttr(name+writeOnlyVersionSuffix))
		// The secret itself is in the configuration. With another version it is the old one: a plan with ignore_changes for both.
		itself := value.IsNull() && !config.GetAttr(name).IsNull() && same
		if !itself && (!value.IsNull() || !version.IsNull()) {
			out.twins = append(out.twins, name)
		}
		switch {
		case itself:
			if managed {
				out.sent = append(out.sent, name)
			}
			continue
		case managed && same && !version.IsNull() && (value.IsNull() || !w.otherItem(prior, config)): // Also with ignore_changes for it.
			value = placeholder
		case !value.IsNull():
			out.sent = append(out.sent, name)
		case !version.IsNull(): // A plan with ignore_changes for the twin: only the apply has the value.
			out.sent = append(out.sent, name)
			value = cty.UnknownVal(cty.String)
		case managed:
			if isLeft {
				out.left = append(out.left, name)
			} else {
				out.removed = append(out.removed, name)
			}
			if slices.Contains(w.computed, name) {
				out.planned[name] = placeholder
			}
			continue
		default:
			continue
		}
		out.config[name], out.planned[name] = value, value
	}
	return out
}

// otherItem tells whether the change is for another item of the router than the state.
func (w writeOnlyResource) otherItem(prior, config cty.Value) bool {
	return w.chosenBy != "" && !prior.GetAttr(w.chosenBy).RawEquals(config.GetAttr(w.chosenBy))
}

// managed tells whether the router has the secret of a twin: the state has its version, and not
// the secret. It can have both, with ignore_changes for the version and the secret itself after that.
func (w writeOnlyResource) managed(state cty.Value, name string) bool {
	return !state.IsNull() && !state.GetAttr(name+writeOnlyVersionSuffix).IsNull() && state.GetAttr(name).IsNull()
}

// left returns the secrets of writeOnlyLeftKey or writeOnlyLeftBeforeKey. A new item has none: with a replacement, the private data of its
// plan is that of the old one.
func (w writeOnlyResource) left(private []byte, key string, state cty.Value) []string {
	if state.IsNull() {
		return nil
	}
	names, _ := namesIn(private, key)
	return slices.DeleteFunc(names, func(name string) bool { return !slices.Contains(w.secrets, name) })
}

// withLeft returns the private data with these secrets, sorted. before is for a plan.
func withLeft(private []byte, left, before []string) ([]byte, error) {
	m, err := privateData(private)
	if err != nil {
		return private, err
	}
	for key, names := range map[string][]string{writeOnlyLeftKey: left, writeOnlyLeftBeforeKey: before} {
		_, had := m[key]
		if delete(m, key); len(names) > 0 {
			m[key] = slices.Compact(slices.Sorted(slices.Values(names)))
		} else if !had {
			continue
		}
		if private, err = json.Marshal(m); err != nil {
			return private, err
		}
	}
	return private, nil
}

// stays returns the secrets without a line that a plan leaves on the router, of a twin that goes now or has gone before. The
// plan does not know one that the change maybe drops, such as the private key of a WireGuard peer with another public key:
// it counts as one that is still there, as an apply cannot always tell.
func (v writeOnlyValues) stays(planned cty.Value) (names []string) {
	for _, name := range slices.Concat(v.removed, v.left) {
		if now := planned.GetAttr(name); !now.IsKnown() || now.RawEquals(cty.StringVal(writeOnlyPlaceholder)) {
			names = append(names, name)
		}
	}
	return names
}

// unsure tells whether the last apply with the twin has failed.
func (w writeOnlyResource) unsure(state cty.Value, name string) bool {
	return !state.IsNull() && state.GetAttr(name+writeOnlyVersionSuffix).RawEquals(cty.NumberIntVal(writeOnlyUnsure))
}

// taken returns what takes the secrets that come from twins out of a plan or a state. by, the configuration or the state
// before a refresh, has the versions.
func (w writeOnlyResource) taken(object, by cty.Value, twins []string) map[string]cty.Value {
	taken := map[string]cty.Value{}
	for _, name := range w.secrets {
		taken[name+writeOnlyVersionSuffix] = by.GetAttr(name + writeOnlyVersionSuffix) // The SDK has a 0 for a number that has gone.
		used := slices.Contains(twins, name)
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
	shim, ok := m[shimKey].(map[string]any)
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
	secrets := append(slices.Collect(maps.Values(v.values)), writeOnlyPlaceholder)
	for _, d := range diags {
		d.Summary, d.Detail = hideSecrets(d.Summary, secrets...), hideSecrets(d.Detail, secrets...)
	}
}

// ignoredVersion refuses a twin without a version in a plan. The configuration has one: with ignore_changes for it
// Terraform shows that of the state, which has none yet. Nothing would tell later that the router has the secret.
func (w writeOnlyResource) ignoredVersion(config cty.Value) (diags []*tfprotov5.Diagnostic) {
	for _, name := range w.secrets {
		if config.GetAttr(name+writeOnlySuffix).IsNull() || !config.GetAttr(name+writeOnlyVersionSuffix).IsNull() {
			continue
		}
		diags = append(diags, &tfprotov5.Diagnostic{
			Severity: tfprotov5.DiagnosticSeverityError,
			Summary:  fmt.Sprintf("%[1]s_wo needs %[1]s_wo_version in the state", name),
			Detail: fmt.Sprintf("ignore_changes has %[1]s_wo_version, and the state has no version yet, so %[1]s_wo would be sent without one. Take "+
				"%[1]s_wo_version out of ignore_changes for the first apply. After it you can put it back.", name),
			Attribute: tftypes.NewAttributePath().WithAttributeName(name + writeOnlyVersionSuffix),
		})
	}
	return diags
}

// ignoredTwinKey is the key of the errors of ignoredTwin in the context of a change, for refuseHidden.
type ignoredTwinKey struct{}

// ignoredTwin refuses to clear the secret that the state has, where the configuration has a twin. With ignore_changes
// for the twin and its version, the plan had neither and looked like the removal of the secret. Only an apply sees the twin.
func (w writeOnlyResource) ignoredTwin(prior, config, planned cty.Value) (diags diag.Diagnostics) {
	for _, name := range w.secrets {
		if prior.IsNull() || config.GetAttr(name+writeOnlySuffix).IsNull() || !planned.GetAttr(name+writeOnlyVersionSuffix).IsNull() {
			continue
		}
		// An empty text is no secret: some resources have it as the default.
		none := func(v cty.Value) bool { return v.IsNull() || v.RawEquals(cty.StringVal("")) }
		if none(prior.GetAttr(name)) || !none(planned.GetAttr(name)) {
			continue
		}
		diags = append(diags, diag.Diagnostic{
			Severity: diag.Error,
			Summary:  fmt.Sprintf("%[1]s would be cleared on the router, and %[1]s_wo would not be sent", name),
			Detail: fmt.Sprintf("ignore_changes has %[1]s_wo and %[1]s_wo_version, so the plan had neither of them: it removes %[1]s, and nothing takes "+
				"its place. Nothing was sent. Take %[1]s_wo and %[1]s_wo_version out of ignore_changes, and apply again. To clear the secret, "+
				"remove both lines from the configuration.", name),
			AttributePath: cty.GetAttrPath(name + writeOnlySuffix),
		})
	}
	return diags
}

// leaks returns the secrets that an answer still has after all: in the attribute of the secret or its twin, or in the
// private data. Another attribute can have the same text in the configuration, such as a name.
func (w writeOnlyResource) leaks(v writeOnlyValues, config, object cty.Value, private []byte) (names []string) {
	for _, name := range w.secrets {
		secret, ok := v.values[name]
		if !ok {
			continue
		}
		if !object.IsNull() && (isSecretText(object.GetAttr(name), secret) || isSecretText(object.GetAttr(name+writeOnlySuffix), secret)) ||
			inPrivate(private, secret, config) {
			names = append(names, name)
		}
	}
	return names
}

func isSecretText(v cty.Value, secret string) bool {
	return v.RawEquals(cty.StringVal(secret))
}

// inPrivate tells whether private data has a secret, but for what this provider saves there itself: names of attributes, one of
// which can be the secret of somebody.
func inPrivate(private []byte, secret string, config cty.Value) bool {
	m, err := privateData(private)
	if err != nil {
		return strings.Contains(string(private), secret)
	}
	for _, key := range []string{recordKey, firstApplyKey, hiddenKey, switchesKey, normalisedKey, unreadKey, writeOnlyLeftKey, writeOnlyLeftBeforeKey, "schema_version"} {
		delete(m, key)
	}
	shim, _ := m[shimKey].(map[string]any)
	shim = maps.Clone(shim)
	for path, value := range shim {
		name, _, _ := strings.Cut(path, ".")
		if text, ok := value.(string); ok && config.Type().HasAttribute(name) && hasText(config.GetAttr(name), text) {
			delete(shim, path) // Somebody wrote it there.
		}
	}
	delete(m, shimKey)
	return hasSecretText(m, secret) || hasSecretText(shim, secret)
}

// hasText tells whether a value of a configuration has this text in it.
func hasText(v cty.Value, text string) (found bool) {
	_ = cty.Walk(v, func(_ cty.Path, v cty.Value) (bool, error) {
		found = found || v.RawEquals(cty.StringVal(text))
		return !found, nil
	})
	return found
}

// hasSecretText tells whether a value of JSON has the secret in it. A short one only counts as a whole text, as in hideSecrets.
func hasSecretText(v any, secret string) bool {
	switch v := v.(type) {
	case string:
		return v == secret || len(secret) > 3 && strings.Contains(v, secret)
	case []any:
		return slices.ContainsFunc(v, func(v any) bool { return hasSecretText(v, secret) })
	case map[string]any:
		return slices.ContainsFunc(slices.Collect(maps.Values(v)), func(v any) bool { return hasSecretText(v, secret) })
	}
	return false
}

// writeOnlyLeak is the error in place of an answer with a secret.
func writeOnlyLeak(resource, name, where string) *tfprotov5.Diagnostic {
	return &tfprotov5.Diagnostic{
		Severity: tfprotov5.DiagnosticSeverityError,
		Summary:  name + "_wo of " + resource + " would be saved in the " + where,
		Detail: "This is a mistake in the provider: please report it, with the attributes of the resource and its lifecycle block, and without the " +
			"secret. The provider has stopped here, so that Terraform does not save it.",
		Attribute: tftypes.NewAttributePath().WithAttributeName(name + writeOnlySuffix),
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
	known, twins, left := map[string]cty.Value{}, []string{}, w.left(req.Private, writeOnlyLeftKey, before)
	for _, name := range w.secrets {
		if w.managed(before, name) || slices.Contains(left, name) {
			known[name] = cty.StringVal(writeOnlyPlaceholder)
			twins = append(twins, name)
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
	resp.NewState, err = w.encode(now, w.taken(now, before, twins))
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
	if diags := w.ignoredVersion(config); len(diags) > 0 {
		return &tfprotov5.PlanResourceChangeResponse{PlannedState: req.PriorState, PlannedPrivate: req.PriorPrivate, Diagnostics: diags}, nil
	}
	before := w.left(req.PriorPrivate, writeOnlyLeftKey, prior)
	v := w.values(prior, config, before)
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
	stays := v.stays(planned)
	if resp.PlannedPrivate, err = withLeft(resp.PlannedPrivate, stays, before); err != nil {
		return resp, err
	}
	planned = withValues(planned, w.taken(planned, config, v.twins))
	if leaks := w.leaks(v, config, planned, resp.PlannedPrivate); len(leaks) > 0 {
		for _, name := range leaks {
			resp.Diagnostics = append(resp.Diagnostics, writeOnlyLeak(req.TypeName, name, "plan"))
		}
		return &tfprotov5.PlanResourceChangeResponse{PlannedState: req.PriorState, PlannedPrivate: req.PriorPrivate, Diagnostics: resp.Diagnostics}, nil
	}
	resp.PlannedState, err = w.encode(planned, nil)
	for _, name := range v.removed {
		switch {
		case hasError(resp.Diagnostics) || len(resp.RequiresReplace) > 0:
		case slices.Contains(stays, name):
			resp.Diagnostics = append(resp.Diagnostics, writeOnlyStays(req.TypeName, name, planned.GetAttr(name).IsKnown()))
		case encryptions[s.resources[req.TypeName].path()].by != name: // The loss of an encryption has a warning of its own.
			resp.Diagnostics = append(resp.Diagnostics, writeOnlyRemoved(req.TypeName, name))
		}
		for _, d := range resp.Diagnostics { // The configuration had other lines than clearing.explain knows.
			d.Detail = strings.ReplaceAll(d.Detail, "the line of "+name+" back into the resource, as it was before",
				fmt.Sprintf("the lines of %[1]s_wo and %[1]s_wo_version back into the resource, as they were before", name))
			if w.unsure(prior, name) && d.Severity == tfprotov5.DiagnosticSeverityError && strings.Contains(d.Summary+d.Detail, name) {
				d.Detail += fmt.Sprintf("\n\nAn apply with %[1]s_wo has failed before, so nobody knows whether the router has it: %[1]s_wo_version is "+
					"%[2]d in the state. If you do not want it any more, take the resource out of the state (terraform state rm) and import it "+
					"again, without the two lines. That changes nothing on the router.", name, writeOnlyUnsure)
			}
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

// writeOnlyStays is the warning for a secret that the router keeps without its lines. It is not sure where something else in the change can drop it.
func writeOnlyStays(resource, name string, sure bool) *tfprotov5.Diagnostic {
	what, why := " stays on the router", "That does not take the secret off the router"
	if !sure {
		what, why = " can go with this change", "That alone does not take the secret off the router, but another change of this plan can, as the page of the resource says"
	}
	return &tfprotov5.Diagnostic{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  name + " of " + resource + what,
		Detail: fmt.Sprintf("The configuration has neither %[1]s_wo nor %[1]s any more. %[2]s. Terraform does not read it into the state.\n\n"+
			"For another one, or for none where the page of the resource has a value for that, write %[1]s.", name, why),
		Attribute: tftypes.NewAttributePath().WithAttributeName(name + writeOnlyVersionSuffix),
	}
}

// shown returns the configuration of an apply with what the plan had, in each attribute that decides what this layer does.
// With ignore_changes for one, Terraform has the value of the state in the configuration of a plan, and what somebody wrote in that of
// an apply. Nothing in an apply may ask the written one, but for the value of a twin, which no plan has.
func (w writeOnlyResource) shown(config, planned cty.Value) cty.Value {
	shown := map[string]cty.Value{}
	plan := func(name string) {
		if v := planned.GetAttr(name); v.IsKnown() {
			shown[name] = v
		}
	}
	if w.chosenBy != "" {
		plan(w.chosenBy)
	}
	for _, name := range w.secrets {
		plan(name)
		plan(name + writeOnlyVersionSuffix)
		if planned.GetAttr(name + writeOnlyVersionSuffix).IsNull() { // With ignore_changes for both, the plan had no twin.
			shown[name+writeOnlySuffix] = cty.NullVal(cty.String)
		}
	}
	return withValues(config, shown)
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
	if diags := w.ignoredTwin(prior, config, planned); len(diags) > 0 {
		ctx = context.WithValue(ctx, ignoredTwinKey{}, diags)
	}
	before, stays := w.left(req.PlannedPrivate, writeOnlyLeftBeforeKey, prior), w.left(req.PlannedPrivate, writeOnlyLeftKey, prior)
	for _, name := range stays { // The plan had no line, and with ignore_changes somebody can have written one.
		config = withValues(config, map[string]cty.Value{name: cty.NullVal(cty.String)})
	}
	shown := w.shown(config, planned)
	v := w.values(prior, shown, before)
	for _, name := range slices.Concat(v.removed, v.left) {
		if now := planned.GetAttr(name); slices.Contains(stays, name) && now.IsKnown() {
			v.planned[name] = cty.StringVal(writeOnlyPlaceholder)
		} else {
			v.planned[name] = now
		}
	}
	for _, name := range w.secrets { // The rest stays as it is written: the next layer knows what to do with it.
		config = withValues(config, map[string]cty.Value{name + writeOnlySuffix: shown.GetAttr(name + writeOnlySuffix),
			name + writeOnlyVersionSuffix: shown.GetAttr(name + writeOnlyVersionSuffix)})
	}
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
	if err := s.withoutSecrets(req.TypeName, resp, v, config, withValues(now, nullTexts(stays))); err != nil {
		return resp, err
	}
	if hasError(resp.Diagnostics) { // Maybe what had a line again was not written.
		stays = slices.Concat(stays, before)
	}
	resp.Private, err = withLeft(resp.Private, stays, nil)
	return resp, err
}

func nullTexts(names []string) map[string]cty.Value {
	nulls := map[string]cty.Value{}
	for _, name := range names {
		nulls[name] = cty.NullVal(cty.String)
	}
	return nulls
}

// withoutSecrets takes the secrets out of the answer to an apply, whose state is now.
func (s *leftOutServer) withoutSecrets(resource string, resp *tfprotov5.ApplyResourceChangeResponse, v writeOnlyValues, config, now cty.Value) (err error) {
	w := s.writeOnly[resource]
	taken, unsure := w.taken(now, config, v.twins), slices.Concat(v.sent, v.removed)
	if leaks := w.leaks(v, config, withValues(now, taken), resp.Private); len(leaks) > 0 {
		for _, name := range leaks {
			resp.Diagnostics = append(resp.Diagnostics, writeOnlyLeak(resource, name, "state"))
		}
		resp.Private, unsure = nil, slices.Concat(unsure, leaks) // The state stays, without the secret: it has the ID.
	}
	if hasError(resp.Diagnostics) && len(unsure) > 0 {
		for _, name := range unsure {
			taken[name], taken[name+writeOnlySuffix] = cty.NullVal(cty.String), cty.NullVal(cty.String)
			taken[name+writeOnlyVersionSuffix] = cty.NumberIntVal(writeOnlyUnsure)
		}
		if resp.Private, err = s.resources[resource].recorded(resp.Private, unsure); err != nil {
			return err
		}
	}
	resp.NewState, err = w.encode(now, taken)
	return err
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
		if strings.Contains(says, "changes nothing on the router") {
			says = "Removing both lines changes nothing on the router: it keeps the secret, the plan warns, and the state does not get it."
		}
		attr.Description = withSentence(attr.Description, says)
	}
}

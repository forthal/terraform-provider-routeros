package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/convert"
	ctyjson "github.com/hashicorp/go-cty/cty/json"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// The state is the record of what the configuration has (ADR-0003, decision 8):
// an attribute that is not in it has no value there, whatever the router
// reports, and one that is has its value. So the plan shows the removal of an
// attribute that was in the configuration, and nothing for one that never was.
//
// A state from an import, or from a release before this, is no record: it has
// what the router reports. The first apply makes it one (recordKey).
//
// This is for the attributes whose removal a plan shows. One with a Default goes
// back to that. For the others (Computed, AlwaysPresentNotUserProvided and the like, also
// next to a Default) the state has the value of the router, and a plan shows nothing
// (hiddenWhenLeftOut). hiddenKey tells which of them were in the configuration, and
// resetsOf what a removal sets them to.
//
// It works on the messages between Terraform and the SDK, as the SDK cannot
// write "no value" for a bool or a number, nor plan the removal of a false or 0.

// alwaysManaged are the attributes that a plan removes also when they were
// never in the configuration (the exceptions of ADR-0003, decision 8).
var alwaysManaged = map[string][]string{
	"/ip/route":                {"blackhole"},
	"/ipv6/route":              {"blackhole"},
	"/user-manager/user/group": {"inner_auths", "outer_auths"},
}

// offWhenRemoved are the switches of the schemas with AlwaysPresentNotUserProvided
// that a plan turns off when they were in the configuration and are removed from it.
// The state has the value of the router for them, so what tells is hiddenKey: one
// that only the router has on, stays on, and a state without the key shows nothing.
// The enabled of a service is one, too (services).
var offWhenRemoved = []string{"log"}

// switches returns the attributes of the schema that are in offWhenRemoved. One
// without AlwaysPresentNotUserProvided shows its removal already.
func switches(s map[string]*schema.Schema) (names []string) {
	all := offWhenRemoved
	if serviceOf(s) != "" {
		all = append(slices.Clone(all), KeyEnabled)
	}
	for _, name := range all {
		if attr, ok := s[name]; ok && attr.Type == schema.TypeBool && attr.Optional && !attr.Computed && attr.Default == nil &&
			keptWhenLeftOut(s, name) {
			names = append(names, name)
		}
	}
	return names
}

// shownWhenLeftOut returns the attributes of the schema for which the plan
// shows value -> null when the configuration does not have them.
func shownWhenLeftOut(s map[string]*schema.Schema) (names []string) {
	path, _ := s[MetaResourcePath].Default.(string)
	for name, attr := range s {
		if reMetadataFields.MatchString(name) || !attr.Optional || attr.Computed || attr.Default != nil {
			continue
		}
		if _, block := attr.Elem.(*schema.Resource); block || slices.Contains(alwaysManaged[path], name) {
			continue
		}
		if !keptWhenLeftOut(s, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// hiddenWhenLeftOut returns the attributes of the schema whose removal from the
// configuration a plan does not show: the state keeps the value of the router.
func hiddenWhenLeftOut(s map[string]*schema.Schema) (names []string) {
	path, _ := s[MetaResourcePath].Default.(string)
	inProvider := onlyInProviderOf(s)
	for name, attr := range s {
		if _, block := attr.Elem.(*schema.Resource); block || !attr.Optional || reMetadataFields.MatchString(name) ||
			slices.Contains(alwaysManaged[path], name) || inProvider(name) {
			continue
		}
		if attr.Computed || keptWhenLeftOut(s, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// keptWhenLeftOut tells whether the DiffSuppressFunc of an attribute hides its
// removal from the configuration (AlwaysPresentNotUserProvided and others). The SDK
// compares with an empty text then, which TimeLeftEqual does not hide, although it
// takes one number for what is left of another one.
func keptWhenLeftOut(s map[string]*schema.Schema, name string) bool {
	if s[name].DiffSuppressFunc == nil {
		return false
	}
	leftOut := map[string]cty.Value{} // All of them: some functions ask for another attribute.
	for other := range s {
		leftOut[other] = cty.NullVal(cty.DynamicPseudoType)
	}
	d, err := schema.InternalMap(s).Data(nil, &terraform.InstanceDiff{RawConfig: cty.ObjectVal(leftOut)})
	return err == nil && s[name].DiffSuppressFunc(name, "1", "2", d) && (s[name].Default != nil || s[name].DiffSuppressFunc(name, "1", "", d))
}

// replaceWithout plans a new item when the configuration has the attribute no longer, for one of replacedWithout. An
// empty text is no line there (withoutEmpty).
func replaceWithout(name string) schema.CustomizeDiffFunc {
	return func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
		if d.Id() == "" || !d.HasChange(name) || !d.NewValueKnown(name) {
			return nil
		}
		if before, now := d.GetChange(name); before == "" || now != "" {
			return nil
		}
		return d.ForceNew(name)
	}
}

// emptyIsNone tells whether an empty text in the attribute is the same as no line: it is one of replacedWithout, and
// RouterOS refuses an empty one.
func (r leftOutResource) emptyIsNone(name string) bool {
	return slices.Contains(replacedWithout[r.path()], attributeFields(r.schema)[name])
}

// withoutEmpty takes the empty texts of emptyIsNone out of a configuration, as if the line was not there. Otherwise the
// plan replaces the item, and the create sends the empty text after the old item is gone.
func (r leftOutResource) withoutEmpty(object *tfprotov5.DynamicValue) (*tfprotov5.DynamicValue, error) {
	if object == nil || len(replacedWithout[r.path()]) == 0 {
		return object, nil
	}
	v, err := r.decode(object)
	if err != nil || v[0].IsNull() {
		return object, err
	}
	none := map[string]cty.Value{}
	for _, name := range r.names {
		if r.emptyIsNone(name) && v[0].GetAttr(name).RawEquals(cty.StringVal("")) {
			none[name] = cty.NullVal(cty.String)
		}
	}
	if len(none) == 0 {
		return object, nil
	}
	return r.replace(v[0], none)
}

// NewProviderServer is the provider as Terraform talks to it.
func NewProviderServer() tfprotov5.ProviderServer { return providerServer(Provider()) }

func providerServer(p *schema.Provider) tfprotov5.ProviderServer {
	return serverWith(p, writeOnlyTable)
}

// serverWith takes the secrets that have a write-only twin.
func serverWith(p *schema.Provider, twins map[string][]string) tfprotov5.ProviderServer {
	p, writeOnly := withWriteOnly(p, twins)
	s := &leftOutServer{GRPCProviderServer: schema.NewGRPCProviderServer(p), provider: p, resources: map[string]leftOutResource{}, writeOnly: writeOnly}
	for name, r := range p.ResourcesMap {
		if _, ok := r.Schema[MetaResourcePath]; !ok {
			continue
		}
		known := r.Schema
		if _, ok := s.writeOnly[name]; ok {
			known = withoutWriteOnly(known)
		}
		names, hidden := shownWhenLeftOut(known), hiddenWhenLeftOut(known)
		if len(names) > 0 || len(hidden) > 0 || hasDefault(known) {
			s.resources[name] = leftOutResource{r.CoreConfigSchema().ImpliedType(), names, hidden, resetsIn(known, hidden), known, s.writeOnly[name].required}
		}
	}
	return s
}

type leftOutServer struct {
	*schema.GRPCProviderServer
	provider  *schema.Provider
	resources map[string]leftOutResource
	writeOnly map[string]writeOnlyResource // provider_write_only.go, which calls the functions below
}

type leftOutResource struct {
	stateType cty.Type
	names     []string             // sorted
	hidden    []string             // sorted, none of names
	resets    map[string]cty.Value // some of hidden: what a removed line sets them to
	schema    map[string]*schema.Schema
	// required are secrets that had to be in the configuration of a release before their twins (writeOnlyResource).
	required []string
}

// The keys in the private data of a resource.
const (
	// recordKey has the attributes that the configuration had in the last
	// apply: the state is a record. One without a value in the state is there,
	// too: RouterOS does not report every false, so null alone does not tell
	// whether the configuration has it. A state that was imported, or written by
	// a release before this, is no record until it is applied, and what the
	// configuration lacks there is a removal. Nor is one that such a release has
	// refreshed since: it has values of other attributes, too.
	recordKey = "configured"
	// firstApplyKey is only in a plan: the state before it was no record. It has
	// the attributes that leave the state and stay on the router.
	firstApplyKey = "first_apply"
	// hiddenKey has those of hiddenWhenLeftOut that the configuration had in the last
	// apply, and for a bool its value: {"mtu": null, "vlan_filtering": true}. A bool is
	// there only as long as the router has that value, so that a removed line does not
	// change what somebody has switched by hand since. Only an apply writes the key, one
	// that failed keeps what was there before, and a refresh takes such a bool out.
	hiddenKey = "configured_hidden"
	// switchesKey is from 2.21 to 2.23, which had only a log that was turned on there.
	switchesKey = "configured_switches"
	// normalisedKey is only in a plan: the attributes of hiddenWhenLeftOut for which the
	// plan has another value than its configuration, as 5m next to 00:05:00. It tells them
	// from those of ignore_changes, where Terraform has the value of the state in the
	// configuration of a plan, and what somebody wrote in that of an apply.
	normalisedKey = "normalised"
	// unreadKey is from an apply that failed: what it wanted to write into an attribute of hiddenWhenLeftOut,
	// where hiddenKey cannot tell yet whether the configuration had it. Maybe the router took it, and only the
	// answer is missing. The next refresh sees that (settled). A bool needs none, as hiddenKey has its value,
	// and a secret gets none.
	unreadKey = "unread"
)

// renamedAttributes are names that the private data of an older release can have: until 2.24 these began with a digit.
// No other attribute may have one of them.
var renamedAttributes = map[string]string{
	"3gpp_info":      "three_gpp_info",
	"3gpp_info_raw":  "three_gpp_info_raw",
	"6to4_interface": "six_to_four_interface",
}

func nameNow(name string) string {
	if now, ok := renamedAttributes[name]; ok {
		return now
	}
	return name
}

// privateData has the attributes under the names of today.
func privateData(private []byte) (map[string]any, error) {
	m := map[string]any{}
	if len(private) == 0 {
		return m, nil
	}
	err := json.Unmarshal(private, &m)
	if m == nil {
		m = map[string]any{}
	}
	for _, v := range m {
		switch v := v.(type) {
		case []any:
			for i, name := range v {
				if name, ok := name.(string); ok {
					v[i] = nameNow(name)
				}
			}
		case map[string]any:
			for old, now := range renamedAttributes {
				if value, ok := v[old]; ok {
					delete(v, old)
					v[now] = value
				}
			}
		}
	}
	return m, err
}

// configured returns the attributes in recordKey, or false without one.
func configured(private []byte) (names []string, ok bool) { return namesIn(private, recordKey) }

func namesIn(private []byte, key string) (names []string, ok bool) {
	m, err := privateData(private)
	list, ok := m[key].([]any)
	if err != nil || !ok {
		return nil, false
	}
	names = []string{} // Not nil, which is no record for withRecord.
	for _, v := range list {
		name, _ := v.(string)
		names = append(names, name)
	}
	return names, true
}

// isRecord tells whether the state is a record: recordKey has all of its values.
func (r leftOutResource) isRecord(private []byte, state cty.Value) bool {
	names, ok := configured(private)
	return ok && !slices.ContainsFunc(r.withValue(state), func(name string) bool { return !slices.Contains(names, name) })
}

// withValue returns the attributes that have a value.
func (r leftOutResource) withValue(state cty.Value) []string {
	names := []string{}
	for _, name := range r.names {
		if !state.IsNull() && !state.GetAttr(name).IsNull() {
			names = append(names, name)
		}
	}
	return names
}

// withRecord returns the private data with the names in recordKey and those of a
// first apply in firstApplyKey, each without the key for nil.
func withRecord(private []byte, names, firstApply []string) ([]byte, error) {
	m, err := privateData(private)
	if err != nil {
		return private, err
	}
	delete(m, recordKey)
	delete(m, firstApplyKey)
	if names != nil {
		m[recordKey] = names
	}
	if firstApply != nil {
		m[firstApplyKey] = firstApply
	}
	return json.Marshal(m)
}

// carried returns the private data for a schema that shows the removal of an attribute that it
// hid in the last apply, or the other way round: the record of it goes to the other key.
// One that was not in the configuration then has no record there, and with a value in the
// state that is no record any more (isRecord). One of r.required was in the configuration, if
// the state has it: an older release did not name it, as it could not be left out.
func (r leftOutResource) carried(private []byte, state cty.Value) ([]byte, error) {
	names, ok := configured(private)
	if !ok || state.IsNull() {
		return private, nil
	}
	hidden, moved := recordedHidden(private), false
	for name := range hidden {
		if slices.Contains(r.names, name) {
			moved = true
			delete(hidden, name)
			names = append(names, name)
		}
	}
	names = slices.DeleteFunc(names, func(name string) bool {
		if !slices.Contains(r.hidden, name) {
			return false
		}
		moved = true
		if hidden[name] = nil; r.stateType.AttributeType(name) == cty.Bool {
			hidden[name] = new(isOn(state, name))
		}
		return true
	})
	for _, name := range r.required {
		if slices.Contains(r.names, name) && !slices.Contains(names, name) && !state.GetAttr(name).IsNull() {
			moved = true
			names = append(names, name)
		}
	}
	if !moved {
		return private, nil
	}
	slices.Sort(names)
	private, err := withRecord(private, slices.Compact(names), nil)
	if err != nil {
		return private, err
	}
	return withHidden(private, hidden)
}

// recordedHidden returns what hiddenKey has, with a *bool for the value of a bool.
func recordedHidden(private []byte) map[string]*bool {
	hidden := map[string]*bool{}
	names, _ := namesIn(private, switchesKey)
	for _, name := range names {
		hidden[name] = new(true)
	}
	m, _ := privateData(private)
	recorded, _ := m[hiddenKey].(map[string]any)
	for name, v := range recorded {
		hidden[name] = nil
		if on, ok := v.(bool); ok {
			hidden[name] = &on
		}
	}
	return hidden
}

// withHidden returns the private data with this in hiddenKey.
func withHidden(private []byte, hidden map[string]*bool) ([]byte, error) {
	m, err := privateData(private)
	if err != nil {
		return private, err
	}
	delete(m, switchesKey)
	delete(m, hiddenKey)
	if len(hidden) > 0 {
		m[hiddenKey] = hidden
	}
	return json.Marshal(m)
}

// withNormalised returns the private data of a plan with normalisedKey.
func (r leftOutResource) withNormalised(private []byte, config, planned cty.Value) ([]byte, error) {
	names := []string{}
	for _, name := range r.hidden {
		if v := config.GetAttr(name); !v.IsNull() && !v.RawEquals(planned.GetAttr(name)) {
			names = append(names, name)
		}
	}
	m, err := privateData(private)
	if err != nil || len(names) == 0 {
		return private, err
	}
	m[normalisedKey] = names
	return json.Marshal(m)
}

// hiddenConfigured returns what an apply writes to hiddenKey. It takes the configuration
// and not the plan: with ignore_changes, Terraform has the value of the state in that
// one, as if somebody had written it there. What the configuration has next to
// ignore_changes was not written, so it is not recorded, but it does not take away a
// record from before. And it takes the state: with safe_mode it is as before an update
// that failed (keepUndoneState).
func (r leftOutResource) hiddenConfigured(config, planned, now cty.Value, private []byte, failed bool) map[string]*bool {
	before := recordedHidden(private)
	normalised, _ := namesIn(private, normalisedKey)
	hidden := map[string]*bool{}
	for _, name := range r.hidden {
		old, was := before[name]
		if failed && was {
			hidden[name] = old // Maybe the router still has it.
		}
		switch v := config.GetAttr(name); {
		case v.IsNull():
			if was && r.lacks(name) {
				hidden[name] = old // For when the router is back on the newer release (reset).
			}
		case v.Type() != cty.Bool:
			ignored := !v.RawEquals(planned.GetAttr(name)) && !slices.Contains(normalised, name)
			if !failed && (was || !ignored) { // Else maybe the router has refused it, and has what nobody configured.
				hidden[name] = nil
			}
		case failed && was && old != nil && *old: // Also with a false that it maybe did not write.
		case v.True() == isOn(now, name):
			hidden[name] = new(v.True())
		}
	}
	return hidden
}

// unread returns what an apply that failed writes to unreadKey: for a line that is new, and for one that was removed.
func (r leftOutResource) unread(config, planned cty.Value, private []byte) map[string]json.RawMessage {
	before, unread := recordedHidden(private), map[string]json.RawMessage{}
	normalised, _ := namesIn(private, normalisedKey)
	for _, name := range r.hidden {
		line, value := config.GetAttr(name), planned.GetAttr(name)
		_, was := before[name]
		if r.schema[name].Sensitive || value.Type() == cty.Bool || !value.IsWhollyKnown() || was != line.IsNull() {
			continue
		}
		if !was && !line.RawEquals(value) && !slices.Contains(normalised, name) {
			continue // ignore_changes
		}
		if b, err := ctyjson.Marshal(value, value.Type()); err == nil {
			unread[name] = b
		}
	}
	return unread
}

func withUnread(private []byte, unread map[string]json.RawMessage) ([]byte, error) {
	m, err := privateData(private)
	if err != nil {
		return private, err
	}
	delete(m, unreadKey)
	if len(unread) > 0 {
		m[unreadKey] = unread
	}
	return json.Marshal(m)
}

// settled changes what hiddenKey has after an apply that failed, now that the router has answered: a new line that it has
// taken was there, and a removed one whose value it has given up is gone.
func (r leftOutResource) settled(private []byte, hidden map[string]*bool, now cty.Value) {
	var m map[string]json.RawMessage
	var unread map[string]json.RawMessage
	if json.Unmarshal(private, &m) != nil || json.Unmarshal(m[unreadKey], &unread) != nil {
		return
	}
	for name, b := range unread {
		name = nameNow(name)
		if !slices.Contains(r.hidden, name) {
			continue
		}
		wanted, err := ctyjson.Unmarshal(b, r.stateType.AttributeType(name))
		if has := now.GetAttr(name); err != nil || has.IsNull() != wanted.IsNull() || !r.same(name, has, wanted) {
			continue
		}
		if _, was := hidden[name]; was {
			delete(hidden, name)
		} else {
			hidden[name] = nil
		}
	}
}

func isOn(state cty.Value, name string) bool {
	return !state.IsNull() && state.GetAttr(name).RawEquals(cty.True)
}

func (r leftOutResource) decode(values ...*tfprotov5.DynamicValue) ([]cty.Value, error) {
	decoded := make([]cty.Value, len(values))
	for i, v := range values {
		var err error
		if decoded[i], err = msgpack.Unmarshal(v.MsgPack, r.stateType); err != nil {
			return nil, err
		}
	}
	return decoded, nil
}

// replace encodes the object with other values of some attributes.
func (r leftOutResource) replace(object cty.Value, values map[string]cty.Value) (*tfprotov5.DynamicValue, error) {
	b, err := msgpack.Marshal(withValues(object, values), r.stateType)
	return &tfprotov5.DynamicValue{MsgPack: b}, err
}

func withValues(object cty.Value, values map[string]cty.Value) cty.Value {
	attrs := object.AsValueMap()
	maps.Copy(attrs, values)
	return cty.ObjectVal(attrs)
}

func hasError(diags []*tfprotov5.Diagnostic) bool {
	return slices.ContainsFunc(diags, func(d *tfprotov5.Diagnostic) bool { return d.Severity == tfprotov5.DiagnosticSeverityError })
}

// readResource leaves out of a record what the router has in other attributes, and
// forgets the hidden bools that somebody has switched since the last apply.
func (s *leftOutServer) readResource(ctx context.Context, req *tfprotov5.ReadResourceRequest) (*tfprotov5.ReadResourceResponse, error) {
	resp, err := s.GRPCProviderServer.ReadResource(ctx, req)
	r, ok := s.resources[req.TypeName]
	if !ok || err != nil || resp.NewState == nil {
		return resp, err
	}
	v, err := r.decode(req.CurrentState, resp.NewState)
	if err != nil {
		return resp, err
	}
	before, now := v[0], v[1]
	private, err := r.carried(req.Private, before)
	if err != nil {
		return resp, err
	}
	if resp.Private, err = r.carried(resp.Private, before); err != nil {
		return resp, err
	}
	m, _ := privateData(resp.Private)
	if hidden := recordedHidden(resp.Private); !now.IsNull() && (len(hidden) > 0 || m[unreadKey] != nil) {
		r.settled(resp.Private, hidden, now)
		// Switched by hand: one that is switched back by hand later is not of the configuration.
		maps.DeleteFunc(hidden, func(name string, on *bool) bool {
			return !slices.Contains(r.hidden, name) || on != nil && *on != isOn(now, name)
		})
		if resp.Private, err = withHidden(resp.Private, hidden); err != nil {
			return resp, err
		}
		if resp.Private, err = withUnread(resp.Private, nil); err != nil {
			return resp, err
		}
	}
	if before.IsNull() || now.IsNull() || !r.isRecord(private, before) {
		return resp, nil
	}
	names, _ := configured(private)
	changed := map[string]cty.Value{}
	for _, name := range r.names {
		if !slices.Contains(names, name) {
			changed[name] = before.GetAttr(name) // null
		}
	}
	resp.NewState, err = r.replace(now, changed)
	return resp, err
}

// planResourceChange has what the SDK does not show, as it takes a false, 0, ""
// and [] for no value: their removal, and that one is new in the configuration
// (the state does not tell what the router has there; a release before this never
// sent one that was added). It has an error for a removal that the router cannot
// do. The state of an import or of a release before this has values that maybe
// nobody configured: their removal, or the default of the provider that takes
// their place, gets a warning, and what the router cannot clear stays, so that
// such a plan never fails for it.
func (s *leftOutServer) planResourceChange(ctx context.Context, req *tfprotov5.PlanResourceChangeRequest) (*tfprotov5.PlanResourceChangeResponse, error) {
	r, ok := s.resources[req.TypeName]
	asked := req.Config
	if ok {
		config, err := r.withoutEmpty(req.Config)
		if err != nil {
			return nil, err
		}
		proposed, err := r.withoutEmpty(req.ProposedNewState)
		if err != nil {
			return nil, err
		}
		copied := *req
		copied.Config, copied.ProposedNewState, asked, req = config, proposed, config, &copied
		if copied.Config, copied.ProposedNewState, err = r.withSwitched(req); err != nil {
			return nil, err
		}
	}
	resp, err := s.GRPCProviderServer.PlanResourceChange(ctx, req)
	if !ok || err != nil || resp.PlannedState == nil || hasError(resp.Diagnostics) {
		return resp, err
	}
	if isNullValue(req.ProposedNewState) {
		if _, ok := dataLost[req.TypeName]; ok {
			v, err := r.decode(req.PriorState)
			if err != nil {
				return resp, err
			}
			resp.Diagnostics = append(resp.Diagnostics, dataLostWarning(req.TypeName, v[0], false)...)
		}
		return resp, nil
	}
	v, err := r.decode(req.PriorState, asked, resp.PlannedState)
	if err != nil {
		return resp, err
	}
	prior, config, planned := v[0], v[1], v[2]
	if planned.IsNull() || config.IsNull() {
		return resp, nil
	}
	private, err := r.carried(req.PriorPrivate, prior) // Without a refresh, nothing has done that yet.
	if err != nil {
		return resp, err
	}
	record := prior.IsNull() || r.isRecord(private, prior)
	recorded, _ := configured(private)
	names := []string{}
	changed := map[string]cty.Value{}
	removed := removedValues{}
	stays := []string{} // On the router, but not in the state: it is no record.
	for _, name := range r.names {
		now, none := planned.GetAttr(name), cty.NullVal(r.stateType.AttributeType(name))
		before := none
		if !prior.IsNull() {
			before = prior.GetAttr(name)
		}
		switch {
		case !config.GetAttr(name).IsNull(): // Or ignore_changes, for which Terraform puts the value of the state there.
			names = append(names, name)
			added := !slices.Contains(recorded, name) && !r.schema[name].ForceNew && !onlyInProvider(r.schema, name)
			if now.IsNull() && (prior.IsNull() || !before.IsNull() || added) {
				changed[name] = config.GetAttr(name)
			}
		case before.IsNull():
			changed[name] = none
		case r.emptyIsNone(name) && before.RawEquals(cty.StringVal("")):
			changed[name], stays = before, append(stays, name) // Of release 2.24. Nothing to change, and no update for it.
		case !record && (isZeroCty(before) || now.RawEquals(before)) && !r.zeroIsSet(name, before, prior, planned):
			// Not on the plan of the SDK, and not sent.
			changed[name], stays = before, append(stays, name)
		case before.Type() == cty.String && before.IsKnown() && isHidden(before.AsString()):
			changed[name] = none // The asterisks of an older release, which nobody sends (leaveHidden).
		default: // The SDK plans an empty list as [].
			changed[name], removed[name] = none, before
		}
	}
	maps.Copy(changed, r.reset(private, prior, config))
	planned = withValues(planned, changed)
	refused := r.refused(removed, planned)
	undecided := map[string]cty.Value{}
	for name := range removed {
		if !record && clearingOf(r.schema, name, planned).undecided {
			undecided[name] = cty.UnknownVal(r.stateType.AttributeType(name)) // It is cleared, or stays: the apply plans again.
		}
	}
	if !record && len(refused) > 0 {
		// Not replaced for an attribute that stays. The SDK then has the ID as a reason, too.
		reason := slices.ContainsFunc(resp.RequiresReplace, func(p *tftypes.AttributePath) bool {
			for name := range refused {
				if p.Equal(tftypes.NewAttributePath().WithAttributeName(name)) {
					return false
				}
			}
			return !p.Equal(tftypes.NewAttributePath().WithAttributeName("id"))
		})
		if !reason {
			resp.RequiresReplace = nil
			for name := range refused {
				undecided[name], stays = removed[name], append(stays, name)
				delete(removed, name)
			}
		}
	}
	planned = withValues(planned, undecided)
	// The apply takes what stays on the router out of the state, so the plan has to
	// say that: another resource can refer to it. Without a change there is no apply.
	left := map[string]cty.Value{}
	change := changes(prior, planned)
	if len(resp.RequiresReplace) > 0 {
		change = certainChange
	}
	for _, name := range stays {
		switch typ := r.stateType.AttributeType(name); change {
		case certainChange:
			left[name] = cty.NullVal(typ)
		case maybeChange:
			left[name] = cty.UnknownVal(typ)
		}
	}
	planned = withValues(planned, left)
	if resp.PlannedState, err = r.replace(planned, nil); err != nil {
		return resp, err
	}
	maps.DeleteFunc(removed, func(name string, _ cty.Value) bool { return onlyInProvider(r.schema, name) })
	switch {
	case record && len(resp.RequiresReplace) == 0:
		resp.Diagnostics = append(resp.Diagnostics, r.removalErrors(removed, refused)...)
	case !record && change != noChange:
		w := firstApply{path: r.schema[MetaResourcePath].Default.(string)}
		w.cleared, w.defaults = r.removedOthers(prior, config, planned)
		for name := range removed {
			if v, ok := undecided[name]; ok && !v.IsKnown() {
				w.maybe = append(w.maybe, name)
			} else {
				w.cleared = append(w.cleared, name)
			}
			if removed[name].Type() == cty.Bool && removed[name].False() {
				w.falses = append(w.falses, name)
			}
		}
		w.refused = refusedFalses(w.path, config, w.falses)
		if len(resp.RequiresReplace) == 0 {
			w.stays = slices.Collect(maps.Keys(refused))
		}
		resp.Diagnostics = append(resp.Diagnostics, w.warning()...)
	}
	resp.Diagnostics = append(resp.Diagnostics, r.serviceOffWarning(req.TypeName, routerHost(s.provider.Meta()), prior, config, planned, record)...)
	resp.Diagnostics = append(resp.Diagnostics, r.switchedWarning(req.TypeName, routerHost(s.provider.Meta()), prior, config, planned, len(resp.RequiresReplace) > 0)...)
	resp.Diagnostics = append(resp.Diagnostics, r.encryptionOffWarning(req.TypeName, routerHost(s.provider.Meta()), prior, config, planned, record)...)
	resp.Diagnostics = append(resp.Diagnostics, r.fastPathError(prior, config, planned)...)
	if len(resp.RequiresReplace) > 0 {
		resp.Diagnostics = append(resp.Diagnostics, dataLostWarning(req.TypeName, prior, true)...)
	} else {
		resp.Diagnostics = append(resp.Diagnostics, dataCutWarning(req.TypeName, prior, planned)...)
	}
	if record {
		stays = nil
	}
	if resp.PlannedPrivate, err = withRecord(resp.PlannedPrivate, names, stays); err != nil {
		return resp, err
	}
	// The SDK leaves it out: for an apply that fails.
	if resp.PlannedPrivate, err = withHidden(resp.PlannedPrivate, recordedHidden(private)); err != nil {
		return resp, err
	}
	resp.PlannedPrivate, err = r.withNormalised(resp.PlannedPrivate, config, planned)
	return resp, err
}

// change tells what a plan does with a resource.
type change int

const (
	noChange      change = iota
	maybeChange          // only values that are not known yet differ: they can turn out to be the old ones
	certainChange        // a known value differs
)

func changes(prior, planned cty.Value) change {
	c := noChange
	if prior.IsNull() {
		return certainChange
	}
	for name, before := range prior.AsValueMap() {
		switch now := planned.GetAttr(name); {
		case now.RawEquals(before):
		case now.IsWhollyKnown():
			return certainChange
		default:
			c = maybeChange
		}
	}
	return c
}

// removedOthers returns what a plan changes on the router besides r.names, and the
// configuration does not have. It removes what is in the blocks, as input.filter,
// and alwaysManaged, and sets others to the default of the provider.
func (r leftOutResource) removedOthers(prior, config, planned cty.Value) (names, defaults []string) {
	gone := func(prior, config, planned cty.Value) bool {
		return config.IsNull() && !prior.IsNull() && !isZeroCty(prior) && (planned.IsNull() || planned.IsKnown() && isZeroCty(planned))
	}
	for _, name := range alwaysManaged[r.schema[MetaResourcePath].Default.(string)] {
		if _, ok := r.schema[name]; ok && gone(prior.GetAttr(name), config.GetAttr(name), planned.GetAttr(name)) {
			names = append(names, name)
		}
	}
	reset := func(attr *schema.Schema, prior, config, planned cty.Value) bool {
		return config.IsNull() && !prior.IsNull() && !planned.RawEquals(prior) && isDefault(attr, planned)
	}
	for name, attr := range r.schema {
		if reset(attr, prior.GetAttr(name), config.GetAttr(name), planned.GetAttr(name)) && !onlyInProvider(r.schema, name) {
			defaults = append(defaults, name)
		}
		block, ok := attr.Elem.(*schema.Resource)
		if !ok || attr.Type != schema.TypeList || attr.MaxItems != 1 || onlyInProvider(r.schema, name) {
			continue
		}
		object := func(v cty.Value) cty.Value {
			if list := v.GetAttr(name); list.IsKnown() && !list.IsNull() && list.LengthInt() > 0 {
				return list.Index(cty.Zero)
			} else if !list.IsKnown() {
				return cty.DynamicVal
			}
			return cty.NullVal(cty.DynamicPseudoType)
		}
		before, in, now := object(prior), object(config), object(planned)
		if before.IsNull() || !before.IsKnown() || !in.IsKnown() || !now.IsKnown() {
			continue
		}
		field := func(v cty.Value, name string) cty.Value {
			if v.IsNull() {
				return cty.NullVal(cty.DynamicPseudoType)
			}
			return v.GetAttr(name)
		}
		for inner, attr := range block.Schema {
			switch v := field(before, inner); {
			// In a block, the state also has a 0, false or "" for what the router does not report.
			case reset(attr, v, field(in, inner), field(now, inner)) && !isZeroCty(v):
				defaults = append(defaults, name+"."+inner)
			case gone(v, field(in, inner), field(now, inner)) && !isDefault(attr, v):
				names = append(names, name+"."+inner)
			}
		}
	}
	return names, defaults
}

// removedValues are attributes that a change removes, with the value they have.
type removedValues map[string]cty.Value

// refused returns those that RouterOS cannot clear, with the reason. A "", [] or
// false is no value on the router either: there is nothing to clear. A 0 can be one.
func (r leftOutResource) refused(removed removedValues, planned cty.Value) map[string]clearing {
	refused := map[string]clearing{}
	for name, v := range removed {
		empty := isZeroCty(v) && v.Type() != cty.Number
		if r.emptyIsNone(name) {
			continue // The plan replaces the resource for it, also after an import.
		}
		if c := clearingOf(r.schema, name, planned); c.refused != "" && !empty {
			refused[name] = c
		}
	}
	return refused
}

// applyResourceChange keeps the values of the configuration in the state, and
// records which attributes have one. Terraform plans again right before, with
// all values known, so a removal that the router cannot do has failed there.
func (s *leftOutServer) applyResourceChange(ctx context.Context, req *tfprotov5.ApplyResourceChangeRequest) (*tfprotov5.ApplyResourceChangeResponse, error) {
	r, ok := s.resources[req.TypeName]
	if !ok {
		return s.GRPCProviderServer.ApplyResourceChange(ctx, req)
	}
	without, err := r.withoutEmpty(req.Config)
	if err != nil {
		return nil, err
	}
	same := *req
	same.Config, req = without, &same
	v, err := r.decode(req.PriorState, req.PlannedState, req.Config)
	if err != nil {
		return nil, err
	}
	prior, planned, config := v[0], v[1], v[2]
	names, _ := configured(req.PlannedPrivate)
	stays, first := namesIn(req.PlannedPrivate, firstApplyKey)
	if len(stays) > 0 && !prior.IsNull() && !planned.IsNull() {
		// For the SDK they do not change: it would send what clears them.
		same := map[string]cty.Value{}
		for _, name := range stays {
			same[name] = prior.GetAttr(name)
		}
		state, err := r.replace(planned, same)
		if err != nil {
			return nil, err
		}
		copied := *req
		copied.PlannedState, req = state, &copied
	}
	if reset := r.wasReset(prior, planned, config); len(reset) > 0 {
		c, err := r.replace(config, reset)
		if err != nil {
			return nil, err
		}
		copied := *req
		copied.Config, req = c, &copied
	}
	resp, err := s.GRPCProviderServer.ApplyResourceChange(ctx, req)
	if err != nil || resp.NewState == nil {
		return resp, err
	}
	if v, err = r.decode(resp.NewState); err != nil || v[0].IsNull() || planned.IsNull() {
		return resp, err
	}
	now, failed := v[0], hasError(resp.Diagnostics)
	changed := map[string]cty.Value{}
	for _, name := range r.names {
		switch {
		case slices.Contains(names, name):
			// The SDK has the values of the plan in the state also when they were not
			// written. A new false, 0, "" or [] would not show again: the router does not
			// have to report another value.
			if v := now.GetAttr(name); failed && !prior.IsNull() && prior.GetAttr(name).IsNull() && !v.IsNull() && isZeroCty(v) {
				changed[name] = cty.NullVal(v.Type())
			}
		case failed && !prior.IsNull() && !prior.GetAttr(name).IsNull():
			changed[name] = prior.GetAttr(name) // Not removed: the next plan has to show it again.
		default:
			changed[name] = cty.NullVal(now.GetAttr(name).Type())
		}
	}
	if resp.NewState, err = r.replace(now, changed); err != nil {
		return resp, err
	}
	switch {
	case failed && first:
		names = nil // Still no record.
	case failed: // Also what was not removed, and not what is new and was maybe not written.
		names = r.withValue(withValues(now, changed))
	}
	if resp.Private, err = withRecord(resp.Private, names, nil); err != nil {
		return resp, err
	}
	resp.Private, err = withHidden(resp.Private, r.hiddenConfigured(config, planned, now, req.PlannedPrivate, failed))
	if err != nil || !failed {
		return resp, err
	}
	resp.Private, err = withUnread(resp.Private, r.unread(config, planned, req.PlannedPrivate))
	return resp, err
}

// isZeroCty tells whether a value is what the SDK has for no value.
func isZeroCty(v cty.Value) bool {
	switch v.Type() {
	case cty.Bool:
		return v.False()
	case cty.String:
		return v.AsString() == ""
	case cty.Number:
		return v.AsBigFloat().Sign() == 0
	}
	return v.CanIterateElements() && v.LengthInt() == 0
}

// zeroIsSet tells whether a false or a 0 is a value that somebody set on the router:
// what clears the attribute brings another one, or none. An empty text or list is
// none, and so is a false of what is only there or not, as a flag. It is no such
// value either where it was the default of the item before the change (defaultBy).
func (r leftOutResource) zeroIsSet(name string, v, prior, planned cty.Value) bool {
	if typ := v.Type(); typ != cty.Bool && typ != cty.Number || !isZeroCty(v) {
		return false
	}
	if meta, ok := r.schema[MetaSetUnsetFields]; ok && v.Type() == cty.Bool {
		if _, ok := loadSkipFields(meta.Default.(string))[name]; ok {
			return false
		}
	}
	field := attributeFields(r.schema)[name]
	for _, fields := range assumedWays[r.schema[MetaResourcePath].Default.(string)] {
		if slices.Contains(fields, field) {
			return false // Nobody measured its default: it can be this value.
		}
	}
	for _, item := range []cty.Value{prior, planned} {
		if c := clearingOf(r.schema, name, item); c.key == "" || c.value == "no" || c.value == "0" { // Without a key, nothing clears it.
			return false
		}
	}
	return true
}

// hasDefault tells whether the provider has a default for a setting of the router.
func hasDefault(s map[string]*schema.Schema) bool {
	for name, attr := range s {
		if attr.Default != nil && !reMetadataFields.MatchString(name) && !onlyInProvider(s, name) {
			return strings.HasPrefix(s[MetaResourcePath].Default.(string), "/") // Not the keys that only Terraform has.
		}
	}
	return false
}

// isDefault tells whether a value is the Default of the schema.
func isDefault(attr *schema.Schema, v cty.Value) bool {
	if attr.Default == nil || v.IsNull() || !v.IsKnown() {
		return false
	}
	text, err := convert.Convert(v, cty.String)
	return err == nil && text.AsString() == fmt.Sprint(attr.Default)
}

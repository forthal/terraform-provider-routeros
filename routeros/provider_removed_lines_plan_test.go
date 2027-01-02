package routeros

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/convert"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// ownRemovalTexts are the attributes that say by hand what a removed line does. plans is that in the words of the others,
// for the configuration with nothing else in it; with a value of another attribute, it is for the configuration with that.
var ownRemovalTexts = map[string][]struct{ with, value, plans string }{
	"/ipv6/address advertise": {{"address", "2001:db8::1/64", fmt.Sprintf(removalBringsBack, "true")}, {"address", "2001:db8::1/48", ""}},
	// What a group without both does is in TestUserManagerUserGroupNewAuthsLeftOut.
	"/user-manager/user/group allowed_auth_methods": {{"offered_eap_methods", "tls", removalChangesNothing}},
	"/user-manager/user/group offered_eap_methods":  {{"allowed_auth_methods", "pap", removalChangesNothing}},
}

var (
	reBringsBack   = regexp.MustCompile("Removing the line sets it back to `([^`]*)`\\.")
	reWhile        = regexp.MustCompile("Removing the line gives an error in the plan while `([^`]*)` is ([^.]*)\\.")
	reOfWhile      = regexp.MustCompile("not set|`([^`]*)`")
	reReplacesWith = regexp.MustCompile("Removing the line deletes the object and creates it again with `([^`]*)`\\.")
	reTurnsOff     = regexp.MustCompile(`Removing the line turns [^.]* off, and the plan warns\.`)
	reSwitches     = regexp.MustCompile("Removing the line `disabled = (true|false)` turns it (on|off), and the plan warns\\.")
)

// noSettingsTestClient reports nothing in a menu of settings, for the plans that ask the router.
type noSettingsTestClient struct{ nameToIdTestClient }

func (c noSettingsTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result any) error {
	if _, ok := result.(*MikrotikItem); ok {
		return nil
	}
	return c.nameToIdTestClient.SendRequest(method, url, item, result)
}

// What the page of each attribute says about a removed line is what the plan does: for every optional attribute outside of
// blocks, of every resource, through the provider as Terraform talks to it. Terraform asks for the pages before the provider
// knows the release of the router, and plans after that.
func TestPlansDoWhatThePagesSay(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = ""
	blocks, provider := described(t), Provider()
	provider.SetMeta(noSettingsTestClient{})
	server := providerServer(provider).(*leftOutServer)
	versions := append([]string{""}, supportedReleases(t)...)
	for _, version := range versions {
		RouterOSVersion = version
		var seen atomic.Int32
		t.Run(cmp.Or(version, "no release yet"), func(t *testing.T) { // It ends after its parallel tests.
			for resource, r := range provider.ResourcesMap {
				t.Run(resource, func(t *testing.T) {
					t.Parallel()
					for _, a := range blocks[resource].Attributes {
						attr, ok := r.Schema[a.Name] // No write-only twins: provider_write_only_test.go has them.
						if !ok || !attr.Optional || reMetadataFields.MatchString(a.Name) {
							continue
						}
						if _, block := attr.Elem.(*schema.Resource); block {
							continue
						}
						seen.Add(1)
						removalPlan{t: t, server: server, r: server.provider.ResourcesMap[resource], resource: resource, name: a.Name}.compare(a.Description)
					}
				})
			}
		})
		if !t.Failed() && seen.Load() < 4000 {
			t.Errorf("RouterOS %q: only %d attributes", version, seen.Load())
		}
	}
}

// supportedReleases are those with a dump of their syntax.
func supportedReleases(t *testing.T) (releases []string) {
	t.Helper()
	files, err := filepath.Glob("../tools/schema_changes/syntax/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if name := strings.TrimSuffix(filepath.Base(file), ".json"); !strings.Contains(name, "-") { // No single device.
			releases = append(releases, numericRouterOSVersion(name))
		}
	}
	if len(releases) < 3 {
		t.Fatalf("only the releases %v", releases)
	}
	return releases
}

// The names of the fields before the provider knows the release are those of the oldest one that it supports.
func TestOldestRelease(t *testing.T) {
	oldest := slices.MinFunc(supportedReleases(t), func(a, b string) int {
		x, _ := parseRouterOSVersion(a)
		y, _ := parseRouterOSVersion(b)
		return cmp.Compare(x, y)
	})
	if !strings.HasPrefix(oldest+".", oldestRelease+".") {
		t.Errorf("oldestRelease is %s, and the oldest supported release is %s", oldestRelease, oldest)
	}
}

// compare plans the removal of the attribute, and compares that with the description.
func (p removalPlan) compare(description string) {
	p.t.Helper()
	fail := func(with map[string]cty.Value, before cty.Value, got string) {
		p.t.Helper()
		p.t.Errorf("%s: %s = %#v with %#v: the plan %s, and the page says %q", p.resource, p.name, before, with, got, description)
	}
	path := ""
	if r, ok := p.server.resources[p.resource]; ok {
		path = r.path()
	}
	for _, before := range p.values() {
		if own := ownRemovalTexts[path+" "+p.name]; own != nil {
			for _, o := range own {
				with := map[string]cty.Value{o.with: p.value(o.with, o.value)}
				if got := p.plan(before, with); got != plannedBy(o.plans, before) {
					fail(with, before, got)
				}
			}
			continue
		}
		if min, newer := minVersionAttributes[path][p.name]; newer && routerLacks(min) && p.server.resources[p.resource].resets[p.name] != cty.NilVal {
			if got := p.plan(before, nil); got != "changes nothing" { // The router has no such field (reset).
				fail(nil, before, got)
			}
			continue
		}
		if m := reWhile.FindStringSubmatch(description); m != nil {
			for _, v := range reOfWhile.FindAllStringSubmatch(m[2], -1) {
				with := map[string]cty.Value{m[1]: p.value(m[1], v[1])}
				if got := p.plan(before, with); got != "is an error" && !before.RawEquals(cty.False) { // A false is nothing to clear.
					fail(with, before, got)
				}
			}
			with := map[string]cty.Value{m[1]: p.other(m[1])}
			if got := p.plan(before, with); got == "is an error" {
				fail(with, before, got)
			}
			continue
		}
		if got := p.plan(before, nil); got != plannedBy(description, before) {
			fail(nil, before, got)
		}
	}
}

// plannedBy is what the plan has to do for what the page says, in the words of removalPlan.plan.
func plannedBy(says string, before cty.Value) string {
	if m := reSwitches.FindStringSubmatch(says); m != nil {
		if m[1] != map[string]string{"on": "true", "off": "false"}[m[2]] {
			return "does the opposite"
		}
		if m[1] != fmt.Sprint(before.True()) {
			return "changes nothing" // As a new item is.
		}
		return "turns it " + m[2] + ", and warns"
	}
	back := ""
	if m := reBringsBack.FindStringSubmatch(says); m != nil {
		back = m[1]
	}
	switch {
	case back == "" && before.Type() == cty.Bool && before.False() && !reReplacesWith.MatchString(says):
		return "changes nothing" // There is nothing to take away.
	case strings.Contains(says, removalReplaces):
		return "replaces the item"
	case reReplacesWith.MatchString(says):
		if reReplacesWith.FindStringSubmatch(says)[1] == shownValue(before) {
			return "changes nothing"
		}
		return "replaces the item"
	case strings.Contains(says, removalRefused):
		return "is an error"
	case strings.Contains(says, removalChangesNothing), back != "" && back == shownValue(before):
		return "changes nothing"
	case back != "":
		return "brings back " + back
	case reTurnsOff.MatchString(says):
		return "takes it away, and warns"
	}
	return "takes it away"
}

// removalPlan plans the removal of one attribute.
type removalPlan struct {
	t              *testing.T
	server         *leftOutServer
	r              *schema.Resource
	resource, name string
	line           cty.Value // In the configuration now: none, or an empty text.
	unrecorded     bool      // As after an import, or an update from an older release.
}

// value is one of another attribute, or null for an empty text.
func (p removalPlan) value(name, text string) cty.Value {
	typ := p.r.CoreConfigSchema().ImpliedType().AttributeType(name)
	if text == "" {
		return cty.NullVal(typ)
	}
	from := cty.StringVal(text)
	if typ.IsCollectionType() {
		from = cty.TupleVal([]cty.Value{from})
	}
	v, err := convert.Convert(from, typ)
	if err != nil {
		p.t.Fatalf("%s: %s: %v", p.resource, name, err)
	}
	return v
}

// other is a value that no page names.
func (p removalPlan) other(name string) cty.Value {
	if p.r.Schema[name].Type == schema.TypeBool {
		return cty.NullVal(cty.Bool)
	}
	return p.value(name, "another")
}

// values are what the router can have before.
func (p removalPlan) values() (values []cty.Value) {
	typ := p.r.CoreConfigSchema().ImpliedType().AttributeType(p.name)
	for _, text := range []string{"true", "false", "7", "5m", "a-word"} {
		from := cty.StringVal(text)
		switch {
		case typ.IsMapType():
			from = cty.MapVal(map[string]cty.Value{"a": from})
		case typ.IsCollectionType():
			from = cty.TupleVal([]cty.Value{from})
		}
		if v, err := convert.Convert(from, typ); err == nil && (typ != cty.String || text != "true" && text != "false") {
			values = append(values, v)
		}
	}
	return values
}

// plan tells what the plan does when the line is removed that the last apply had.
func (p removalPlan) plan(before cty.Value, with map[string]cty.Value) string {
	p.t.Helper()
	typ := p.r.CoreConfigSchema().ImpliedType()
	encode := func(more map[string]cty.Value) *tfprotov5.DynamicValue {
		v := nullAttributes(typ)
		maps.Copy(v, with)
		maps.Copy(v, more)
		b, err := msgpack.Marshal(cty.ObjectVal(v), typ)
		if err != nil {
			p.t.Fatal(err)
		}
		return &tfprotov5.DynamicValue{MsgPack: b}
	}
	recorded, private := []string{p.name}, []byte(nil)
	for name, v := range with {
		if !v.IsNull() {
			recorded = append(recorded, name)
		}
	}
	slices.Sort(recorded)
	private, err := withRecord(private, recorded, nil)
	if err == nil {
		var on *bool
		if before.Type() == cty.Bool {
			on = new(before.True())
		}
		if slices.Contains(p.server.resources[p.resource].hidden, p.name) {
			private, err = withHidden(private, map[string]*bool{p.name: on})
		}
	}
	if err != nil {
		p.t.Fatal(err)
	}
	state := map[string]cty.Value{"id": cty.StringVal("*1"), p.name: before}
	proposed := map[string]cty.Value{"id": cty.StringVal("*1")}
	if p.r.Schema[p.name].Computed {
		proposed[p.name] = before
	}
	config := map[string]cty.Value{}
	if p.line != cty.NilVal {
		config[p.name], proposed[p.name] = p.line, p.line
	}
	if p.unrecorded {
		private = nil
	}
	resp, err := p.server.PlanResourceChange(p.t.Context(), &tfprotov5.PlanResourceChangeRequest{TypeName: p.resource,
		PriorState: encode(state), ProposedNewState: encode(proposed), Config: encode(config), PriorPrivate: private})
	if err != nil {
		p.t.Fatalf("%s: %s: %v", p.resource, p.name, err)
	}
	warns, goes := false, ""
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov5.DiagnosticSeverityError {
			if strings.Contains(d.Summary+d.Detail, "cannot be removed from the configuration") {
				return "is an error"
			}
			return "has the error " + d.Summary + ": " + d.Detail
		}
		for _, word := range []string{"on", "off"} {
			if p.name == KeyDisabled && strings.Contains(d.Summary, " goes "+word+": ") {
				goes = word
			}
		}
		warns = warns || strings.Contains(d.Summary, "encryption") || strings.Contains(d.Summary, "IPsec")
	}
	if goes != "" {
		return p.switched(resp, goes)
	}
	for _, path := range resp.RequiresReplace {
		if strings.Contains(path.String(), `"`+p.name+`"`) {
			return "replaces the item"
		}
	}
	after, err := msgpack.Unmarshal(resp.PlannedState.MsgPack, typ)
	if err != nil {
		p.t.Fatal(err)
	}
	v := after.GetAttr(p.name)
	if !v.IsKnown() {
		return "is not known"
	}
	if !v.IsNull() && v.RawEquals(before) {
		return "changes nothing"
	}
	back := shownValue(v)
	if r, ok := p.server.resources[p.resource]; ok && v.IsNull() { // The update sends what clears it.
		attr := *p.r.Schema[p.name]
		if attr.Type == schema.TypeSet {
			attr.Type = schema.TypeList // In the order of RouterOS.
		}
		value := clearingOf(r.schema, p.name, after).value
		if yes := map[string]string{"yes": "true", "no": "false"}[value]; attr.Type == schema.TypeBool {
			value = cmp.Or(yes, value)
		}
		if sent, err := newValueOf(&attr, value); err == nil {
			back = shownValue(sent)
		}
	}
	switch {
	case warns:
		return "takes it away, and warns"
	case back == shownValue(before):
		return "changes nothing" // true -> null, and the router has the true by itself.
	case back != "":
		return "brings back " + back
	}
	return "takes it away"
}

// switched tells what a plan does that warns that the item goes on or off. Also one that replaces the item plans the value.
func (p removalPlan) switched(resp *tfprotov5.PlanResourceChangeResponse, goes string) string {
	after, err := msgpack.Unmarshal(resp.PlannedState.MsgPack, p.r.CoreConfigSchema().ImpliedType())
	if err != nil {
		p.t.Fatal(err)
	}
	if v := after.GetAttr(p.name); !v.RawEquals(cty.BoolVal(goes == "off")) {
		return fmt.Sprintf("warns that it goes %s, and plans %#v", goes, v)
	}
	return "turns it " + goes + ", and warns"
}

// Terraform asks for the pages before the provider knows the release of the router, and the documentation is of no release.
// Both say the same as the provider would say on each supported release.
func TestDescriptionsOfRemovalsOnEachRelease(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = ""
	want := described(t)
	for _, version := range supportedReleases(t) {
		RouterOSVersion = version
		for resource, block := range described(t) {
			for i, a := range block.Attributes {
				if w := want[resource].Attributes[i]; a.Name != w.Name || a.Description != w.Description {
					t.Errorf("RouterOS %s: %s: %s: %q, and without a release %q", version, resource, a.Name, a.Description, w.Description)
				}
			}
		}
	}
}

// An entry of an address list with a timeout stays a dynamic one until somebody deletes it, so the plan replaces it: also
// after an import, and for an empty text.
func TestPlansReplaceAnEntryWithoutTimeout(t *testing.T) {
	provider := Provider()
	provider.SetMeta(noSettingsTestClient{})
	server := providerServer(provider).(*leftOutServer)
	for _, resource := range []string{"routeros_ip_firewall_addr_list", "routeros_firewall_addr_list", "routeros_ipv6_firewall_addr_list"} {
		for _, unrecorded := range []bool{false, true} {
			for _, line := range []cty.Value{cty.NilVal, cty.StringVal("")} {
				p := removalPlan{t: t, server: server, r: provider.ResourcesMap[resource], resource: resource, name: "timeout", line: line, unrecorded: unrecorded}
				if got := p.plan(cty.StringVal("9m58s"), nil); got != "replaces the item" {
					t.Errorf("%s: unrecorded %t, line %#v: the plan %s", resource, unrecorded, line, got)
				}
				if got := p.plan(cty.NullVal(cty.String), nil); got == "replaces the item" {
					t.Errorf("%s: unrecorded %t, line %#v: the plan %s, and the entry had no timeout", resource, unrecorded, line, got)
				}
			}
			p := removalPlan{t: t, server: server, r: provider.ResourcesMap[resource], resource: resource, name: "timeout", line: cty.StringVal("5m"), unrecorded: unrecorded}
			if got := p.plan(cty.StringVal("9m58s"), nil); got == "replaces the item" {
				t.Errorf("%s: unrecorded %t: another timeout: the plan %s", resource, unrecorded, got)
			}
			p.line = cty.UnknownVal(cty.String) // It can turn out to be another timeout.
			if got := p.plan(cty.StringVal("9m58s"), nil); got != "is not known" {
				t.Errorf("%s: unrecorded %t: a timeout that is not known yet: the plan %s", resource, unrecorded, got)
			}
		}
		if got := RemovalOf(provider.ResourcesMap[resource].Schema, "timeout"); got != "replace" {
			t.Errorf("%s: RemovalOf says %q", resource, got)
		}
		if c := clearingOf(provider.ResourcesMap[resource].Schema, "timeout", cty.NullVal(cty.DynamicPseudoType)); c.refused != noWayToClear {
			t.Errorf("%s: %+v clears the timeout", resource, c)
		}
	}
}

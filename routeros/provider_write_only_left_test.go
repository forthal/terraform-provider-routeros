package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// leftCase is a secret that the router keeps without its line, with a resource for it.
type leftCase struct {
	t                    *testing.T
	w                    *writeOnlyServer
	f                    *fakeRouter
	name, field, path    string
	values               map[string]cty.Value
	first, second, plain string
}

// eachLeftSecret runs a test for each of these secrets, with an item that has none of them yet.
func eachLeftSecret(t *testing.T, test func(t *testing.T, c leftCase)) {
	t.Helper()
	server, f := writeOnlyTestServer(t, func(*schema.Provider) map[string][]string { return writeOnlyTable })
	f.version, RouterOSVersion = "7.26", "7.26"
	n := 0
	for _, of := range writeOnlyCases(server) {
		for _, name := range of.secrets {
			if !staysOnRouter(server, of.resource, name) {
				continue
			}
			n++
			t.Run(of.resource+"/"+name, func(t *testing.T) {
				s := Provider().ResourcesMap[of.resource].Schema
				c := leftCase{t: t, f: f, w: newWriteOnlyServer(t, server, f, of.resource), name: name, path: s[MetaResourcePath].Default.(string),
					field: attributeFields(s)[name], first: "First-Secret-1", second: "Second-Secret-2", plain: "the-plain-one"}
				if strings.HasSuffix(c.path, "/wireguard/peers") || name == "private_key" { // Three keys of 32 bytes, with the bits as WireGuard sets them.
					c.first, c.second, c.plain = strings.Repeat("A", 42)+"E=", "CAAA"+strings.Repeat("A", 38)+"E=", "EAAA"+strings.Repeat("A", 38)+"E="
					c.first = "GAAA" + c.first[4:]
				}
				f.refuses, f.down, f.broken, f.menus[c.path] = map[string]string{}, false, nil, nil
				if item, ok := writeOnlySettings[c.path]; ok {
					f.settings[c.path], f.menus[c.path] = true, []MikrotikItem{maps.Clone(item)}
				}
				c.values = of.required(s, c.w.ty)
				delete(c.values, name)
				if strings.HasSuffix(c.path, "/wireguard/peers") {
					c.values["public_key"] = cty.StringVal("the-public-key")
				}
				test(t, c)
			})
		}
	}
	if n != 22 {
		t.Errorf("%d secrets, want 22", n)
	}
}

func (c leftCase) item() MikrotikItem { return c.f.menus[c.path][len(c.f.menus[c.path])-1] }

func (c leftCase) twin(secret string, version int64) {
	c.none()
	c.values[c.name+writeOnlySuffix], c.values[c.name+writeOnlyVersionSuffix] = cty.StringVal(secret), cty.NumberIntVal(version)
}

func (c leftCase) none() {
	for _, suffix := range []string{"", writeOnlySuffix, writeOnlyVersionSuffix} {
		delete(c.values, c.name+suffix)
	}
}

// refuse has the router refuse a value of the secret. The keys of WireGuard end with the sign that fakeRouter cuts off.
func (c leftCase) refuse(secret string) {
	c.f.refuses[strings.TrimSuffix(c.field+"="+secret, "=")] = "refused"
}

// other is a change of another attribute.
func (c leftCase) other(text string) {
	s := Provider().ResourcesMap[c.w.name].Schema
	if s[KeyComment] != nil {
		c.values[KeyComment] = cty.StringVal(text)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(s)) {
		if a := s[name]; a.Type == schema.TypeString && a.Optional && !a.Sensitive && !a.ForceNew && !a.Computed && a.ValidateFunc == nil && a.ValidateDiagFunc == nil &&
			!reMetadataFields.MatchString(name) && c.values[name] == cty.NilVal {
			c.values[name] = cty.StringVal(text)
			return
		}
	}
	c.values[KeyDisabled] = cty.BoolVal(text == "b")
}

func (c leftCase) apply(what string, ignored ...string) {
	c.t.Helper()
	if err := c.w.apply(c.w.config(c.values), ignored...); err != "" {
		c.t.Fatalf("%s: %s", what, err)
	}
}

// has compares the secret of the router, and that of the state, where "" is none. A refresh changes neither, and then there is nothing to plan.
func (c leftCase) has(what, onRouter, inState string, left bool) {
	c.t.Helper()
	for _, refreshed := range []bool{false, true} {
		if refreshed {
			c.w.refresh()
		}
		if got := c.item()[c.field]; got != onRouter {
			c.t.Errorf("%s: the router has %q, want %q", what, got, onRouter)
		}
		got := ""
		if v := c.w.state.GetAttr(c.name); !v.IsNull() {
			got = v.AsString()
		}
		if got != inState {
			c.t.Errorf("%s, refreshed %v: the state has %q, want %q", what, refreshed, got, inState)
		}
		if names, _ := namesIn(c.w.private, writeOnlyLeftBeforeKey); len(names) > 0 {
			c.t.Errorf("%s, refreshed %v: what is only for a plan has %v", what, refreshed, names)
		}
		if names, _ := namesIn(c.w.private, writeOnlyLeftKey); slices.Contains(names, c.name) != left {
			c.t.Errorf("%s, refreshed %v: the record has %v, want the secret %v", what, refreshed, names, left)
		}
	}
	plan := c.w.plan(c.w.config(c.values))
	if len(plan.Diagnostics) > 0 || !c.w.decode(plan.PlannedState).RawEquals(c.w.state) {
		c.t.Errorf("the plan after %s: %s\n%#v\n%#v", what, diagText(plan.Diagnostics), c.w.decode(plan.PlannedState), c.w.state)
	}
}

// Each secret that the router keeps: the lines of its twin go, and the secret comes into no state and no plan, until the
// configuration has the secret itself. Then it is like one that never had a twin.
func TestWriteOnlySecretLeftOnTheRouter(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	eachLeftSecret(t, func(t *testing.T, c leftCase) {
		p := Provider()
		p.SetMeta(c.w.server.provider.Meta())
		older := serverWith(p, nil) // A release without the twins.
		c.w.secrets = []string{c.first, c.second}
		c.twin(c.first, 1)
		c.apply("the create")
		c.has("the create", c.first, "", false)

		// Somebody writes the secret itself instead, with ignore_changes for it and for the version: no plan shows it, and the apply does not send it.
		c.none()
		c.values[c.name] = cty.StringVal(c.plain)
		c.other("first")
		c.apply("the secret itself, ignored next to the version", c.name, c.name+writeOnlyVersionSuffix)
		if got := c.item()[c.field]; got != c.first || c.w.version(c.name) != 1 || !c.w.state.GetAttr(c.name).IsNull() {
			t.Errorf("the secret itself, ignored next to the version: the router has %q, and the state %#v", got, c.w.state)
		}

		c.none()
		var requests []string
		c.f.broken = func(method, path string, item MikrotikItem) bool {
			if _, ok := item[c.field]; ok {
				requests = append(requests, method+" "+path)
			}
			return false
		}
		plan := c.w.plan(c.w.config(c.values))
		if got := diagText(plan.Diagnostics); len(plan.Diagnostics) != 1 || !strings.Contains(got, c.name+" of "+c.w.name+" stays on the router") {
			t.Errorf("the plan without the lines says %q", got)
		}
		c.apply("the removal")
		c.has("the removal", c.first, "", true)
		c.other("b")
		c.apply("a change of something else")
		c.has("a change of something else", c.first, "", true)
		if len(requests) > 0 {
			t.Errorf("the secret was sent: %v", requests)
		}

		// Somebody writes the secret itself, with ignore_changes for it: no plan shows it, and the apply does not send it.
		c.values[c.name] = cty.StringVal(c.plain)
		c.other("ignored")
		c.apply("the secret itself, ignored", c.name)
		delete(c.values, c.name)
		c.has("the secret itself, ignored", c.first, "", true)
		if len(requests) > 0 {
			t.Errorf("the ignored secret was sent: %v", requests)
		}

		// An older release does not know the record. Its refresh has the secret in the state, and the next one of this release has not.
		old := newWriteOnlyServer(t, older.(*leftOutServer), c.f, c.w.name)
		old.ty = Provider().ResourcesMap[c.w.name].CoreConfigSchema().ImpliedType()
		to := func(w, from *writeOnlyServer) {
			known := nullAttributes(w.ty)
			for name := range known {
				if from.ty.HasAttribute(name) {
					known[name] = from.state.GetAttr(name)
				}
			}
			w.state, w.private = cty.ObjectVal(known), from.private
		}
		to(old, c.w)
		old.refresh()
		if got := old.state.GetAttr(c.name); !got.RawEquals(cty.StringVal(c.first)) {
			t.Errorf("the older release reads %#v", got)
		}
		to(c.w, old)
		c.w.refresh()
		c.has("a refresh of an older release", c.first, "", true)

		// Its apply of the secret itself: this release then has that one, and changes nothing.
		before, private := c.w.state, c.w.private
		to(old, c.w)
		c.values[c.name] = cty.StringVal(c.plain)
		if err := old.apply(old.config(c.values)); err != "" {
			t.Fatal(err)
		}
		to(c.w, old)
		c.has("an apply of an older release", c.plain, c.plain, false)
		c.item()[c.field] = c.first
		delete(c.values, c.name)
		c.w.state, c.w.private = before, private

		// The secret itself: from now on the state has it again, and what somebody changes on the router.
		c.values[c.name] = cty.StringVal(c.plain)
		c.apply("the secret itself")
		c.has("the secret itself", c.plain, c.plain, false)
		c.none()
		c.has("without the secret itself", c.plain, c.plain, false) // As it was before the twins.
		c.f.broken = nil

		// And again through the twin, twice, and its lines gone in between.
		for _, version := range []int64{1, 2} {
			c.twin(map[int64]string{1: c.second, 2: c.first}[version], version)
			c.apply("the twin again")
			c.has("the twin again", map[int64]string{1: c.second, 2: c.first}[version], "", false)
			c.none()
			c.apply("the lines gone again")
			c.has("the lines gone again", map[int64]string{1: c.second, 2: c.first}[version], "", true)
		}
	})
}

// The apply that removes the lines fails, or a later one: the state never gets the secret, and the next apply does the rest.
func TestWriteOnlySecretLeftAfterFailure(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	eachLeftSecret(t, func(t *testing.T, c leftCase) {
		c.w.secrets = []string{c.first, c.second}
		c.twin(c.first, 1)
		c.apply("the create")
		fails := func(what string) {
			t.Helper()
			writes := 0
			for _, answered := range []bool{true, false} { // Refused, and then written with the answer lost.
				c.f.broken = func(method, _ string, _ MikrotikItem) bool {
					if method == "GET" {
						return false
					}
					writes++
					c.f.down = answered
					return !answered
				}
				if err := c.w.apply(c.w.config(c.values)); err == "" && answered {
					t.Errorf("%s: no error", what)
				}
				c.f.down, c.f.broken = false, nil
				if v := c.w.state.GetAttr(c.name); !v.IsNull() {
					t.Errorf("%s: the state has the secret", what)
				}
				c.w.refresh()
				if v := c.w.state.GetAttr(c.name); !v.IsNull() {
					t.Errorf("%s: the refreshed state has the secret", what)
				}
			}
			if writes == 0 {
				t.Errorf("%s: nothing was written", what)
			}
		}
		c.none()
		c.other("b")
		fails("the removal")
		c.apply("the removal")
		c.has("the removal", c.first, "", true)
		c.other("c")
		if c.w.decode(c.w.plan(c.w.config(c.values)).PlannedState).RawEquals(c.w.state) {
			t.Error("nothing else to change")
		} else {
			fails("a change of something else")
			c.apply("a change of something else")
			c.has("a change of something else", c.first, "", true)
		}
		c.values[c.name] = cty.StringVal(c.plain)
		c.refuse(c.plain)
		if err := c.w.apply(c.w.config(c.values)); err == "" {
			t.Error("the refused secret: no error")
		}
		clear(c.f.refuses)
		if v := c.w.state.GetAttr(c.name); !v.IsNull() && v.AsString() != c.plain {
			t.Error("the refused secret: the state has the old one")
		}
		c.w.refresh()
		c.apply("the secret itself")
		c.has("the secret itself", c.plain, c.plain, false)
	})
}

// Each of these secrets, with each way to have come to be, each state of its twin, and each way to ignore changes. The router gets
// the new secret only with a version that the plan has shown, and the state never has one of a twin (writeOnlyServer.clean).
func TestWriteOnlySecretLeftIgnored(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	eachLeftSecret(t, func(t *testing.T, of leftCase) {
		secret, twin, version := of.name, of.name+writeOnlySuffix, of.name+writeOnlyVersionSuffix
		every := slices.Sorted(maps.Keys(of.w.ty.AttributeTypes()))
		ignored := map[string][]string{"nothing": nil, "the version": {version}, "the twin": {twin}, "both": {twin, version},
			"the secret": {secret}, "the secret and the twin": {secret, twin}, "the secret and the version": {secret, version}, "all": every}
		if of.w.ty.HasAttribute(KeyName) {
			ignored["the name"] = []string{KeyName}
		}
		for _, item := range []string{"with the secret", "of the router", "imported", "left"} {
			for _, before := range []int64{-1, 1, writeOnlyUnsure} {
				if item == "left" && before != -1 {
					continue
				}
				for what, ignore := range ignored {
					t.Run(fmt.Sprintf("%s/%d/%s", item, before, what), func(t *testing.T) {
						c := of
						c.t, c.values = t, maps.Clone(of.values)
						c.w = newWriteOnlyServer(t, of.w.server, c.f, of.w.name)
						c.w.secrets = []string{c.first, c.second}
						c.f.menus[c.path] = nil
						if item, ok := writeOnlySettings[c.path]; ok {
							c.f.menus[c.path] = []MikrotikItem{maps.Clone(item)}
						}
						had := c.plain
						switch item {
						case "with the secret":
							c.values[secret] = cty.StringVal(had)
							c.apply("the create")
						case "left":
							had = c.first
							c.twin(c.first, 1)
							c.apply("the create")
							c.none()
							c.apply("the removal")
						default:
							c.apply("the create")
							c.item()[c.field] = had // The router has made one.
							if item == "imported" {
								c.w.state, c.w.private = withValues(cty.ObjectVal(nullAttributes(c.w.ty)), map[string]cty.Value{"id": c.w.state.GetAttr("id")}), nil
							}
							c.w.refresh()
							if got := c.w.state.GetAttr(secret); !got.RawEquals(cty.StringVal(had)) {
								t.Fatalf("the state has %#v of the secret of the router", got)
							}
						}
						inState := c.w.state.GetAttr(secret)
						if before >= 0 {
							inState = cty.NullVal(cty.String)
							c.twin(c.first, 1)
							if before == writeOnlyUnsure {
								c.refuse(c.first)
							}
							if err := c.w.apply(c.w.config(c.values)); (err != "") != (before == writeOnlyUnsure) {
								t.Fatal(err)
							}
							clear(c.f.refuses)
							if before != writeOnlyUnsure {
								had = c.first
							}
						}

						c.twin(c.second, 2)
						c.other("z")
						err := c.w.apply(c.w.config(c.values), ignore...)
						noVersion, noTwin := slices.Contains(ignore, version), slices.Contains(ignore, twin)
						onRouter, now := had, before
						switch {
						case noVersion && !noTwin && before < 0:
							if !strings.Contains(err, "ignore_changes has "+version) {
								t.Errorf("the plan says %q", err)
							}
							err = ""
						case !noVersion:
							onRouter, now, inState = c.second, 2, cty.NullVal(cty.String)
						}
						if err != "" {
							t.Fatal(err)
						}
						for _, refreshed := range []bool{false, true} {
							if refreshed {
								c.w.refresh()
							}
							if got := c.item()[c.field]; got != onRouter {
								t.Errorf("the router has %q, want %q", got, onRouter)
							}
							if got := c.w.state.GetAttr(secret); !got.RawEquals(inState) || c.w.version(secret) != now {
								t.Errorf("refreshed %v: the state has %#v and version %d, want %#v and %d", refreshed, got, c.w.version(secret), inState, now)
							}
						}
					})
				}
			}
		}
	})
}

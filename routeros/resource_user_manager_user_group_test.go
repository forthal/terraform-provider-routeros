package routeros

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const testUserManagerUserGroup = "routeros_user_manager_user_group.test"

func testAccUserManagerUserGroupConfig(attrs string) string {
	return providerConfig + `
resource "routeros_user_manager_user_group" "test" {
  name = "t035"
  ` + attrs + `
}
`
}

// testAccUserManagerUserGroup runs the steps over both transports. Each step
// also checks that the next plan is empty.
func testAccUserManagerUserGroup(t *testing.T, min string, steps func(newer bool) []resource.TestStep) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			if !testCheckMinVersion(t, min) {
				t.Skip("needs RouterOS " + min)
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/user-manager/user/group", "routeros_user_manager_user_group"),
				Steps:                    steps(testCheckMinVersion(t, "7.26")),
			})
		})
	}
}

func testCheckUserGroup(field1, value1, field2, value2 string) resource.TestCheckFunc {
	const path = "/user-manager/user/group"
	return resource.ComposeTestCheckFunc(
		testCheckRouterItemAttr(testUserManagerUserGroup, path, field1, value1),
		testCheckRouterItemAttr(testUserManagerUserGroup, path, field2, value2))
}

// The old attributes, on every release.
func TestAccUserManagerUserGroupTest_innerOuterAuths(t *testing.T) {
	testAccUserManagerUserGroup(t, "7.0", func(newer bool) []resource.TestStep {
		step := func(config, inner, outer, allowed, offered string) resource.TestStep {
			check := testCheckUserGroup("inner-auths", inner, "outer-auths", outer)
			if newer {
				check = testCheckUserGroup("allowed-auth-methods", allowed, "offered-eap-methods", offered)
			}
			return resource.TestStep{Config: testAccUserManagerUserGroupConfig(config), Check: check}
		}
		imported := resource.TestStep{ResourceName: testUserManagerUserGroup, ImportState: true, ImportStateVerify: true}
		if newer {
			imported.ImportStateVerifyIgnore = []string{"inner_auths", "outer_auths"}
		}
		return []resource.TestStep{
			step(`inner_auths = ["ttls-pap", "peap-mschap2"]
  outer_auths = ["pap", "eap-ttls", "eap-peap", "eap-tls", "eap-mschap2"]`,
				"ttls-pap,peap-mschap2", "pap,eap-tls,eap-ttls,eap-peap,eap-mschap2",
				"pap,eap-tls,eap-mschap2,eap-ttls-pap,eap-peap-mschap2", "tls,ttls,peap,mschap2"),
			imported,
			step(`inner_auths = ["ttls-chap"]
  outer_auths = ["eap-ttls"]`, "ttls-chap", "eap-ttls", "eap-ttls-chap", "ttls"),
			// Left out, they are cleared (ADR-0003, rule 8).
			step(`outer_auths = ["pap"]`, "", "pap", "pap", ""),
			step(`inner_auths = ["ttls-chap"]`, "ttls-chap", "", "eap-ttls-chap", ""),
			step(``, "", "", "", ""),
			step(`inner_auths = ["ttls-pap"]
  outer_auths = ["pap", "eap-tls"]`, "ttls-pap", "pap,eap-tls", "pap,eap-tls,eap-ttls-pap", "tls"),
			step(`inner_auths = []
  outer_auths = []`, "", "", "", ""),
		}
	})
}

// From the old attributes to the new ones and back.
func TestAccUserManagerUserGroupTest_moveToAuthMethods(t *testing.T) {
	testAccUserManagerUserGroup(t, "7.26", func(bool) []resource.TestStep {
		step := func(config, allowed, offered string, plan plancheck.PlanCheck) resource.TestStep {
			return resource.TestStep{Config: testAccUserManagerUserGroupConfig(config),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plan}},
				Check:            testCheckUserGroup("allowed-auth-methods", allowed, "offered-eap-methods", offered)}
		}
		const old = `inner_auths = ["ttls-pap"]
  outer_auths = ["pap", "eap-ttls"]`
		update := plancheck.ExpectResourceAction(testUserManagerUserGroup, plancheck.ResourceActionUpdate)
		return []resource.TestStep{
			step(old, "pap,eap-ttls-pap", "ttls", plancheck.ExpectNonEmptyPlan()),
			step(`allowed_auth_methods = ["pap", "eap-ttls-pap"]
  offered_eap_methods  = ["ttls"]`, "pap,eap-ttls-pap", "ttls", plancheck.ExpectEmptyPlan()),
			step(`allowed_auth_methods = ["pap", "eap-tls"]
  offered_eap_methods  = []`, "pap,eap-tls", "", update),
			// The old attribute has no word for eap-tls that is not offered, so this is a change.
			step(`outer_auths = ["pap"]`, "pap", "", update),
			// With ignore_changes such a value is planned, and is not sent.
			step(`allowed_auth_methods = ["pap", "eap-tls"]
  offered_eap_methods  = []`, "pap,eap-tls", "", update),
			step(`outer_auths = ["pap"]
  comment     = "t035"
  lifecycle {
    ignore_changes = [outer_auths]
  }`, "pap,eap-tls", "", update),
			// Measured on 7.26rc4: a write of one old field makes both new ones again from the old forms, so eap-tls,
			// which has none here, goes.
			step(`inner_auths = ["ttls-chap"]
  outer_auths = ["pap"]
  comment     = "t035"
  lifecycle {
    ignore_changes = [outer_auths]
  }`, "pap,eap-ttls-chap", "", update),
			step(`allowed_auth_methods = ["pap"]
  offered_eap_methods  = ["tls"]`, "pap", "tls", update),
			step(`outer_auths = ["pap"]`, "pap", "", update),
			step(old, "pap,eap-ttls-pap", "ttls", update),
			// Without either kind both are cleared, also of methods without an old form.
			step(`allowed_auth_methods = ["pap", "eap-tls"]
  offered_eap_methods  = ["mschap2"]`, "pap,eap-tls", "mschap2", update),
			step(``, "", "", update),
			// Not the last step: the destroy runs with the configuration of that one.
			{
				Config: testAccUserManagerUserGroupConfig(`outer_auths = ["pap"]
  allowed_auth_methods = ["pap"]`),
				ExpectError: regexp.MustCompile(`conflicts with outer_auths`),
			},
			step(`allowed_auth_methods = ["eap-tls"]
  offered_eap_methods  = ["tls"]`, "eap-tls", "tls", update),
		}
	})
}

func TestAccUserManagerUserGroupTest_authMethods(t *testing.T) {
	testAccUserManagerUserGroup(t, "7.26", func(bool) []resource.TestStep {
		step := func(config, allowed, offered string) resource.TestStep {
			return resource.TestStep{Config: testAccUserManagerUserGroupConfig(config),
				Check: testCheckUserGroup("allowed-auth-methods", allowed, "offered-eap-methods", offered)}
		}
		return []resource.TestStep{
			step(`allowed_auth_methods = ["pap", "eap-ttls-pap"]
  offered_eap_methods  = ["ttls"]`, "pap,eap-ttls-pap", "ttls"),
			{
				ResourceName:            testUserManagerUserGroup,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"inner_auths", "outer_auths"},
			},
			step(`allowed_auth_methods = ["eap-tls"]
  offered_eap_methods  = ["tls"]`, "eap-tls", "tls"),
			// One left out stays, and without both the group is cleared (ADR-0003, rule 8).
			step(`allowed_auth_methods = ["pap"]`, "pap", "tls"),
			step(`offered_eap_methods = ["peap"]`, "pap", "peap"),
			step(`comment = "t035"`, "", ""),
			step(`allowed_auth_methods = ["pap"]
  offered_eap_methods  = ["tls"]`, "pap", "tls"),
			step(`allowed_auth_methods = []
  offered_eap_methods  = []`, "", ""),
		}
	})
}

// userGroupRouter is a router with one group. From 7.26 on it converts the old
// fields as measured on 7.26rc4: it makes the new ones again from both old
// forms, also when only one is written, so a method without an old form goes.
// Next to a new field the old ones are dropped.
type userGroupRouter struct {
	queueTypeTestClient
	newer bool
}

var userGroupOuter = map[string][2]string{ // allowed, offered
	"pap": {"pap"}, "chap": {"chap"}, "mschap1": {"mschap1"}, "mschap2": {"mschap2"},
	"eap-tls": {"eap-tls", "tls"}, "eap-mschap2": {"eap-mschap2", "mschap2"}, "eap-ttls": {"", "ttls"}, "eap-peap": {"", "peap"},
}

// userGroupAllowed is the order in which RouterOS reports them.
var userGroupAllowed = []string{"pap", "chap", "mschap1", "mschap2", "eap-tls", "eap-mschap2", "eap-ttls-pap", "eap-ttls-chap",
	"eap-ttls-mschap1", "eap-ttls-mschap2", "eap-peap-mschap2"}

func (r *userGroupRouter) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudUpdate || method == crudCreate {
		r.set(item)
	}
	return r.queueTypeTestClient.SendRequest(method, url, item, result)
}

func (r *userGroupRouter) set(item MikrotikItem) {
	const allowed, offered = "allowed-auth-methods", "offered-eap-methods"
	words := func(s string) []string { return strings.FieldsFunc(s, func(r rune) bool { return r == ',' }) }
	set := maps.Clone(item)
	_, a := set[allowed]
	_, o := set[offered]
	inner, i := set["inner-auths"]
	outer, u := set["outer-auths"]
	if r.newer {
		delete(set, "inner-auths")
		delete(set, "outer-auths")
	}
	if r.newer && !a && !o && (i || u) {
		methods, offers := words(r.item[allowed]), words(r.item[offered])
		if !i { // the old form of what the router has
			for _, method := range methods {
				if strings.HasPrefix(method, "eap-ttls-") || strings.HasPrefix(method, "eap-peap-") {
					inner += "," + strings.TrimPrefix(method, "eap-")
				}
			}
		}
		if !u {
			for word, to := range userGroupOuter {
				if (to[0] == "" || slices.Contains(methods, to[0])) && (to[1] == "" || slices.Contains(offers, to[1])) {
					outer += "," + word
				}
			}
		}
		methods, offers = nil, nil
		for _, word := range words(inner) {
			methods = append(methods, "eap-"+word)
		}
		for _, word := range words(outer) {
			to := userGroupOuter[word]
			methods, offers = append(methods, words(to[0])...), append(offers, words(to[1])...)
		}
		order := func(all []string) func(a, b string) int {
			return func(a, b string) int { return slices.Index(all, a) - slices.Index(all, b) }
		}
		slices.SortFunc(methods, order(userGroupAllowed))
		slices.SortFunc(offers, order([]string{"tls", "ttls", "peap", "mschap2"}))
		r.item[allowed], r.item[offered] = strings.Join(methods, ","), strings.Join(offers, ",")
	}
	maps.Copy(r.item, set)
}

// userGroupRun is a configuration under Terraform: its state and the provider.
type userGroupRun struct {
	t      *testing.T
	router *userGroupRouter
	server tfprotov5.ProviderServer
	ty     cty.Type
	state  cty.Value
	ignore []string // ignore_changes
}

const userGroupName = "routeros_user_manager_user_group"

func newUserGroupRun(t *testing.T, version string, item MikrotikItem) *userGroupRun {
	staticTestSetVersion(t)
	RouterOSVersion = version
	r := &userGroupRouter{newer: version == "7.26", queueTypeTestClient: queueTypeTestClient{item: item}}
	provider := Provider()
	provider.SetMeta(r)
	ty := provider.ResourcesMap[userGroupName].CoreConfigSchema().ImpliedType()
	return &userGroupRun{t: t, router: r, server: schema.NewGRPCProviderServer(provider), ty: ty, state: cty.NullVal(ty)}
}

func (r *userGroupRun) encode(v cty.Value) *tfprotov5.DynamicValue {
	r.t.Helper()
	b, err := msgpack.Marshal(v, r.ty)
	if err != nil {
		r.t.Fatal(err)
	}
	return &tfprotov5.DynamicValue{MsgPack: b}
}

func (r *userGroupRun) decode(v *tfprotov5.DynamicValue, err error, diags []*tfprotov5.Diagnostic) cty.Value {
	r.t.Helper()
	if err != nil || len(diags) > 0 {
		r.t.Fatal(err, diags)
	}
	res, err := msgpack.Unmarshal(v.MsgPack, r.ty)
	if err != nil {
		r.t.Fatal(err)
	}
	return res
}

func (r *userGroupRun) config(config map[string][]string) cty.Value {
	attrs := nullAttributes(r.ty)
	attrs["name"] = cty.StringVal("g")
	for name, words := range config {
		if name == "comment" {
			attrs[name] = cty.StringVal(words[0])
			continue
		}
		attrs[name] = cty.SetValEmpty(cty.String)
		if len(words) > 0 {
			var values []cty.Value
			for _, word := range words {
				values = append(values, cty.StringVal(word))
			}
			attrs[name] = cty.SetVal(values)
		}
	}
	return cty.ObjectVal(attrs)
}

func (r *userGroupRun) refresh() {
	r.t.Helper()
	res, err := r.server.ReadResource(r.t.Context(), &tfprotov5.ReadResourceRequest{TypeName: userGroupName, CurrentState: r.encode(r.state)})
	if err != nil {
		r.t.Fatal(err)
	}
	r.state = r.decode(res.NewState, nil, res.Diagnostics)
}

// apply refreshes, plans and applies. It returns what was sent, nil for an
// empty plan. As Terraform does, it puts the state of the attributes in ignore
// into the configuration of the plan, but not into the one of the apply.
func (r *userGroupRun) apply(words map[string][]string) MikrotikItem {
	r.t.Helper()
	if !r.state.IsNull() {
		r.refresh()
	}
	return r.plan(words)
}

// plan is apply without the refresh.
func (r *userGroupRun) plan(words map[string][]string) MikrotikItem {
	r.t.Helper()
	config := r.config(words)
	proposed := config.AsValueMap()
	if !r.state.IsNull() {
		for _, name := range []string{"id", "default", "default_name"} {
			proposed[name] = r.state.GetAttr(name)
		}
	}
	planned := config.AsValueMap()
	for _, name := range r.ignore {
		planned[name], proposed[name] = r.state.GetAttr(name), r.state.GetAttr(name)
	}
	plan, err := r.server.PlanResourceChange(r.t.Context(), &tfprotov5.PlanResourceChangeRequest{TypeName: userGroupName,
		PriorState: r.encode(r.state), ProposedNewState: r.encode(cty.ObjectVal(proposed)), Config: r.encode(cty.ObjectVal(planned))})
	if err != nil {
		r.t.Fatal(err)
	}
	if r.decode(plan.PlannedState, nil, plan.Diagnostics).RawEquals(r.state) {
		return nil
	}
	r.router.sent = nil
	res, err := r.server.ApplyResourceChange(r.t.Context(), &tfprotov5.ApplyResourceChangeRequest{TypeName: userGroupName,
		PriorState: r.encode(r.state), PlannedState: plan.PlannedState, Config: r.encode(config), PlannedPrivate: plan.PlannedPrivate})
	if err != nil {
		r.t.Fatal(err)
	}
	r.state = r.decode(res.NewState, nil, res.Diagnostics)
	return r.router.sent
}

func (r *userGroupRun) wantRouter(allowed, offered string) {
	r.t.Helper()
	if a, o := r.router.item["allowed-auth-methods"], r.router.item["offered-eap-methods"]; a != allowed || o != offered {
		r.t.Errorf("the router has %q and %q, want %q and %q", a, o, allowed, offered)
	}
}

func (r *userGroupRun) wantEmptyPlan(words map[string][]string) {
	r.t.Helper()
	if sent := r.apply(words); sent != nil {
		r.t.Errorf("the next plan is not empty: sent %v, state %#v", sent, r.state)
	}
}

func newUserGroupItem() MikrotikItem {
	return MikrotikItem{".id": "*1", "name": "g", "allowed-auth-methods": "", "offered-eap-methods": ""}
}

// What 7.26rc4 makes of the old fields, and that the next plan is empty.
func TestUserManagerUserGroupOldAuths(t *testing.T) {
	for _, c := range []struct {
		inner, outer     []string
		allowed, offered string
	}{
		{nil, nil, "", ""},
		{[]string{}, []string{}, "", ""},
		{[]string{"ttls-pap"}, []string{"eap-ttls"}, "eap-ttls-pap", "ttls"},
		{nil, []string{"pap", "chap"}, "pap,chap", ""},
		{nil, []string{"eap-tls", "eap-mschap2"}, "eap-tls,eap-mschap2", "tls,mschap2"},
		{nil, []string{"eap-ttls"}, "", "ttls"},
		{[]string{"ttls-chap"}, nil, "eap-ttls-chap", ""},
		{[]string{"peap-mschap2"}, []string{"eap-peap"}, "eap-peap-mschap2", "peap"},
		{[]string{"ttls-pap", "ttls-chap", "ttls-mschap1", "ttls-mschap2", "peap-mschap2"},
			[]string{"pap", "chap", "mschap1", "mschap2", "eap-tls", "eap-ttls", "eap-peap", "eap-mschap2"},
			strings.Join(userGroupAllowed, ","),
			"tls,ttls,peap,mschap2"},
	} {
		t.Run(fmt.Sprint(c.inner, c.outer), func(t *testing.T) {
			r := newUserGroupRun(t, "7.26", newUserGroupItem())
			config := map[string][]string{}
			if c.inner != nil {
				config["inner_auths"] = c.inner
			}
			if c.outer != nil {
				config["outer_auths"] = c.outer
			}
			r.apply(config)
			r.wantRouter(c.allowed, c.offered)
			r.wantEmptyPlan(config)

			// A value that was changed on the router is a change.
			for _, field := range []string{"allowed-auth-methods", "offered-eap-methods"} {
				before := r.router.item[field]
				for _, word := range []string{"tls", "eap-tls", "mschap2", "eap-mschap2", "eap-new", "new", "pap", "ttls", "peap"} {
					if strings.Contains(field, "allowed") != (word == "eap-tls" || word == "eap-mschap2" || word == "eap-new" || word == "pap") ||
						c.outer == nil {
						continue
					}
					words := strings.FieldsFunc(before, func(r rune) bool { return r == ',' })
					if i := slices.Index(words, word); i >= 0 {
						words = slices.Delete(words, i, i+1)
					} else {
						words = append(words, word)
					}
					r.router.item[field] = strings.Join(words, ",")
					if r.apply(config) == nil {
						t.Errorf("%s = %q shows no change", field, r.router.item[field])
					}
					r.router.item[field] = before
				}
			}
		})
	}
}

// From the old attributes to the new ones: with the same methods there is
// nothing to do, with others the old fields are not sent.
func TestUserManagerUserGroupMoveToNewAuths(t *testing.T) {
	old := map[string][]string{"inner_auths": {"ttls-pap"}, "outer_auths": {"pap", "eap-ttls"}}
	same := map[string][]string{"allowed_auth_methods": {"pap", "eap-ttls-pap"}, "offered_eap_methods": {"ttls"}}
	other := map[string][]string{"allowed_auth_methods": {"eap-tls"}, "offered_eap_methods": {"tls"}}
	for _, from := range []string{"7.25.3", "7.26"} {
		for _, c := range []struct {
			name   string
			config map[string][]string
			sent   MikrotikItem
		}{
			{"old", old, nil},
			{"same", same, nil},
			{"other", other, MikrotikItem{"name": "g", "allowed-auth-methods": "eap-tls", "offered-eap-methods": "tls"}},
			{"one", map[string][]string{"offered_eap_methods": {"tls"}}, MikrotikItem{"name": "g", "offered-eap-methods": "tls"}},
			{"none", nil, MikrotikItem{"name": "g", "inner-auths": "", "outer-auths": ""}},
			{"comment", map[string][]string{"comment": {"c"}}, MikrotikItem{"name": "g", "comment": "c", "inner-auths": "", "outer-auths": ""}},
			{"inner removed", map[string][]string{"outer_auths": {"pap", "eap-ttls"}},
				MikrotikItem{"name": "g", "inner-auths": "", "outer-auths": "pap,eap-ttls"}},
			{"outer removed", map[string][]string{"inner_auths": {"ttls-pap"}},
				MikrotikItem{"name": "g", "inner-auths": "ttls-pap", "outer-auths": ""}},
		} {
			t.Run(from+" "+c.name, func(t *testing.T) {
				item := newUserGroupItem()
				if from != "7.26" {
					item = MikrotikItem{".id": "*1", "name": "g", "inner-auths": "", "outer-auths": ""}
				}
				r := newUserGroupRun(t, from, item)
				r.apply(old)
				if from != "7.26" { // the upgrade
					RouterOSVersion, r.router.newer = "7.26", true
					r.router.item = MikrotikItem{".id": "*1", "name": "g", "allowed-auth-methods": "pap,eap-ttls-pap", "offered-eap-methods": "ttls"}
				}
				if sent := r.apply(c.config); !maps.Equal(sent, c.sent) {
					t.Errorf("sent %v, want %v", sent, c.sent)
				}
				r.wantEmptyPlan(c.config)
			})
		}
	}

	// And back.
	r := newUserGroupRun(t, "7.26", newUserGroupItem())
	r.apply(other)
	r.wantEmptyPlan(other)
	r.apply(old)
	r.wantRouter("pap,eap-ttls-pap", "ttls")
	r.wantEmptyPlan(old)
}

// The same with a routeros_version that is older than the router.
func TestUserManagerUserGroupMoveWithOlderVersion(t *testing.T) {
	for _, config := range []map[string][]string{
		{"allowed_auth_methods": {"pap", "eap-ttls-pap"}},
		{"offered_eap_methods": {"ttls"}},
	} {
		r := newUserGroupRun(t, "7.26", newUserGroupItem())
		r.apply(map[string][]string{"inner_auths": {"ttls-pap"}, "outer_auths": {"pap", "eap-ttls"}})
		RouterOSVersion = "7.25"
		r.wantEmptyPlan(config)
		config["comment"] = []string{"c"}
		if sent := r.apply(config); sent["comment"] != "c" {
			t.Errorf("%v: sent %v", config, sent)
		}
		for _, field := range []string{"inner-auths", "outer-auths"} {
			if v, ok := r.router.sent[field]; ok {
				t.Errorf("%v: %s = %q was sent", config, field, v)
			}
		}
		r.wantRouter("pap,eap-ttls-pap", "ttls")
	}
}

// With ignore_changes the plan has the value of the state, which can have a
// note that RouterOS does not know. It is not sent. The method stays, until
// RouterOS drops it at a write of inner-auths.
func TestUserManagerUserGroupIgnoredAuths(t *testing.T) {
	item := newUserGroupItem()
	item["allowed-auth-methods"] = "pap,eap-tls"
	for _, c := range []struct {
		name    string
		config  map[string][]string
		sent    MikrotikItem
		allowed string
	}{
		{"comment", map[string][]string{"outer_auths": {"pap"}, "comment": {"c"}}, MikrotikItem{"name": "g", "comment": "c"}, "pap,eap-tls"},
		{"inner_auths", map[string][]string{"outer_auths": {"pap"}, "inner_auths": {"ttls-chap"}},
			MikrotikItem{"name": "g", "inner-auths": "ttls-chap"}, "pap,eap-ttls-chap"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newUserGroupRun(t, "7.26", newUserGroupItem())
			r.apply(map[string][]string{"outer_auths": {"pap"}})
			r.router.item["allowed-auth-methods"] = item["allowed-auth-methods"]
			r.ignore = []string{"outer_auths"}
			if sent := r.apply(c.config); !maps.Equal(sent, c.sent) {
				t.Errorf("sent %v, want %v", sent, c.sent)
			}
			r.wantRouter(c.allowed, "")
			r.wantEmptyPlan(c.config)
		})
	}
}

// Before 7.26 the old attributes are as they were: one that is removed is
// cleared.
func TestUserManagerUserGroupOldAuthsBefore726(t *testing.T) {
	r := newUserGroupRun(t, "7.25.3", MikrotikItem{".id": "*1", "name": "g", "inner-auths": "", "outer-auths": ""})
	config := map[string][]string{"inner_auths": {"ttls-pap"}, "outer_auths": {"pap"}}
	r.apply(config)
	r.wantEmptyPlan(config)
	config = map[string][]string{"outer_auths": {"pap"}}
	if sent := r.apply(config); !maps.Equal(sent, MikrotikItem{"name": "g", "inner-auths": "", "outer-auths": "pap"}) {
		t.Errorf("sent %v", sent)
	}
	r.wantEmptyPlan(config)
}

// One new attribute that is left out stays, without both the group is cleared,
// also of a method that was added on the router.
func TestUserManagerUserGroupNewAuthsLeftOut(t *testing.T) {
	r := newUserGroupRun(t, "7.26", newUserGroupItem())
	r.apply(map[string][]string{"allowed_auth_methods": {"pap"}, "offered_eap_methods": {"tls"}})
	r.wantEmptyPlan(map[string][]string{"allowed_auth_methods": {"pap"}})
	r.wantEmptyPlan(map[string][]string{"offered_eap_methods": {"tls"}})
	if sent := r.apply(nil); !maps.Equal(sent, MikrotikItem{"name": "g", "outer-auths": ""}) {
		t.Errorf("sent %v", sent)
	}
	r.wantRouter("", "")
	r.wantEmptyPlan(nil)

	r.router.item["allowed-auth-methods"], r.router.item["offered-eap-methods"] = "pap,eap-tls", "mschap2"
	if sent := r.apply(nil); !maps.Equal(sent, MikrotikItem{"name": "g", "outer-auths": ""}) {
		t.Errorf("sent %v", sent)
	}
	r.wantRouter("", "")
	r.wantEmptyPlan(nil)

	// With inner_auths alone, a method of outer_auths goes, too.
	config := map[string][]string{"inner_auths": {"ttls-pap"}}
	r.apply(config)
	r.router.item["allowed-auth-methods"] = "pap,eap-ttls-pap"
	if sent := r.apply(config); !maps.Equal(sent, MikrotikItem{"name": "g", "inner-auths": "ttls-pap", "outer-auths": ""}) {
		t.Errorf("sent %v", sent)
	}
	r.wantRouter("eap-ttls-pap", "")

	config = map[string][]string{"outer_auths": {"chap"}}
	r.apply(config)
	r.router.item["allowed-auth-methods"] = "chap,eap-ttls-pap"
	if sent := r.apply(config); !maps.Equal(sent, MikrotikItem{"name": "g", "inner-auths": "", "outer-auths": "chap"}) {
		t.Errorf("sent %v", sent)
	}
	r.wantRouter("chap", "")
	r.wantEmptyPlan(config)
}

// An import has the new attributes only, so that a generated configuration is
// valid. After an import block the first plan does not see that left out or
// empty old ones clear something, the second one does. After terraform import
// the first plan is already that one, as it has a refresh of its own.
func TestUserManagerUserGroupImport(t *testing.T) {
	for _, c := range []struct {
		name   string
		config map[string][]string
		runs   []MikrotikItem
	}{
		{"new", map[string][]string{"allowed_auth_methods": {"pap"}, "offered_eap_methods": {"tls"}}, []MikrotikItem{nil, nil}},
		{"empty", map[string][]string{"inner_auths": {}, "outer_auths": {}}, []MikrotikItem{nil, {"name": "g", "inner-auths": "", "outer-auths": ""}, nil}},
		{"none", nil, []MikrotikItem{nil, {"name": "g", "outer-auths": ""}, nil}},
	} {
		t.Run(c.name, func(t *testing.T) {
			item := newUserGroupItem()
			item["allowed-auth-methods"], item["offered-eap-methods"] = "pap", "tls"
			r := newUserGroupRun(t, "7.26", item)
			imported := nullAttributes(r.ty)
			imported["id"] = cty.StringVal("*1")
			r.state = cty.ObjectVal(imported)
			r.refresh()
			if !r.state.GetAttr("inner_auths").IsNull() || !r.state.GetAttr("outer_auths").IsNull() ||
				r.state.GetAttr("allowed_auth_methods").LengthInt() != 1 {
				t.Errorf("imported %#v", r.state)
			}
			for i, want := range c.runs {
				if i == 0 { // the plan of the import has its own refresh
					if sent := r.plan(c.config); sent != nil {
						t.Errorf("the plan of the import: sent %v", sent)
					}
					continue
				}
				if sent := r.apply(c.config); !maps.Equal(sent, want) {
					t.Errorf("run %d: sent %v, want %v", i+1, sent, want)
				}
			}
		})
	}
}

func TestUserManagerUserGroupRefusedPlans(t *testing.T) {
	r := newUserGroupRun(t, "7.26", newUserGroupItem())
	for _, old := range []string{"inner_auths", "outer_auths"} {
		for _, name := range []string{"allowed_auth_methods", "offered_eap_methods"} {
			for _, words := range [][]string{{}, {map[string]string{"inner_auths": "ttls-pap", "outer_auths": "pap"}[old]}} {
				config := r.config(map[string][]string{old: words, name: {map[string]string{
					"allowed_auth_methods": "pap", "offered_eap_methods": "tls"}[name]}})
				res, err := r.server.ValidateResourceTypeConfig(t.Context(),
					&tfprotov5.ValidateResourceTypeConfigRequest{TypeName: userGroupName, Config: r.encode(config)})
				if err != nil {
					t.Fatal(err)
				}
				text := ""
				for _, d := range res.Diagnostics {
					text += d.Summary + " " + d.Detail
				}
				if !strings.Contains(text, old) || !strings.Contains(text, name) {
					t.Errorf("%s = %v with %s: %q", old, words, name, text)
				}
			}
		}
	}

	RouterOSVersion = "7.25.3"
	plan := testPlanValues(t, userGroupName, nil, map[string]string{"name": "g", "allowed_auth_methods": "pap"}, r.router)
	if len(plan.Diagnostics) != 1 || !strings.Contains(plan.Diagnostics[0].Summary+plan.Diagnostics[0].Detail, "7.26") {
		t.Errorf("plan on 7.25.3: %v", plan.Diagnostics)
	}
}

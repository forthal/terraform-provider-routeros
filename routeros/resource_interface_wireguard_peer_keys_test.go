package routeros

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	terraformsdk "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	wireguardZeroKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	otherKey         = "gLP306E2BCZBeyZ0ILrS5Ubdg4VjkFYiWkg7HpKYM10="
)

func TestWireguardKeyKept(t *testing.T) {
	for _, tt := range []struct {
		old, new string
		want     bool
	}{
		{testKey256, "auto", true},
		{"auto", "auto", true}, // the key is hidden
		{"", "auto", false},
		{wireguardZeroKey, "auto", false},
		{"none", "auto", false},
		{"", "none", true},
		{"none", "", true},
		{wireguardZeroKey, "none", true},
		{testKey256, "none", false},
		{testKey256, "", false},
		{"auto", "none", false},
		{"auto", testKey256, false},
		{hiddenSecret, "auto", false}, // the plan shows that auto takes a key nobody has seen
		{hiddenSecret, "none", false},
		{"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEA=", "auto", false},
		{"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEA=", wireguardZeroKey, true},
		{testKey256, testKey256, true},
		{"", testKey256, false},
	} {
		if got := wireguardKeyKept("", tt.old, tt.new, nil); got != tt.want {
			t.Errorf("state %q, configuration %q: kept %v, want %v", tt.old, tt.new, got, tt.want)
		}
	}
}

// What the plan says of the keys, and what an apply sends of them, saves in the
// state and warns about.
func TestWireguardPeerKeysSent(t *testing.T) {
	const (
		public, other = "QxC+CTcrDdU5+ny0+2ChUH3NegTrwoVCv53TllI5T0I=", "yGXQ7Y0p9ny/nrfx4z8dQ7S0mUHkV79+oF5yCkuGSQ4="
		zero2         = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEA="
		unknown       = "?" // the plan does not know the value of the configuration yet
	)
	staticTestSetVersion(t)
	type attrs = map[string]string
	hidden := MikrotikItem{"private-key": hiddenSecret, "preshared-key": hiddenSecret, "public-key": other}
	for name, tt := range map[string]struct {
		state, config attrs // nil state: a new peer
		reply         MikrotikItem
		want          MikrotikItem // nil: the plan only
		unknown       string       // what the plan does not know yet
		after         attrs        // in the state after the apply
		warn          string
		warnings      int // 0: one for each key
		err           string
	}{
		"new, auto": {config: attrs{"private_key": "auto", "preshared_key": "auto"},
			reply: MikrotikItem{"private-key": testKey256, "preshared-key": otherKey, "public-key": public},
			want:  MikrotikItem{"private-key": "auto", "preshared-key": "auto"}, unknown: "private_key preshared_key public_key",
			after: attrs{"private_key": testKey256, "preshared_key": otherKey, "public_key": public}},
		"new, auto, hidden": {config: attrs{"private_key": "auto", "preshared_key": "auto"}, reply: hidden,
			want: MikrotikItem{"private-key": "auto", "preshared-key": "auto"}, unknown: "private_key preshared_key public_key",
			after: attrs{"private_key": "auto", "preshared_key": "auto"}, warn: "RouterOS generated"},
		"new, a key, hidden": {config: attrs{"private_key": testKey256}, reply: hidden,
			want: MikrotikItem{"private-key": testKey256}, unknown: "preshared_key public_key",
			after: attrs{"private_key": testKey256, "preshared_key": ""}},
		"new, none": {config: attrs{"private_key": "none", "preshared_key": "none", "public_key": public}, reply: hidden,
			want: MikrotikItem{"private-key": "", "preshared-key": "", "public-key": public}, unknown: "private_key preshared_key",
			after: attrs{"private_key": "", "preshared_key": ""}},
		"new, not known":    {config: attrs{"private_key": unknown}, unknown: "private_key preshared_key public_key"},
		"new, auto and pub": {config: attrs{"private_key": "auto", "public_key": public}, err: "remove public_key"},

		"comment": {state: attrs{"public_key": public, "private_key": testKey256}, config: attrs{"public_key": public, "comment": "a"},
			want: MikrotikItem{"comment": "a"}},
		"comment, no key in the configuration": {state: attrs{"public_key": public, "private_key": testKey256, "preshared_key": otherKey},
			config: attrs{"comment": "a"}, want: MikrotikItem{"comment": "a"}},
		"comment, auto out": {state: attrs{"public_key": public, "private_key": "auto", "preshared_key": "auto"},
			config: attrs{"public_key": public, "comment": "a"}, want: MikrotikItem{"comment": "a"}},
		"comment, auto hidden": {state: attrs{"public_key": public, "private_key": "auto", "preshared_key": "auto"}, reply: hidden,
			config: attrs{"private_key": "auto", "preshared_key": "auto", "comment": "a"}, want: MikrotikItem{"comment": "a"},
			after: attrs{"private_key": "auto", "preshared_key": "auto"}},
		// The key of the state may be an old one: the login does not see that it was changed on the router.
		"comment, auto": {state: attrs{"public_key": public, "private_key": testKey256},
			config: attrs{"private_key": "auto", "comment": "a"}, want: MikrotikItem{"comment": "a"}},
		// The login lost the policy, or auto took the place of a key of the configuration.
		"comment, auto, now hidden": {state: attrs{"public_key": other, "private_key": testKey256, "preshared_key": otherKey}, reply: hidden,
			config: attrs{"private_key": "auto", "preshared_key": "auto", "comment": "a"}, want: MikrotikItem{"comment": "a"},
			after: attrs{"private_key": testKey256, "preshared_key": otherKey, "public_key": other}},
		"preshared to auto kept": {state: attrs{"public_key": public, "preshared_key": testKey256},
			config: attrs{"public_key": public, "preshared_key": "auto", "comment": "a"}, want: MikrotikItem{"comment": "a"}},
		"auto with its public": {state: attrs{"public_key": public, "private_key": testKey256},
			config: attrs{"private_key": "auto", "public_key": public, "comment": "a"}, want: MikrotikItem{"comment": "a"}},
		"auto with another pub": {state: attrs{"public_key": public, "private_key": testKey256},
			config: attrs{"private_key": "auto", "public_key": other}, err: "remove public_key"},
		"hidden auto with another pub": {state: attrs{"public_key": public, "private_key": "auto"},
			config: attrs{"private_key": "auto", "public_key": other}, err: "remove public_key"},
		"auto next to the old": {state: attrs{"public_key": public}, config: attrs{"private_key": "auto", "public_key": public}, err: "remove public_key"},

		// With the end of the line, as file() reads it.
		"new, public of a file": {config: attrs{"public_key": public + "\n"}, reply: MikrotikItem{"public-key": public},
			want: MikrotikItem{"public-key": public}, unknown: "private_key preshared_key", after: attrs{"public_key": public}},
		"the same public of a file": {state: attrs{"public_key": public, "private_key": testKey256},
			config: attrs{"public_key": " \t" + public + "\r\n", "comment": "a"}, want: MikrotikItem{"comment": "a"},
			after: attrs{"public_key": public}},
		"auto with its public of a file": {state: attrs{"public_key": public, "private_key": testKey256},
			config: attrs{"private_key": "auto", "public_key": public + "\n", "comment": "a"}, want: MikrotikItem{"comment": "a"}},
		"another public of a file": {state: attrs{"public_key": public}, config: attrs{"public_key": other + "\n"},
			reply: MikrotikItem{"public-key": other}, want: MikrotikItem{"public-key": other}, after: attrs{"public_key": other}},

		"new, private of a file": {config: attrs{"private_key": testKey256 + "\n"},
			reply: MikrotikItem{"private-key": testKey256, "public-key": public}, want: MikrotikItem{"private-key": testKey256},
			unknown: "preshared_key public_key", after: attrs{"private_key": testKey256, "public_key": public}},
		"new, private of a file, hidden": {config: attrs{"private_key": testKey256 + "\n"}, reply: hidden,
			want: MikrotikItem{"private-key": testKey256}, unknown: "preshared_key public_key",
			after: attrs{"private_key": testKey256, "preshared_key": ""}},
		"the same private of a file": {state: attrs{"public_key": public, "private_key": testKey256},
			config: attrs{"private_key": " \t" + testKey256 + "\r\n", "comment": "a"}, want: MikrotikItem{"private-key": testKey256, "comment": "a"},
			after: attrs{"private_key": testKey256}},
		"another private of a file": {state: attrs{"public_key": public, "private_key": testKey256}, config: attrs{"private_key": otherKey + "\n"},
			reply: hidden, want: MikrotikItem{"private-key": otherKey}, unknown: "public_key", after: attrs{"private_key": otherKey}},
		// The login does not see the key, so release 2.14.0 saved it as the configuration has it.
		"private of a file in the state": {state: attrs{"public_key": other, "private_key": testKey256 + "\n"}, reply: hidden,
			config: attrs{"private_key": testKey256 + "\n", "comment": "a"}, want: MikrotikItem{"private-key": testKey256, "comment": "a"},
			after: attrs{"private_key": testKey256, "public_key": other}},
		"new, auto of a file": {config: attrs{"private_key": "auto\n"}, reply: hidden, want: MikrotikItem{"private-key": "auto"},
			unknown: "private_key preshared_key public_key", after: attrs{"private_key": "auto"}, warn: "RouterOS generated", warnings: 1},
		"auto of a file, kept": {state: attrs{"public_key": public, "private_key": testKey256},
			config: attrs{"private_key": "auto\n", "comment": "a"}, want: MikrotikItem{"comment": "a"}},
		"auto of a file with another pub": {state: attrs{"public_key": public, "private_key": testKey256},
			config: attrs{"private_key": "auto\n", "public_key": other}, err: "remove public_key"},
		"private to none of a file": {state: attrs{"public_key": public, "private_key": testKey256}, config: attrs{"private_key": "none\n"},
			want: MikrotikItem{"private-key": ""}, unknown: "private_key"},
		// RouterOS keeps the white space of this one.
		"preshared of a file": {state: attrs{"public_key": public}, config: attrs{"public_key": public, "preshared_key": testKey256 + "\n"},
			reply: MikrotikItem{"preshared-key": testKey256 + "\n"}, want: MikrotikItem{"preshared-key": testKey256 + "\n"},
			after: attrs{"preshared_key": testKey256 + "\n"}},

		"another public": {state: attrs{"public_key": public, "private_key": testKey256}, config: attrs{"public_key": other},
			reply: hidden, want: MikrotikItem{"public-key": other}, unknown: "private_key", after: attrs{"private_key": "", "public_key": other}},
		"another private": {state: attrs{"public_key": public, "private_key": testKey256}, config: attrs{"private_key": otherKey},
			want: MikrotikItem{"private-key": otherKey}, unknown: "public_key"},
		"another private next to the old public": {state: attrs{"public_key": public, "private_key": testKey256},
			config: attrs{"private_key": otherKey, "public_key": public}, want: MikrotikItem{"private-key": otherKey, "public-key": public}},
		"a private not known": {state: attrs{"public_key": public, "private_key": testKey256}, config: attrs{"private_key": unknown},
			unknown: "private_key public_key"},
		"a first private": {state: attrs{"public_key": public}, config: attrs{"private_key": testKey256},
			want: MikrotikItem{"private-key": testKey256}, unknown: "public_key"},
		"a first private, auto": {state: attrs{"public_key": public}, config: attrs{"private_key": "auto"},
			want: MikrotikItem{"private-key": "auto"}, unknown: "private_key public_key"},
		"zeros to auto": {state: attrs{"public_key": public, "private_key": zero2, "preshared_key": wireguardZeroKey},
			config: attrs{"private_key": "auto", "preshared_key": "auto"},
			want:   MikrotikItem{"private-key": "auto", "preshared-key": "auto"}, unknown: "private_key preshared_key public_key"},
		"zeros and none": {state: attrs{"public_key": public, "private_key": zero2, "preshared_key": wireguardZeroKey},
			config: attrs{"private_key": "none", "preshared_key": "", "comment": "a"}, want: MikrotikItem{"comment": "a"}},
		"private to none": {state: attrs{"public_key": public, "private_key": testKey256}, config: attrs{"private_key": "none"},
			want: MikrotikItem{"private-key": ""}, unknown: "private_key"},
		"hidden auto to none": {state: attrs{"public_key": public, "private_key": "auto", "preshared_key": "auto"}, reply: hidden,
			config: attrs{"private_key": "none", "preshared_key": "none"},
			want:   MikrotikItem{"private-key": "", "preshared-key": ""}, unknown: "private_key preshared_key",
			after: attrs{"private_key": "", "preshared_key": ""}},
		"both to none": {state: attrs{"public_key": public, "private_key": testKey256, "preshared_key": testKey256},
			config: attrs{"private_key": "", "preshared_key": "none", "public_key": public},
			want:   MikrotikItem{"private-key": "", "preshared-key": "", "public-key": public}, unknown: "private_key preshared_key"},
		"preshared to empty": {state: attrs{"public_key": public, "preshared_key": testKey256},
			config: attrs{"public_key": public, "preshared_key": ""}, want: MikrotikItem{"preshared-key": ""}, unknown: "preshared_key"},
		"preshared left out": {state: attrs{"public_key": public, "preshared_key": testKey256},
			config: attrs{"public_key": public, "comment": "a"}, want: MikrotikItem{"comment": "a"}},

		// The state of a release up to 2.13.0, or after an import: there may be a key.
		"asterisks to auto": {state: attrs{"public_key": other, "private_key": hiddenSecret, "preshared_key": hiddenSecret}, reply: hidden,
			config: attrs{"private_key": "auto", "preshared_key": "auto"}, want: MikrotikItem{},
			after: attrs{"private_key": "auto", "preshared_key": "auto"}, warn: "whether the peer has"},
		"asterisks to auto with its public": {state: attrs{"public_key": other, "private_key": hiddenSecret, "preshared_key": hiddenSecret},
			reply: hidden, config: attrs{"private_key": "auto", "preshared_key": "auto", "public_key": other}, want: MikrotikItem{},
			after: attrs{"private_key": "auto", "preshared_key": "auto"}, warn: "whether the peer has"},
		"asterisks to auto, shown": {state: attrs{"public_key": other, "private_key": hiddenSecret, "preshared_key": hiddenSecret},
			reply:  MikrotikItem{"private-key": testKey256, "preshared-key": otherKey, "public-key": other},
			config: attrs{"private_key": "auto", "preshared_key": "auto"}, want: MikrotikItem{},
			after: attrs{"private_key": testKey256, "preshared_key": otherKey}},
		"asterisks to a key": {state: attrs{"public_key": public, "private_key": hiddenSecret, "preshared_key": hiddenSecret}, reply: hidden,
			config: attrs{"private_key": testKey256, "preshared_key": otherKey},
			want:   MikrotikItem{"private-key": testKey256, "preshared-key": otherKey}, unknown: "public_key",
			after: attrs{"private_key": testKey256, "preshared_key": otherKey}},
		"asterisks to none": {state: attrs{"public_key": public, "private_key": hiddenSecret, "preshared_key": hiddenSecret}, reply: hidden,
			config: attrs{"private_key": "none", "preshared_key": "", "public_key": public},
			want:   MikrotikItem{"private-key": "", "preshared-key": "", "public-key": public}, unknown: "private_key preshared_key",
			after: attrs{"private_key": "", "preshared_key": ""}},
		"asterisks left out": {state: attrs{"public_key": public, "private_key": hiddenSecret, "preshared_key": hiddenSecret}, reply: hidden,
			config: attrs{"public_key": public, "comment": "a"}, want: MikrotikItem{"comment": "a"}},
	} {
		t.Run(name, func(t *testing.T) {
			const resourceName = "routeros_interface_wireguard_peer"
			provider := Provider()
			client := &wireguardPeerTestClient{reply: tt.reply}
			provider.SetMeta(client)
			ty := provider.ResourcesMap[resourceName].CoreConfigSchema().ImpliedType()
			values := func(set attrs) map[string]cty.Value {
				res := nullAttributes(ty)
				res["interface"], res["allowed_address"] = cty.StringVal("wg1"), cty.ListVal([]cty.Value{cty.StringVal("192.0.2.1/32")})
				for k, v := range set {
					res[k] = cty.StringVal(v)
					if v == unknown {
						res[k] = cty.UnknownVal(cty.String)
					}
				}
				return res
			}
			encode := func(v cty.Value) *tfprotov5.DynamicValue {
				b, err := msgpack.Marshal(v, ty)
				if err != nil {
					t.Fatal(err)
				}
				return &tfprotov5.DynamicValue{MsgPack: b}
			}
			decode := func(v *tfprotov5.DynamicValue) cty.Value {
				res, err := msgpack.Unmarshal(v.MsgPack, ty)
				if err != nil {
					t.Fatal(err)
				}
				return res
			}
			keys := []string{"private_key", "preshared_key", "public_key"}
			prior, config, proposed := cty.NullVal(ty), values(tt.config), values(tt.config)
			if tt.state != nil {
				state := values(tt.state)
				state["id"] = cty.StringVal("*1")
				prior, proposed["id"] = cty.ObjectVal(state), state["id"]
				for _, k := range keys { // Terraform proposes the value of the state for a Computed attribute
					if _, ok := tt.config[k]; !ok {
						proposed[k] = state[k]
					}
				}
			}
			server := schema.NewGRPCProviderServer(provider)
			plan, err := server.PlanResourceChange(context.Background(), &tfprotov5.PlanResourceChangeRequest{TypeName: resourceName,
				PriorState: encode(prior), ProposedNewState: encode(cty.ObjectVal(proposed)), Config: encode(cty.ObjectVal(config))})
			if err != nil {
				t.Fatal(err)
			}
			if tt.err != "" {
				if len(plan.Diagnostics) != 1 || !strings.Contains(plan.Diagnostics[0].Summary, tt.err) ||
					!strings.Contains(plan.Diagnostics[0].Summary, "destroy -refresh=false") {
					t.Fatalf("got %v, want an error with %q", plan.Diagnostics, tt.err)
				}
				return
			}
			if len(plan.Diagnostics) != 0 {
				t.Fatal(plan.Diagnostics[0].Summary)
			}
			var notKnown []string
			for _, k := range keys {
				if !decode(plan.PlannedState).GetAttr(k).IsKnown() {
					notKnown = append(notKnown, k)
				}
			}
			// A new peer knows none of the keys that the configuration leaves out.
			if got := strings.Join(notKnown, " "); got != tt.unknown {
				t.Errorf("the plan does not know %q, want %q", got, tt.unknown)
			}
			if tt.want == nil {
				return
			}
			applied, err := server.ApplyResourceChange(context.Background(), &tfprotov5.ApplyResourceChangeRequest{TypeName: resourceName,
				PriorState: encode(prior), PlannedState: plan.PlannedState, Config: encode(cty.ObjectVal(config)), PlannedPrivate: plan.PlannedPrivate})
			if err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"private-key", "preshared-key", "public-key", "comment"} {
				got, sent := client.sent[field]
				if want, ok := tt.want[field]; sent != ok || got != want {
					t.Errorf("%s: sent %v %q, want %v %q", field, sent, got, ok, want)
				}
			}
			for k, want := range tt.after {
				got := decode(applied.NewState).GetAttr(k)
				if got.IsNull() && want != "" || !got.IsNull() && got.AsString() != want {
					t.Errorf("%s in the state is %#v, want %q", k, got, want)
				}
			}
			warnings := 0
			for _, d := range applied.Diagnostics {
				if d.Severity != tfprotov5.DiagnosticSeverityWarning || tt.warn == "" || !strings.Contains(d.Summary, tt.warn) {
					t.Errorf("got %v: %s", d.Severity, d.Summary)
				}
				warnings++
			}
			want := cmp.Or(tt.warnings, 2)
			if tt.warn != "" && warnings != want {
				t.Errorf("%d warnings, want %d", warnings, want)
			}
			// The SDK puts the value from before the StateFunc into the plan. The state must not get it.
			if strings.Contains(string(applied.Private), testKey256) || strings.Contains(string(applied.Private), otherKey) {
				t.Errorf("a key is in the private data of the state")
			}
		})
	}
}

// A key that file() reads with the end of the line plans no change.
func TestWireguardKeyOfFile(t *testing.T) {
	staticTestSetVersion(t)
	peer := map[string]string{"interface": "wg1", "allowed_address": "192.0.2.1/32"}
	for _, tt := range []struct {
		name, attribute string
		attrs           map[string]string
	}{
		{"routeros_interface_wireguard_peer", "public_key", peer},
		{"routeros_interface_wireguard_peer", "private_key", peer},
		{"routeros_interface_wireguard", "private_key", map[string]string{"name": "wg1"}},
	} {
		ty := Provider().ResourcesMap[tt.name].CoreConfigSchema().ImpliedType()
		for config, change := range map[string]bool{testKey256: false, testKey256 + "\n": false, "\t " + testKey256 + "\r\n": false,
			otherKey + "\n": true, testKey256[:8] + " " + testKey256[8:]: true} {
			// Release 2.14.0 saved the end of the line where RouterOS hides the key.
			for _, state := range []string{testKey256, testKey256 + "\n"} {
				plan := testPlan(t, tt.name, with(with(tt.attrs, tt.attribute, state), "id", "*1"), with(tt.attrs, tt.attribute, config), nil)
				planned, err := msgpack.Unmarshal(plan.PlannedState.MsgPack, ty)
				if err != nil {
					t.Fatal(err)
				}
				if tt.attribute == "public_key" && state != testKey256 {
					continue // RouterOS shows it
				}
				if got := planned.GetAttr(tt.attribute).AsString(); (got != state) != change {
					t.Errorf("%s, %s: %q in the state, %q configured: %q planned, want a change: %v", tt.name, tt.attribute, state, config, got, change)
				}
			}
		}
	}
}

// RouterOS makes the key of a new interface also for an empty one, so the plan
// does not know it.
func TestWireguardInterfaceEmptyKey(t *testing.T) {
	staticTestSetVersion(t)
	const name = "routeros_interface_wireguard"
	plan := testPlan(t, name, nil, map[string]string{"name": "wg1", "private_key": ""}, nil)
	planned, err := msgpack.Unmarshal(plan.PlannedState.MsgPack, Provider().ResourcesMap[name].CoreConfigSchema().ImpliedType())
	if err != nil {
		t.Fatal(err)
	}
	if got := planned.GetAttr("private_key"); got.IsKnown() {
		t.Errorf("planned %#v", got)
	}
}

// The public key is not known in the plan when the private one changes, and only then.
func TestWireguardInterfacePublicKeyPlanned(t *testing.T) {
	staticTestSetVersion(t)
	const same, clamped = "//////////////////////////////////////////8=", "+P///////////////////////////////////////38="
	for _, name := range []string{"routeros_interface_wireguard", "routeros_wireguard"} {
		for _, tt := range []struct {
			old, now string
			stays    bool
		}{
			{otherKey, testKey256, false}, {otherKey, testUnknown, false}, {"", testKey256, false}, {hiddenSecret, testKey256, false}, {testKey256, testKey256, true}, {testKey256, testKey256 + "\n", true},
			{same, clamped, true}, {testKey256, "", true}, // Left out, it stays.
		} {
			config := map[string]string{"name": "wg1", "comment": "b"}
			if tt.now != "" {
				config["private_key"] = tt.now
			}
			planned := testPlanned(t, name, testPlan(t, name, map[string]string{"id": "*1", "name": "wg1", "private_key": tt.old, "public_key": "old"}, config, nil))
			if got := planned["public_key"]; got.IsKnown() != tt.stays || tt.stays && got.AsString() != "old" {
				t.Errorf("%s: from %q to %q: public_key %#v, want that it stays: %v", name, tt.old, tt.now, got, tt.stays)
			}
		}
	}
}

// The state has the public key of the new private one after the update, over the API, too, where the answer does not have it.
func TestWireguardInterfacePublicKeyRead(t *testing.T) {
	staticTestSetVersion(t)
	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		c := &staticTestClient{transport: transport, items: []MikrotikItem{{".id": "*1", "name": "wg1", "private-key": testKey256, "public-key": "new"}}}
		state := &terraformsdk.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1", "name": "wg1", "private_key": otherKey, "public_key": "old"}}
		after, diags := staticTestApplyTo(t, Provider().ResourcesMap["routeros_interface_wireguard"], state,
			map[string]cty.Value{"name": cty.StringVal("wg1"), "private_key": cty.StringVal(testKey256)}, c)
		if got := after.Attributes["public_key"]; diags.HasError() || got != "new" {
			t.Errorf("%v: public_key %q, %v", transport, got, diags)
		}
	}
}

// What is sent of the private key of an interface, and saved in the state.
func TestWireguardInterfacePrivateKeyOfFile(t *testing.T) {
	staticTestSetVersion(t)
	for _, reply := range []string{testKey256, hiddenSecret} {
		for _, id := range []string{"", "*1"} {
			state := &terraformsdk.InstanceState{ID: id}
			if id != "" {
				state.Attributes = map[string]string{"id": id, "name": "wg1", "private_key": otherKey}
			}
			c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{{".id": "*1", "name": "wg1", "private-key": reply}}}
			after, diags := staticTestApplyTo(t, Provider().ResourcesMap["routeros_interface_wireguard"], state,
				map[string]cty.Value{"name": cty.StringVal("wg1"), "private_key": cty.StringVal(testKey256 + "\n")}, c)
			if diags.HasError() || len(c.writes) == 0 {
				t.Fatalf("%q: %v, %d writes", id, diags, len(c.writes))
			}
			if got := c.writes[0].item["private-key"]; got != testKey256 {
				t.Errorf("%q: sent %q", id, got)
			}
			if got := after.Attributes["private_key"]; got != testKey256 {
				t.Errorf("%q: %q is in the state", id, got)
			}
		}
	}
}

// White space alone is no key. Of a private key of a peer, RouterOS takes
// anything, so the provider refuses what is none. The error does not have it.
func TestWireguardKeyValidation(t *testing.T) {
	peer, wg := ResourceInterfaceWireguardPeer().Schema, ResourceInterfaceWireguard().Schema
	const all, others = "all", "all but private_key of a peer"
	for v, takenBy := range map[string]string{"": all, "auto": all, "none": all, "none\n": all, testKey256: all, " " + testKey256 + "\r\n": all,
		wireguardZeroKey: all, " ": "", "\n": "", "\t\r\n": "",
		hiddenSecret:                           all, // hiddenSecretError says why it is refused
		"nokey":                                others,
		"AUTO":                                 others,
		"no":                                   others,
		testKey256[:43]:                        others, // without the padding
		testKey256[:40]:                        others, // 30 bytes
		testKey256[:42] + "3=":                 others, // the last character has bits that are not of the key
		testKey256 + "x":                       others,
		testKey256[:43] + "==":                 others,
		testKey256[:8] + " " + testKey256[8:]:  others,
		testKey256[:8] + "\n" + testKey256[8:]: others,
		"-" + testKey256[1:]:                   others, // base64 for URLs
		strings.Repeat("0a", KeyLen):           others, // hexadecimal
		base64.StdEncoding.EncodeToString(make([]byte, 31)): others,
		base64.StdEncoding.EncodeToString(make([]byte, 33)): others,
	} {
		for name, attr := range map[string]*schema.Schema{"peer, private_key": peer["private_key"], "peer, public_key": peer["public_key"],
			"interface, private_key": wg["private_key"]} {
			_, errs := attr.ValidateFunc(v, "key")
			if want := takenBy == all || takenBy == others && attr != peer["private_key"]; (len(errs) == 0) != want {
				t.Errorf("%s: %q: %v, want it taken: %v", name, v, errs, want)
			}
			if value := strings.TrimSpace(v); len(errs) > 0 && value != "" && value != "no" && strings.Contains(errs[0].Error(), value) {
				t.Errorf("%s: the error has the value: %v", name, errs)
			}
		}
	}
}

// The asterisks of a hidden key are refused also from a file.
func TestWireguardHiddenKeyOfFile(t *testing.T) {
	staticTestSetVersion(t)
	peer := map[string]string{"interface": "wg1", "allowed_address": "192.0.2.1/32", "private_key": hiddenSecret + "\n"}
	for name, config := range map[string]map[string]string{"routeros_interface_wireguard_peer": peer,
		"routeros_interface_wireguard": {"name": "wg1", "private_key": hiddenSecret + "\n"}} {
		plan := testPlanValues(t, name, nil, config, nil)
		if len(plan.Diagnostics) != 1 || !strings.Contains(plan.Diagnostics[0].Summary, "shows in place of a secret") {
			t.Errorf("%s: %v", name, plan.Diagnostics)
		}
	}
}

func TestWireguardPeerNeedsKey(t *testing.T) {
	for _, tt := range []struct {
		keys map[string]interface{}
		ok   bool
	}{
		{map[string]interface{}{}, false},
		{map[string]interface{}{"preshared_key": testKey256}, false},
		{map[string]interface{}{"private_key": testKey256}, true},
		{map[string]interface{}{"public_key": testKey256}, true},
		{map[string]interface{}{"public_key": testKey256 + "\n"}, true},
		{map[string]interface{}{"public_key": " \r\n"}, false},
		{map[string]interface{}{"private_key": testKey256, "public_key": "\n"}, false},
		{map[string]interface{}{"private_key": "auto", "public_key": testKey256}, true},
	} {
		config := map[string]interface{}{"interface": "wg1", "allowed_address": []interface{}{"192.0.2.1/32"}}
		maps.Copy(config, tt.keys)
		diags := ResourceInterfaceWireguardPeer().Validate(terraformsdk.NewResourceConfigRaw(config))
		if diags.HasError() == tt.ok {
			t.Errorf("%v: %v", slices.Sorted(maps.Keys(tt.keys)), diags)
		}
	}
}

// After an import the state of a login that does not see the keys has the
// asterisks, as there may be a key. It keeps what it had otherwise.
func TestWireguardPeerKeysRead(t *testing.T) {
	staticTestSetVersion(t)
	const resourceName = "routeros_interface_wireguard_peer"
	provider := Provider()
	ty := provider.ResourcesMap[resourceName].CoreConfigSchema().ImpliedType()
	for name, tt := range map[string]struct {
		imported           bool
		state, reply, want string
	}{
		"imported":          {true, "", hiddenSecret, hiddenSecret},
		"imported, shown":   {true, "", testKey256, testKey256},
		"no key":            {false, "", hiddenSecret, ""},
		"a key":             {false, testKey256, hiddenSecret, testKey256},
		"auto":              {false, "auto", hiddenSecret, "auto"},
		"auto, shown":       {false, "auto", testKey256, testKey256},
		"asterisks":         {false, hiddenSecret, hiddenSecret, hiddenSecret},
		"asterisks, shown":  {false, hiddenSecret, testKey256, testKey256},
		"removed elsewhere": {false, testKey256, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			provider.SetMeta(&wireguardPeerTestClient{reply: MikrotikItem{"interface": "wg1", "private-key": tt.reply, "preshared-key": tt.reply}})
			state := nullAttributes(ty)
			state["id"] = cty.StringVal("*1")
			if !tt.imported {
				state["interface"] = cty.StringVal("wg1")
				state["private_key"], state["preshared_key"] = cty.StringVal(tt.state), cty.StringVal(tt.state)
			}
			b, err := msgpack.Marshal(cty.ObjectVal(state), ty)
			if err != nil {
				t.Fatal(err)
			}
			res, err := schema.NewGRPCProviderServer(provider).ReadResource(context.Background(),
				&tfprotov5.ReadResourceRequest{TypeName: resourceName, CurrentState: &tfprotov5.DynamicValue{MsgPack: b}})
			if err != nil || len(res.Diagnostics) != 0 {
				t.Fatal(err, res.Diagnostics)
			}
			after, err := msgpack.Unmarshal(res.NewState.MsgPack, ty)
			if err != nil {
				t.Fatal(err)
			}
			for attribute := range wireguardPeerKeys {
				got := after.GetAttr(attribute)
				if got.IsNull() && tt.want != "" || !got.IsNull() && got.AsString() != tt.want {
					t.Errorf("%s in the state is %#v, want %q", attribute, got, tt.want)
				}
			}
		})
	}
}

// wireguardPeerTestClient records what is written, and answers with reply.
type wireguardPeerTestClient struct {
	nameToIdTestClient
	sent, reply MikrotikItem
}

func (c *wireguardPeerTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudCreate || method == crudUpdate {
		c.sent = item
	}
	answer := MikrotikItem{".id": "*1"}
	for k, v := range c.reply {
		answer[k] = v
	}
	switch res := result.(type) {
	case *MikrotikItem:
		*res = answer
	case *[]MikrotikItem:
		*res = []MikrotikItem{answer}
	}
	return nil
}

// The keys of a peer with a login that sees them, and with one that does not.
func TestAccWireguardPeerKeys(t *testing.T) {
	const (
		peer   = "routeros_interface_wireguard_peer.test"
		path   = "/interface/wireguard/peers"
		public = "QxC+CTcrDdU5+ny0+2ChUH3NegTrwoVCv53TllI5T0I="
	)
	config := func(attrs string) string {
		return providerConfig + `
resource "routeros_interface_wireguard" "test" {
  name     = "t035"
  disabled = true
}

resource "routeros_interface_wireguard_peer" "test" {
  interface       = routeros_interface_wireguard.test.name
  allowed_address = ["192.0.2.1/32"]
  ` + attrs + `
}

# Refers to the keys in the apply that makes them.
resource "terraform_data" "test" {
  input = jsonencode([for k in ["private_key", "preshared_key", "public_key"] : routeros_interface_wireguard_peer.test[k]])
}
`
	}
	const auto = "private_key = \"auto\"\n  preshared_key = \"auto\"\n  "
	for _, name := range testNames {
		for _, hidden := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/hidden=%v", name, hidden), func(t *testing.T) {
				if os.Getenv(resource.EnvTfAcc) == "" {
					t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
				}
				testRequireTestRouter(t)
				testSetTransportEnv(t, name)
				c, closeClient, err := testRouterClient()
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(closeClient)
				if hidden {
					testUserWithoutSensitive(t, c, testPolicyWithoutSensitive)
				}
				kind := func(v string) string {
					if v != wireguardZeroKey && reBase64Key.MatchString(v) && !noWireguardKey(v) {
						return "a key"
					}
					return describeAnswer(v, "", []string{"none"}, true)
				}
				var last MikrotikItem // the keys of the router after the step before
				// check compares the router with the login of the tests, which sees the keys. new, same, none
				// and the values of keys are for private-key, preshared-key and public-key.
				check := func(want ...string) resource.TestCheckFunc {
					return func(s *terraform.State) error {
						state := s.RootModule().Resources[peer].Primary
						res, err := ReadItems(&ItemId{Id, state.ID}, path, c)
						if err != nil || len(*res) != 1 {
							return fmt.Errorf("%v, %d items", err, len(*res))
						}
						now, before := (*res)[0], last
						last = now
						for n, field := range []string{"private-key", "preshared-key", "public-key"} {
							got, ok := now[field], false
							switch want[n] {
							case "new":
								ok = kind(got) == "a key" && got != before[field]
							case "same":
								ok = got == before[field]
							case "none":
								ok = noWireguardKey(got)
							default:
								ok = got == want[n]
							}
							if !ok {
								return fmt.Errorf("%s, want %s, is %s on the router (as before: %v)", field, strings.Replace(want[n], testKey256, "the key", 1),
									kind(got), got == before[field])
							}
						}
						if got := state.Attributes["public_key"]; got != now["public-key"] {
							return fmt.Errorf("public_key is %s in the state and %s on the router", got, now["public-key"])
						}
						if got := state.Attributes["private_key"]; got == hiddenSecret || !hidden && kind(got) == "a key" && got != now["private-key"] {
							return fmt.Errorf("private_key in the state is %s", kind(got))
						}
						// The other resource has the keys of the state: after the apply, not the ones of the plan.
						input := s.RootModule().Resources["terraform_data.test"].Primary.Attributes["input"]
						for _, k := range []string{"private_key", "preshared_key", "public_key"} {
							if v := state.Attributes[k]; v != "" && !strings.Contains(input, `"`+v+`"`) {
								return fmt.Errorf("the other resource does not have the %s of the peer (%s)", k, kind(v))
							}
						}
						if want[0] == "new" && hidden != strings.Contains(input, `"auto"`) {
							return fmt.Errorf("the other resource has the word auto: %v, want %v", !hidden, hidden)
						}
						return nil
					}
				}
				noop := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
				resource.Test(t, resource.TestCase{
					PreCheck:                 func() { testAccPreCheck(t) },
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_wireguard_peer"),
					Steps: []resource.TestStep{
						// Each step also ends with a plan that has to be empty.
						{Config: config(auto), Check: check("new", "new", "new")},
						{Config: config(auto), ConfigPlanChecks: noop, Check: check("same", "same", "same")},
						{Config: config(auto + `comment = "a"`), Check: check("same", "same", "same")},
						{
							// The asterisks tell that there may be a key (keepUnseen).
							ResourceName: peer,
							ImportState:  true,
							ImportStateCheck: func(states []*terraform.InstanceState) error {
								for attribute, field := range wireguardPeerKeys {
									if got := states[0].Attributes[attribute]; hidden && got != hiddenSecret || !hidden && got != last[field] {
										return fmt.Errorf("%s after an import is %s", attribute, kind(got))
									}
								}
								return nil
							},
						},
						{Config: config(auto + `comment = "a"`), Taint: []string{peer}, Check: check("new", "new", "new")},
						{
							// A public key alone drops the private one.
							Config:      config(auto + `public_key = "` + public + `"`),
							ExpectError: regexp.MustCompile(`remove\s+public_key`),
						},
						{Config: config(auto + `comment = "a"`), ConfigPlanChecks: noop, Check: check("same", "same", "same")},
						{Config: config("private_key = \"none\"\n  preshared_key = \"none\""), Check: check("none", "none", "same")},
						// The end of the line, as file() reads it, is no part of the key.
						{Config: config(`private_key = "` + testKey256 + `\n"`), Check: check(testKey256, "none", "new")},
						{Config: config(`private_key = "` + testKey256 + `"`), ConfigPlanChecks: noop, Check: check(testKey256, "none", "same")},
						{
							// The private key that the configuration does not have stays on the router.
							Config: config("comment = \"b\"\n  public_key = \"" + testPublicKey(t, testKey256) + `"`),
							Check:  check(testKey256, "none", "same"),
						},
						{Config: config(`public_key = "` + public + `"`), Check: check("none", "none", public)},
						{
							Config: config("private_key = \"none\"\n  preshared_key = \"none\"\n  public_key = \"" + public + `"`),
							Taint:  []string{peer},
							Check:  check("none", "none", public),
						},
						{Config: config("preshared_key = \"auto\"\n  public_key = \"" + public + `"`), Check: check("none", "new", public)},
						// Left out, the key stays.
						{Config: config(`public_key = "` + public + `"`), Check: check("none", "same", public)},
						{Config: config("preshared_key = \"\"\n  public_key = \"" + public + `"`), Check: check("none", "none", public)},
					},
				})
			})
		}
	}
}

// A private key that is none is refused in the plan, or before the write if the
// plan did not know it.
func TestAccWireguardPeerPrivateKeyRefused(t *testing.T) {
	config := func(key, value string) string {
		return fmt.Sprintf(`%s
resource "routeros_interface_wireguard" "test" {
  name     = "t035"
  disabled = true
}

resource "terraform_data" "key" {
  input = %q
}

resource "routeros_interface_wireguard_peer" "test" {
  interface       = routeros_interface_wireguard.test.name
  allowed_address = ["192.0.2.1/32"]
  private_key     = %s
}
`, providerConfig, value, key)
	}
	refused := regexp.MustCompile(`private_key\s+is\s+not\s+a\s+WireGuard\s+key`)
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/wireguard/peers", "routeros_interface_wireguard_peer"),
				Steps: []resource.TestStep{
					{Config: config(`"nokey"`, ""), PlanOnly: true, ExpectError: refused},
					{Config: config("terraform_data.key.output", "nokey"), ExpectError: refused},
					{
						PreConfig: func() {
							if peers, err := testReadItem("/interface/wireguard/peers", []string{"interface=t035"}); err == nil {
								t.Errorf("the peer is on the router: %v", peers["name"])
							}
						},
						Config: config("terraform_data.key.output", testKey256),
						Check: resource.TestCheckResourceAttr("routeros_interface_wireguard_peer.test", "public_key",
							testPublicKey(t, testKey256)),
					},
				},
			})
		})
	}
}

// A login that loses the policy sensitive: the state keeps the keys it knows,
// and so does a resource that refers to them and changes in the same apply.
func TestAccWireguardPeerKeysLoginLosesSensitive(t *testing.T) {
	const peer = "routeros_interface_wireguard_peer.test"
	config := func(comment string) string {
		return fmt.Sprintf(`%s
resource "routeros_interface_wireguard" "test" {
  name     = "t035"
  disabled = true
}

resource "routeros_interface_wireguard_peer" "test" {
  interface       = routeros_interface_wireguard.test.name
  allowed_address = ["192.0.2.1/32"]
  private_key     = "auto"
  preshared_key   = "auto"
  comment         = %[2]q
}

resource "terraform_data" "test" {
  input = join(" ", [
    %[2]q,
    routeros_interface_wireguard_peer.test.private_key,
    routeros_interface_wireguard_peer.test.preshared_key,
  ])
}
`, providerConfig, comment)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			if os.Getenv(resource.EnvTfAcc) == "" {
				t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
			}
			testRequireTestRouter(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			var first MikrotikItem
			same := func(comment string) resource.TestCheckFunc {
				return func(s *terraform.State) error {
					state := s.RootModule().Resources[peer].Primary
					res, err := ReadItems(&ItemId{Id, state.ID}, "/interface/wireguard/peers", c)
					if err != nil || len(*res) != 1 {
						return fmt.Errorf("%v, %d items", err, len(*res))
					}
					if first == nil {
						first = (*res)[0]
					}
					for attribute, field := range wireguardPeerKeys {
						if key := (*res)[0][field]; noWireguardKey(key) || key != first[field] {
							return fmt.Errorf("%s: the router has another key, or none", field)
						}
						if v := state.Attributes[attribute]; v != first[field] {
							return fmt.Errorf("%s in the state is not the key (auto: %v, asterisks: %v)", attribute, v == wireguardKeyAuto, v == hiddenSecret)
						}
					}
					if s.RootModule().Resources["terraform_data.test"].Primary.Attributes["input"] !=
						strings.Join([]string{comment, first["private-key"], first["preshared-key"]}, " ") {
						return errors.New("the other resource does not have the keys")
					}
					return nil
				}
			}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/wireguard/peers", "routeros_interface_wireguard_peer"),
				Steps: []resource.TestStep{
					// Each step also ends with a plan that has to be empty.
					{Config: config("a"), Check: same("a")},
					{
						PreConfig: func() { testUserWithoutSensitive(t, c, testPolicyWithoutSensitive) },
						Config:    config("b"),
						Check:     same("b"),
					},
					{Config: config("c"), Check: same("c")},
				},
			})
		})
	}
}

// What RouterOS does with the keys of a peer in one write, each on a new peer.
// The provider relies on it. A version that does something else than expected
// fails with the whole table, as CI does not show the log of a test that passes.
// The table has no keys.
func TestAccWireguardPeerKeyWrites(t *testing.T) {
	const (
		path     = "/interface/wireguard/peers"
		other    = "QxC+CTcrDdU5+ny0+2ChUH3NegTrwoVCv53TllI5T0I="
		first    = testKey256
		second   = otherKey
		refused  = "refused"
		private  = "private-key"
		shared   = "preshared-key"
		public   = "public-key"
		unsetKey = "!"
	)
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	own := testPublicKey(t, first)
	both := MikrotikItem{private: first, shared: second}
	type item = MikrotikItem
	tests := []struct {
		name          string
		create, write item   // a nil write: the create is the case
		want          string // on 7.25.3
	}{
		{"private none", both, item{private: "none"}, "none | the same | of zeros"},
		{"private empty", both, item{private: ""}, "none | the same | the same"},
		{"private unset", both, item{unsetKey + private: ""}, "the same | the same | the same"},
		{"private zeros", both, item{private: wireguardZeroKey}, "zeros | the same | of zeros"},
		{"private another key", both, item{private: second}, "as written | the same | of the private key"},
		{"private auto", both, item{private: "auto"}, "another key | the same | of the private key"},
		{"preshared none", both, item{shared: "none"}, "refused"},
		{"preshared empty", both, item{shared: ""}, "the same | none | the same"},
		{"preshared unset", both, item{unsetKey + shared: ""}, "the same | the same | the same"},
		{"preshared zeros", both, item{shared: wireguardZeroKey}, "the same | zeros | the same"},
		{"preshared another key", both, item{shared: first}, "the same | as written | the same"},
		{"preshared auto", both, item{shared: "auto"}, "the same | another key | the same"},
		{"both none", both, item{private: "none", shared: "none"}, "refused"},
		{"both empty", both, item{private: "", shared: ""}, "none | none | the same"},
		{"another public", both, item{public: other}, "none | the same | as written"},
		{"the same public", both, item{public: own}, "none | the same | the same"},
		{"auto, another public", both, item{private: "auto", public: other}, "another key | the same | of the private key"},
		{"none, another public", both, item{private: "none", public: other}, "none | the same | of zeros"},
		{"empty, another public", both, item{private: "", public: other}, "none | the same | as written"},
		{"none, the same public", both, item{private: "none", public: own}, "none | the same | of zeros"},
		{"empty, the same public", both, item{private: "", public: own}, "none | the same | the same"},
		{"a key, another public", both, item{private: second, public: other}, "as written | the same | of the private key"},
		{"new: a private key", item{private: first}, nil, "as written | none | of the private key"},
		{"new: a public key", item{public: other}, nil, "none | none | as written"},
		{"new: auto and public", item{private: "auto", public: other}, nil, "another key | none | of the private key"},
		{"new: none and public", item{private: "none", public: other}, nil, "none | none | of zeros"},
		{"new: empty and public", item{private: "", public: other}, nil, "none | none | as written"},
		{"new: a key and public", item{private: first, public: other}, nil, "as written | none | of the private key"},
		{"new: preshared none", item{public: other, shared: "none"}, nil, "refused"},
		{"new: preshared empty", item{public: other, shared: ""}, nil, "none | none | as written"},
	}
	// Where another version does something else than 7.25.3.
	before725 := map[string]string{
		"private none":          "the same | the same | the same",
		"preshared none":        "the same | none | the same",
		"both none":             "the same | none | the same",
		"none, another public":  "none | the same | as written",
		"none, the same public": "none | the same | the same",
		"new: none and public":  "none | none | as written",
		"new: preshared none":   "none | none | as written",
	}
	from726 := map[string]string{ // 7.26rc4, which is 7.26 here (testRouterClient)
		"private none":          refused,
		"none, another public":  refused,
		"none, the same public": refused,
		"new: none and public":  refused,
	}
	// describe tells what is in the three fields.
	describe := func(now, before, written item) string {
		var res []string
		for _, field := range []string{private, shared, public} {
			value, sent := written[field]
			got := "another key"
			switch v := now[field]; {
			case v == "":
				got = "none"
			case v == "none":
				got = "the word none"
			case noWireguardKey(v):
				got = "zeros"
			case before != nil && v == before[field]:
				got = "the same"
			case sent && v == value:
				got = "as written"
			case field == public && reBase64Key.MatchString(now[private]) && !noWireguardKey(now[private]) && v == testPublicKey(t, now[private]):
				got = "of the private key"
			case field == public && v == testPublicKey(t, wireguardZeroKey):
				got = "of zeros"
			case !reBase64Key.MatchString(v):
				got = "no valid key"
			}
			res = append(res, got)
		}
		return strings.Join(res, " | ")
	}
	got := map[string][]string{} // by the case, for each transport
	for _, transport := range testNames {
		testSetTransportEnv(t, transport)
		c, closeClient, err := testRouterClient()
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer closeClient()
			wg, err := CreateItem(t.Context(), item{"name": "t035", "disabled": "yes"}, "/interface/wireguard", c)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := DeleteItem(&ItemId{Id, wg.GetID(Id)}, "/interface/wireguard", c); err != nil {
					t.Error(err)
				}
			}()
			read := func(id *ItemId) item {
				res, err := ReadItems(id, path, c)
				if err != nil || len(*res) != 1 {
					t.Fatalf("%v, %d items", err, len(*res))
				}
				return (*res)[0]
			}
			measure := func(create, write item) string {
				peer := item{"interface": "t035", "allowed-address": "192.0.2.1/32"}
				maps.Copy(peer, create)
				added, err := CreateItem(t.Context(), peer, path, c)
				if err != nil {
					return refused
				}
				id := &ItemId{Id, added.GetID(Id)}
				defer func() {
					if err := DeleteItem(id, path, c); err != nil {
						t.Error(err)
					}
				}()
				before := read(id)
				if write == nil {
					return describe(before, nil, create)
				}
				if _, err := UpdateItem(id, path, maps.Clone(write), c); err != nil {
					return refused
				}
				return describe(read(id), before, write)
			}
			for _, tt := range tests {
				got[tt.name] = append(got[tt.name], measure(tt.create, tt.write))
			}
		}()
	}
	failed := false
	table := fmt.Sprintf("RouterOS %s, after the write: private-key | preshared-key | public-key", RouterOSVersion)
	for _, tt := range tests {
		want := tt.want
		if v, ok := before725[tt.name]; ok && !testCheckMinVersion(t, "7.25") {
			want = v
		}
		if v, ok := from726[tt.name]; ok && testCheckMinVersion(t, "7.26") {
			want = v
		}
		for n, transport := range testNames {
			if n > 0 && got[tt.name][n] == got[tt.name][0] {
				continue // the line of the other transport is for both
			}
			table += fmt.Sprintf("\n%-24s %-5s %s", tt.name, transport, got[tt.name][n])
			if got[tt.name][n] != want {
				table += "    <-- want " + want
				failed = true
			}
		}
	}
	if failed {
		t.Error(table)
	} else {
		t.Log(table)
	}
}

// 2.13.0 made a new key with each apply. The one of the last apply stays, also
// with a login that does not see it: the state of 2.13.0 has the asterisks.
func TestAccWireguardPeerKeysFromRelease(t *testing.T) {
	// As in testAccStateUpgradeFromRelease.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	const (
		peer = "routeros_interface_wireguard_peer.test"
		path = "/interface/wireguard/peers"
	)
	config := func(attrs string) string {
		return providerConfig + `
resource "routeros_interface_wireguard" "test" {
  name     = "t035"
  disabled = true
}

resource "routeros_interface_wireguard_peer" "test" {
  interface       = routeros_interface_wireguard.test.name
  allowed_address = ["192.0.2.1/32"]
  private_key     = "auto"
  preshared_key   = "auto"
  ` + attrs + `
}
`
	}
	before := config(`public_key = "QxC+CTcrDdU5+ny0+2ChUH3NegTrwoVCv53TllI5T0I="`)
	for _, name := range testNames {
		for _, hidden := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/hidden=%v", name, hidden), func(t *testing.T) {
				if os.Getenv(resource.EnvTfAcc) == "" {
					t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
				}
				testRequireTestRouter(t)
				testSetTransportEnv(t, name)
				c, closeClient, err := testRouterClient()
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(closeClient)
				if hidden {
					testUserWithoutSensitive(t, c, testPolicyWithoutSensitive)
				}
				var first MikrotikItem
				same := func(s *terraform.State) error {
					state := s.RootModule().Resources[peer].Primary
					res, err := ReadItems(&ItemId{Id, state.ID}, path, c)
					if err != nil || len(*res) != 1 {
						return fmt.Errorf("%v, %d items", err, len(*res))
					}
					now := (*res)[0]
					if first == nil {
						first = now
					}
					for attribute, field := range wireguardPeerKeys {
						if !reBase64Key.MatchString(now[field]) || noWireguardKey(now[field]) || now[field] != first[field] {
							return fmt.Errorf("%s: the router has another key, or none", field)
						}
						if v := state.Attributes[attribute]; first["state"] == "new" && v != now[field] && (!hidden || v != wireguardKeyAuto) {
							return fmt.Errorf("%s in the state is neither the key nor auto (asterisks: %v)", attribute, v == hiddenSecret)
						}
					}
					return nil
				}
				release := map[string]resource.ExternalProvider{"routeros": {Source: "forthal/routeros", VersionConstraint: testAccHiddenSecretsRelease}}
				resource.Test(t, resource.TestCase{
					PreCheck:     func() { testAccPreCheck(t) },
					CheckDestroy: testCheckResourceDestroy(path, "routeros_interface_wireguard_peer"),
					Steps: []resource.TestStep{
						{ExternalProviders: release, Config: before, ExpectNonEmptyPlan: true, Check: same},
						{ExternalProviders: release, RefreshState: true, ExpectNonEmptyPlan: true, Check: same},
						{
							PreConfig:                func() { first["state"] = "new" },
							ProtoV5ProviderFactories: testAccProviderFactories,
							Config:                   config(""),
							Check:                    same,
						},
						{
							ProtoV5ProviderFactories: testAccProviderFactories,
							Config:                   config(`comment = "a"`),
							Check:                    same,
						},
						testAccStepNoChange(config(`comment = "a"`)),
					},
				})
			})
		}
	}
}

// testPublicKey is the public key of a private one.
func testPublicKey(t *testing.T, private string) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(private)
	if err != nil {
		t.Fatal(err)
	}
	key, err := NewKey(b)
	if err != nil {
		t.Fatal(err)
	}
	return key.PublicKey().String()
}

// RouterOS shows the same private key in another form after the next change of the item: that is no change. A preshared
// key has only one form.
func TestSameX25519Key(t *testing.T) {
	const written, shown = "//////////////////////////////////////////8=", "+P///////////////////////////////////////38="
	peer, wg := ResourceInterfaceWireguardPeer().Schema, ResourceInterfaceWireguard().Schema
	for name, tt := range map[string]struct {
		s    *schema.Schema
		old  string
		want bool
	}{
		"interface":            {wg["private_key"], shown, true},
		"interface, a new key": {wg["private_key"], "", false},
		"interface, another":   {wg["private_key"], testKey256, false},
		"peer":                 {peer["private_key"], shown, true},
		"peer, another":        {peer["private_key"], testKey256, false},
		"preshared":            {peer["preshared_key"], shown, false},
	} {
		if got := tt.s.DiffSuppressFunc("", tt.old, written, nil); got != tt.want {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
}

// Exactly five bits of a private key do not count: each other one makes another key.
func TestSameX25519KeyBits(t *testing.T) {
	key, err := base64.StdEncoding.DecodeString(testKey256)
	if err != nil {
		t.Fatal(err)
	}
	for bit := range 8 * KeyLen {
		other := slices.Clone(key)
		other[bit/8] ^= 1 << (bit % 8)
		ignored := slices.Contains([]int{0, 1, 2, 254, 255}, bit)
		if got := SameX25519Key(testKey256, base64.StdEncoding.EncodeToString(other)); got != ignored {
			t.Errorf("bit %d of byte %d: the same key: %v, want %v", bit%8, bit/8, got, ignored)
		}
	}
}

// The other form of a private key plans no new public key for a peer without public_key. Another key does.
func TestWireguardPeerPublicKeyStays(t *testing.T) {
	staticTestSetVersion(t)
	const name = "routeros_interface_wireguard_peer"
	const written, shown = "//////////////////////////////////////////8=", "+P///////////////////////////////////////38="
	attrs := map[string]string{"interface": "wg1", "name": "peer1", "allowed_address": "192.0.2.1/32", "private_key": written}
	for old, stays := range map[string]bool{written: true, shown: true, otherKey: false} {
		prior := maps.Clone(attrs)
		maps.Copy(prior, map[string]string{"id": "*1", "private_key": old, "public_key": testKey256})
		planned := testPlanned(t, name, testPlan(t, name, prior, attrs, nil))
		if got := planned["public_key"]; got.IsKnown() != stays || stays && got.AsString() != testKey256 {
			t.Errorf("%q in the state: public_key %#v, want that it stays: %v", old, got, stays)
		}
		if got := planned["private_key"].AsString(); (got == old) != stays {
			t.Errorf("%q in the state: private_key %q planned, want that it stays: %v", old, got, stays)
		}
	}
}

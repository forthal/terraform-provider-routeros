package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// The attributes that changed from a number to PropNumberOrWordRw, with the
// word RouterOS writes for 0.
var testNumberOrWordAttributes = []struct{ resource, attr, word string }{
	{"routeros_interface_pppoe_client", "keepalive_timeout", "disabled"},
	{"routeros_user_manager_user", "shared_users", "unlimited"},
}

func TestPropNumberOrWordRw(t *testing.T) {
	for _, a := range testNumberOrWordAttributes {
		s := Provider().ResourcesMap[a.resource].Schema[a.attr]
		for _, v := range []string{a.word, "0", "1", "10", "2147483647"} {
			if _, errs := s.ValidateFunc(v, a.attr); len(errs) > 0 {
				t.Errorf("%s: %q is rejected: %v", a.attr, v, errs)
			}
		}
		for _, v := range []string{"", "10s", "1h", "none", strings.ToUpper(a.word)} {
			if _, errs := s.ValidateFunc(v, a.attr); len(errs) == 0 {
				t.Errorf("%s: %q is accepted", a.attr, v)
			}
		}
		// RouterOS cuts 2147483648 down to 2147483647 and stores -1 as 4294967295. The
		// attribute was a number, so these only get a warning: configurations that set
		// them keep working, with a change in every plan as before.
		for _, v := range []string{"-1", "+1", "2147483648", "4294967295", "-9223372036854775808"} {
			warns, errs := s.ValidateFunc(v, a.attr)
			if len(errs) > 0 || len(warns) != 1 {
				t.Errorf("%s: %q gives warnings %v, errors %v; want one warning", a.attr, v, warns, errs)
			}
		}
		for _, v := range []string{a.word, "0", "10"} {
			if warns, _ := s.ValidateFunc(v, a.attr); len(warns) > 0 {
				t.Errorf("%s: %q gives warnings %v", a.attr, v, warns)
			}
		}

		for _, c := range []struct {
			old, new string
			same     bool
		}{
			{a.word, "0", true},
			{"0", a.word, true},
			{"10", "10", true},
			{"10", "010", true},
			{a.word, "10", false},
			{"0", "10", false},
			{"10", "20", false},
			{"", "10", false},
		} {
			if got := s.DiffSuppressFunc(a.attr, c.old, c.new, nil); got != c.same {
				t.Errorf("%s: %q -> %q suppressed = %v, want %v", a.attr, c.old, c.new, got, c.same)
			}
		}
	}
}

func TestStateMigrationNumberToString(t *testing.T) {
	got, err := stateMigrationNumberToString("a", "b", "c", "d")(context.Background(), map[string]interface{}{
		"id": "*1", "a": float64(10), "b": float64(0), "c": "disabled", "d": nil, "e": float64(5),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"id": "*1", "a": "10", "b": "0", "c": "disabled", "d": nil, "e": float64(5)}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %#v, want %#v", k, got[k], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// The resources have an upgrader for version 0 (and later ones for other
// attributes), and a state of version 0, with the attribute as a number, comes out of the provider
// server as a string.
func TestNumberOrWordStateUpgradeThroughProvider(t *testing.T) {
	server := schema.NewGRPCProviderServer(Provider())
	for _, a := range testNumberOrWordAttributes {
		r := Provider().ResourcesMap[a.resource]
		if r.SchemaVersion < 1 || len(r.StateUpgraders) != r.SchemaVersion {
			t.Fatalf("%s: schema version %d, %d upgraders", a.resource, r.SchemaVersion, len(r.StateUpgraders))
		}
		if ty := r.StateUpgraders[0].Type.AttributeType(a.attr); !ty.Equals(cty.Number) {
			t.Errorf("%s: %s of version 0 is %s", a.resource, a.attr, ty.FriendlyName())
		}

		// The SDK turns a JSON number into a string on its own when it decodes the
		// upgraded state, so the requests below pass even without the upgrader. Its
		// result is checked here: a state of version 0, decoded the way the SDK does.
		var raw map[string]interface{}
		if err := json.Unmarshal([]byte(`{"id":"*1","`+a.attr+`":10}`), &raw); err != nil {
			t.Fatal(err)
		}
		up, err := r.StateUpgraders[0].Upgrade(context.Background(), raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if up[a.attr] != "10" {
			t.Errorf("%s: the upgrader leaves %s = %#v, want \"10\"", a.resource, a.attr, up[a.attr])
		}

		for in, want := range map[string]string{"10": "10", "0": "0", "2147483647": "2147483647"} {
			resp, err := server.UpgradeResourceState(context.Background(), &tfprotov5.UpgradeResourceStateRequest{
				TypeName: a.resource,
				Version:  0,
				RawState: &tfprotov5.RawState{JSON: []byte(`{"id":"*1","name":"test","` + a.attr + `":` + in + `}`)},
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range resp.Diagnostics {
				t.Fatalf("%s: %s: %s", a.resource, d.Summary, d.Detail)
			}
			v, err := msgpack.Unmarshal(resp.UpgradedState.MsgPack, r.CoreConfigSchema().ImpliedType())
			if err != nil {
				t.Fatal(err)
			}
			if got := v.GetAttr(a.attr); got.IsNull() || got.AsString() != want {
				t.Errorf("%s: %s %s became %#v, want %q", a.resource, a.attr, in, got, want)
			}
			if got := v.GetAttr("name"); got.AsString() != "test" {
				t.Errorf("%s: name became %#v", a.resource, got)
			}
		}
	}
}

// testAccLastRelease is a release of the provider in the Registry in which the
// attributes of testNumberOrWordAttributes were numbers (schema version 0); the
// state upgrade tests start from its state.
const testAccLastRelease = "2.2.0"

// testAccStateUpgradeFromRelease creates a resource with testAccLastRelease,
// then checks that the provider under test plans no change for the same
// configuration, and that it can change attr to changedValue afterwards.
func testAccStateUpgradeFromRelease(t *testing.T, path, address, releaseConfig, config, attr, value, changedConfig,
	changedValue string) {
	// The provider under test takes the Registry address of the release, so
	// that it owns the resources the release created.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	resourceType, _, _ := strings.Cut(address, ".")

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				CheckDestroy: testCheckResourceDestroy(path, resourceType),
				Steps: []resource.TestStep{
					{
						ExternalProviders: map[string]resource.ExternalProvider{
							"routeros": {Source: "forthal/routeros", VersionConstraint: testAccLastRelease},
						},
						Config: releaseConfig,
						Check:  resource.TestCheckResourceAttr(address, attr, value),
					},
					testAccStepNoChange(config),
					{
						ProtoV5ProviderFactories: testAccProviderFactories,
						Config:                   changedConfig,
						Check:                    resource.TestCheckResourceAttr(address, attr, changedValue),
					},
				},
			})
		})
	}
}

// testAccStepNoChange is the step after the one of a release: the provider under
// test plans no change for config. It is not PlanOnly, which plans only without
// a refresh (-refresh=false): the state of the release does not have the marks
// of the attributes that have become sensitive since, and Terraform shows an
// update of their resources without a change there. A plan with a refresh, as
// here, has the marks. The step then applies the empty plan, which saves them,
// and resource.Test checks that the plans after it are empty, too, also the one
// without a refresh.
//
// A wrong value from a state upgrader does not show here, as the refresh
// corrects it: the unit tests of the upgraders check that.
func testAccStepNoChange(config string) resource.TestStep {
	return resource.TestStep{
		ProtoV5ProviderFactories: testAccProviderFactories,
		Config:                   config,
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
	}
}

// testCheckNumberOrWordZero checks that attr is 0, written as a number or as
// the word. After an update the state holds what UpdateItem returned: over REST
// the PATCH answers with the item as RouterOS stored it (the word), over the
// API the set answers with nothing, so the state keeps the configured "0" until
// the next read.
func testCheckNumberOrWordZero(address, attr, word string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(address, attr, func(v string) error {
		if v != "0" && v != word {
			return fmt.Errorf("%s = %q, want 0 or %q", attr, v, word)
		}
		return nil
	})
}

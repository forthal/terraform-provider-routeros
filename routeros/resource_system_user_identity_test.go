package routeros

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// identityTestClient returns items for every read and counts the writes.
type identityTestClient struct {
	transport TransportType
	items     []MikrotikItem
	writes    int
	updateErr error
}

func (c *identityTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *identityTestClient) GetTransport() TransportType  { return c.transport }
func (c *identityTestClient) SendRequest(method crudMethod, _ *URL, item MikrotikItem, result interface{}) error {
	switch method {
	case crudRead:
		*result.(*[]MikrotikItem) = append([]MikrotikItem{}, c.items...)
	case crudUpdate:
		c.writes++
		if c.updateErr != nil {
			return c.updateErr
		}
		res := MikrotikItem{}
		for k, v := range c.items[0] {
			res[k] = v
		}
		for k, v := range item {
			res[k] = v
		}
		*result.(*MikrotikItem) = res
	default:
		c.writes++
	}
	return nil
}

type identityTestCase struct {
	name     string
	resource func() *schema.Resource
	state    map[string]string
	router   MikrotikItem
	// fails: a mismatch fails the read instead of dropping the object.
	fails bool
}

const (
	identityTestFp      = "SHA256:eXyIvyjSzs2cVnz+ukaqVfKONozV0mwmQwAVcbKJdvQ"
	identityTestOtherFp = "SHA256:juuLh0/eB2Ek1sPh5r9dS1n0bFpJxkQ3d7W1mX0n4Zc"
)

var identityTestReused = []identityTestCase{
	{"user", ResourceUser,
		map[string]string{"name": "alice", "group": "read"},
		MikrotikItem{".id": "*3", "name": "bob", "group": "full"}, true},
	{"ssh key of another user", ResourceUserSshKeys,
		map[string]string{"user": "alice", "fingerprint": identityTestFp},
		MikrotikItem{".id": "*3", "user": "bob", "fingerprint": identityTestFp}, false},
	{"another ssh key", ResourceUserSshKeys,
		map[string]string{"user": "alice", "fingerprint": identityTestFp},
		MikrotikItem{".id": "*3", "user": "alice", "fingerprint": identityTestOtherFp}, false},
}

var identityTestSame = []identityTestCase{
	{"user", ResourceUser,
		map[string]string{"name": "alice", "group": "read"},
		MikrotikItem{".id": "*3", "name": "alice", "group": "read"}, false},
	{"ssh key", ResourceUserSshKeys,
		map[string]string{"user": "alice", "fingerprint": identityTestFp},
		MikrotikItem{".id": "*3", "user": "alice", "fingerprint": identityTestFp}, false},
	{"ssh key, 7.24 fingerprint in the state", ResourceUserSshKeys,
		map[string]string{"user": "alice", "fingerprint": identityTestFp + "="},
		MikrotikItem{".id": "*3", "user": "alice", "fingerprint": identityTestFp}, false},
	{"user import", ResourceUser,
		map[string]string{},
		MikrotikItem{".id": "*3", "name": "bob", "group": "full"}, false},
	{"ssh key import", ResourceUserSshKeys,
		map[string]string{},
		MikrotikItem{".id": "*3", "user": "bob", "fingerprint": identityTestOtherFp}, false},
}

func identityTestRun(t *testing.T, tc identityTestCase, transport TransportType, op string, items []MikrotikItem) (*schema.ResourceData, *identityTestClient, diag.Diagnostics) {
	t.Helper()
	r := tc.resource()
	state := &terraform.InstanceState{ID: "*3", Attributes: tc.state, RawConfig: identityTestConfig(t, r, tc.state)}
	d := r.Data(state)
	c := &identityTestClient{transport: transport, items: items}
	var diags diag.Diagnostics
	switch op {
	case "read":
		diags = r.ReadContext(context.Background(), d, c)
	case "update":
		diags = r.UpdateContext(context.Background(), d, c)
	case "delete":
		diags = r.DeleteContext(context.Background(), d, c)
	}
	return d, c, diags
}

// identityTestConfig returns a configuration with the given strings and
// everything else unset: Update serializes the configuration.
func identityTestConfig(t *testing.T, r *schema.Resource, values map[string]string) cty.Value {
	t.Helper()
	config := map[string]cty.Value{}
	for k, f := range r.Schema {
		switch f.Type {
		case schema.TypeString:
			config[k] = cty.NullVal(cty.String)
			if v, ok := values[k]; ok {
				config[k] = cty.StringVal(v)
			}
		case schema.TypeBool:
			config[k] = cty.NullVal(cty.Bool)
		case schema.TypeInt:
			config[k] = cty.NullVal(cty.Number)
		case schema.TypeSet:
			config[k] = cty.NullVal(cty.Set(cty.String))
		default:
			t.Fatalf("%s: unexpected type %v", k, f.Type)
		}
	}
	return cty.ObjectVal(config)
}

func identityTestSetVersion(t *testing.T) {
	prev := RouterOSVersion
	RouterOSVersion = "7.25.3"
	t.Cleanup(func() { RouterOSVersion = prev })
}

// The object at the saved ID is another user or key: it is never written to or
// copied into the state. A user with another name may also be the saved user
// renamed outside Terraform, so the read fails and says what to do; another key
// is dropped from the state. A delete drops either from the state.
func TestUserIdentityReusedId(t *testing.T) {
	identityTestSetVersion(t)
	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		for _, tc := range identityTestReused {
			for _, op := range []string{"read", "update", "delete"} {
				t.Run(fmt.Sprintf("%v/%s/%s", transport, tc.name, op), func(t *testing.T) {
					d, c, diags := identityTestRun(t, tc, transport, op, []MikrotikItem{tc.router})
					if c.writes != 0 {
						t.Fatalf("%d writes to the other object", c.writes)
					}
					if op == "update" || op == "read" && tc.fails {
						if !diags.HasError() {
							t.Fatalf("%s of the other object did not fail", op)
						}
						if d.Id() != "*3" {
							t.Fatalf("the object was dropped from the state")
						}
						if tc.fails && !strings.Contains(diags[0].Summary, "terraform state rm") {
							t.Fatalf("the error does not say how to fix the state: %s", diags[0].Summary)
						}
						return
					}
					if diags.HasError() || len(diags) != 1 || diags[0].Severity != diag.Warning {
						t.Fatalf("want one warning, got %v", diags)
					}
					if d.Id() != "" {
						t.Fatalf("the object was kept in the state as %q", d.Id())
					}
				})
			}
		}
	}
}

func TestUserIdentitySameObject(t *testing.T) {
	identityTestSetVersion(t)
	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		for _, tc := range identityTestSame {
			for _, op := range []string{"read", "update", "delete"} {
				t.Run(fmt.Sprintf("%v/%s/%s", transport, tc.name, op), func(t *testing.T) {
					d, c, diags := identityTestRun(t, tc, transport, op, []MikrotikItem{tc.router})
					if diags.HasError() || len(diags) != 0 {
						t.Fatalf("unexpected diagnostics: %v", diags)
					}
					if want := map[string]int{"read": 0, "update": 1, "delete": 1}[op]; c.writes != want {
						t.Fatalf("%d writes, want %d", c.writes, want)
					}
					if op != "delete" && d.Id() != "*3" {
						t.Fatalf("ID %q, want *3", d.Id())
					}
				})
			}
		}
	}
}

// An object removed outside Terraform is handled as before: dropped from the state.
func TestUserIdentityMissingObject(t *testing.T) {
	identityTestSetVersion(t)
	for _, tc := range identityTestReused {
		for _, op := range []string{"read", "delete"} {
			t.Run(tc.name+"/"+op, func(t *testing.T) {
				d, c, diags := identityTestRun(t, tc, TransportREST, op, nil)
				if diags.HasError() || c.writes != 0 || d.Id() != "" {
					t.Fatalf("diagnostics %v, writes %d, ID %q", diags, c.writes, d.Id())
				}
			})
		}
	}
}

// An update that fails leaves the state as it was. The SDK would otherwise save
// the planned name, and the next refresh would take the user for another one and
// drop it from the state.
func TestUserIdentityFailedUpdateKeepsState(t *testing.T) {
	identityTestSetVersion(t)
	cases := []struct {
		name      string
		router    MikrotikItem
		updateErr error
		config    map[string]string
	}{
		{"rename refused", MikrotikItem{".id": "*3", "name": "alice", "group": "read"},
			fmt.Errorf("failure: user name can't be changed"), map[string]string{"name": "bob", "group": "read"}},
		{"reused ID", MikrotikItem{".id": "*3", "name": "bob", "group": "full"},
			nil, map[string]string{"name": "alice", "group": "write"}},
	}
	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("%v/%s", transport, tc.name), func(t *testing.T) {
				ctx := context.Background()
				r := ResourceUser()
				prior := map[string]string{"name": "alice", "group": "read"}
				state := &terraform.InstanceState{ID: "*3", Attributes: prior, RawConfig: identityTestConfig(t, r, prior)}
				raw := map[string]interface{}{}
				for k, v := range tc.config {
					raw[k] = v
				}
				c := &identityTestClient{transport: transport, items: []MikrotikItem{tc.router}, updateErr: tc.updateErr}
				diff, err := r.Diff(ctx, state, terraform.NewResourceConfigRaw(raw), c)
				if err != nil || diff == nil {
					t.Fatalf("diff %v, error %v", diff, err)
				}
				diff.RawConfig = identityTestConfig(t, r, tc.config)

				applied, diags := r.Apply(ctx, state, diff, c)
				if !diags.HasError() {
					t.Fatal("the update did not fail")
				}
				for k, v := range prior {
					if applied.Attributes[k] != v {
						t.Fatalf("the failed update saved %s=%q in the state, want %q", k, applied.Attributes[k], v)
					}
				}
				if applied.ID != "*3" {
					t.Fatalf("ID %q, want *3", applied.ID)
				}

				// The next refresh of the refused rename still finds alice.
				if tc.updateErr != nil {
					d := r.Data(applied)
					if diags := r.ReadContext(ctx, d, c); len(diags) != 0 || d.Id() != "*3" {
						t.Fatalf("refresh after the failed update: diagnostics %v, ID %q", diags, d.Id())
					}
				}
			})
		}
	}
}

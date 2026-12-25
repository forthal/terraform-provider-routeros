package routeros

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// clearedServer is the provider of the tests. The state is a record of the
// configuration, so neither it nor the plan after a step shows that the router
// still has the value of an attribute that a step removed. So after each update
// this reads the item without the record, and an apply fails for such a value.
type clearedServer struct{ *leftOutServer }

func testServer(p *schema.Provider) tfprotov5.ProviderServer {
	return clearedServer{providerServer(p).(*leftOutServer)}
}

func (s clearedServer) ApplyResourceChange(ctx context.Context, req *tfprotov5.ApplyResourceChangeRequest) (*tfprotov5.ApplyResourceChangeResponse, error) {
	resp, err := s.leftOutServer.ApplyResourceChange(ctx, req)
	r, ok := s.resources[req.TypeName]
	if !ok || err != nil || resp.NewState == nil || hasError(resp.Diagnostics) {
		return resp, err
	}
	v, err := r.decode(req.PriorState, req.PlannedState)
	if err != nil {
		return resp, err
	}
	prior, planned := v[0], v[1]
	if prior.IsNull() || planned.IsNull() {
		return resp, nil
	}
	removed := map[string]cty.Value{}
	stays, _ := namesIn(req.PlannedPrivate, firstApplyKey)
	for _, name := range r.names {
		if slices.Contains(stays, name) {
			continue
		}
		before := prior.GetAttr(name)
		if !before.IsNull() && (!isZeroCty(before) || r.zeroIsSet(name, before, prior, planned)) && planned.GetAttr(name).IsNull() && !clearsTo(clearingOf(r.schema, name, planned), before) {
			removed[name] = before
		}
	}
	if len(removed) == 0 {
		return resp, nil
	}
	read, err := s.GRPCProviderServer.ReadResource(ctx, &tfprotov5.ReadResourceRequest{TypeName: req.TypeName, CurrentState: resp.NewState, Private: resp.Private})
	if err != nil || read.NewState == nil {
		return resp, err
	}
	if v, err = r.decode(read.NewState); err != nil || v[0].IsNull() {
		return resp, err
	}
	for _, name := range r.names {
		if before, ok := removed[name]; ok && v[0].GetAttr(name).RawEquals(before) {
			resp.Diagnostics = append(resp.Diagnostics, &tfprotov5.Diagnostic{Severity: tfprotov5.DiagnosticSeverityError,
				Summary: fmt.Sprintf("%s.%s is not in the configuration any more, and the router still has its value", req.TypeName, name),
				Detail:  "This is a check of the tests. If the value is the default, the test has to use another one."})
		}
	}
	return resp, nil
}

// clearsTo tells whether the value stays: nothing is sent, as the router does not
// have the attribute or hides it (TestAccClearNeededFields), or what is sent is this value.
func clearsTo(c clearing, before cty.Value) bool {
	if c.key == "" {
		return true
	}
	switch before.Type() {
	case cty.Bool:
		return c.value == map[bool]string{true: "yes", false: "no"}[before.True()]
	case cty.Number:
		return c.value == before.AsBigFloat().String()
	case cty.String:
		return c.value == before.AsString()
	}
	return false
}

// A router that takes the empty value and keeps the old one.
func TestClearedServer(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	keeps := true
	f.broken = func(_, _ string, item MikrotikItem) bool {
		if v, ok := item["domain"]; ok && v == "" && keeps {
			delete(item, "domain")
		}
		return false
	}
	config := func(args string) string {
		return providerConfig + "resource \"routeros_radius\" \"test\" {\n  address = \"192.0.2.1\"\n" + args + "}\n"
	}
	resource.UnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{
		{Config: config("  domain = \"a\"\n")},
		{Config: config(""), ExpectError: regexp.MustCompile(`routeros_radius.domain\s+is\s+not\s+in\s+the\s+configuration\s+any\s+more`)},
		{Config: config("  domain = \"a\"\n"), PreConfig: func() { keeps = false }},
		{Config: config("")},
	}})
}

// The values that a removal leaves as they are.
func TestClearsTo(t *testing.T) {
	for _, tt := range []struct {
		sent   clearing
		before cty.Value
		want   bool
	}{
		{clearing{}, cty.StringVal("a"), true},
		{clearing{key: "a", value: "yes"}, cty.True, true},
		{clearing{key: "a", value: "no"}, cty.True, false},
		{clearing{key: "a", value: "yes"}, cty.False, false},
		{clearing{key: "!a"}, cty.True, false},
		{clearing{key: "a", value: "9"}, cty.NumberIntVal(9), true},
		{clearing{key: "a", value: "0"}, cty.NumberIntVal(9), false},
		{clearing{key: "a", value: "none"}, cty.StringVal("none"), true},
		{clearing{key: "a"}, cty.StringVal("none"), false},
		{clearing{key: "a"}, cty.ListVal([]cty.Value{cty.StringVal("b")}), false},
	} {
		if got := clearsTo(tt.sent, tt.before); got != tt.want {
			t.Errorf("%+v for %#v: %v, want %v", tt.sent, tt.before, got, tt.want)
		}
	}
}

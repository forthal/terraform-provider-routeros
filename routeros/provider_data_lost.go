package routeros

import (
	"bytes"
	"context"
	"fmt"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
)

// dataLost has the resources whose item takes data with it that no apply brings back, and says which. A plan that destroys
// or replaces one warns: the SDK has no warning for a plan. Terraform does not tell the provider of a replacement that only
// it wants, for -replace, replace_triggered_by or a tainted resource, so there is no warning for those.
var dataLost = map[string]func(state cty.Value) string{
	"routeros_app": func(state cty.Value) string {
		return fmt.Sprintf("RouterOS deletes the directory apps/%s on the disk of the apps with the app, and all data that its "+
			"containers have there. This cannot be undone. Save what you need first. lifecycle { prevent_destroy = true } "+
			"in the resource refuses such a plan, as long as the block is in the configuration.", stringOf(state, KeyName))
	},
}

func stringOf(state cty.Value, name string) string {
	if v := state.GetAttr(name); v.IsKnown() && !v.IsNull() {
		return v.AsString()
	}
	return "NAME"
}

// dataLostWarning is for a plan that destroys the item with this state or replaces it.
func dataLostWarning(typeName string, state cty.Value, replaced bool) []*tfprotov5.Diagnostic {
	lost, ok := dataLost[typeName]
	if !ok || state.IsNull() {
		return nil
	}
	what := "Destroying"
	if replaced {
		what = "Replacing"
	}
	return []*tfprotov5.Diagnostic{{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  fmt.Sprintf("%s this %s deletes its data", what, typeName),
		Detail:   lost(state),
	}}
}

// isNullValue tells whether a message has no object: the plan of a destroy.
func isNullValue(v *tfprotov5.DynamicValue) bool {
	return v != nil && bytes.Equal(v.MsgPack, []byte{0xc0})
}

// planDestroy answers what Terraform asks before it destroys an item, which it does only with this capability. The SDK
// does not ask for it, and has the same answer: the plan of Terraform.
func planDestroy(c *tfprotov5.ServerCapabilities) *tfprotov5.ServerCapabilities {
	with := tfprotov5.ServerCapabilities{}
	if c != nil {
		with = *c
	}
	with.PlanDestroy = true
	return &with
}

func (s *leftOutServer) GetMetadata(ctx context.Context, req *tfprotov5.GetMetadataRequest) (*tfprotov5.GetMetadataResponse, error) {
	resp, err := s.GRPCProviderServer.GetMetadata(ctx, req)
	if err == nil {
		resp.ServerCapabilities = planDestroy(resp.ServerCapabilities)
	}
	return resp, err
}

func (s *leftOutServer) GetProviderSchema(ctx context.Context, req *tfprotov5.GetProviderSchemaRequest) (*tfprotov5.GetProviderSchemaResponse, error) {
	resp, err := s.GRPCProviderServer.GetProviderSchema(ctx, req)
	if err == nil {
		resp.ServerCapabilities = planDestroy(resp.ServerCapabilities)
	}
	return resp, err
}

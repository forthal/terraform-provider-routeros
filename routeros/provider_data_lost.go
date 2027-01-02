package routeros

import (
	"bytes"
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
)

// dataLost has the resources whose item takes data with it that no apply brings back, and says which. A plan that destroys
// or replaces one warns: the SDK has no warning for a plan. Terraform does not tell the provider of a replacement that only
// it wants, for -replace, replace_triggered_by or a tainted resource, so there is no warning for those. "" is for an item
// that leaves its data where it is.
var dataLost = map[string]func(state cty.Value) string{
	"routeros_app": func(state cty.Value) string {
		return fmt.Sprintf("RouterOS deletes the directory apps/%s on the disk of the apps with the app, and all data that its "+
			"containers have there. This cannot be undone. Save what you need first. lifecycle { prevent_destroy = true } "+
			"in the resource refuses such a plan, as long as the block is in the configuration.", stringOf(state, KeyName))
	},
	"routeros_disk": func(state cty.Value) string {
		if kind := stringOf(state, "type"); kind != "tmpfs" && kind != "ramdisk" {
			return "" // The file and what is on another machine stay.
		}
		return fmt.Sprintf("The disk %s is in the memory of the router, and what is on it is gone with it. This cannot be undone. Save "+
			"what you need first.", stringOf(state, "slot"))
	},
}

// dataCut has the resources with a change that takes data away while the item stays, and says which.
var dataCut = map[string]func(prior, planned cty.Value) string{
	"routeros_disk": func(prior, planned cty.Value) string {
		size := func(state cty.Value) int64 {
			if v := state.GetAttr("file_size"); v.IsKnown() && !v.IsNull() {
				n, _ := strconv.ParseInt(v.AsString(), 10, 64)
				return n
			}
			return 0
		}
		before, after := size(prior), size(planned)
		if after == 0 || after >= before || !smbDirectoryEqual("", stringOf(prior, "file_path"), stringOf(planned, "file_path"), nil) {
			return ""
		}
		return fmt.Sprintf("file_size goes from %d to %d, and RouterOS cuts off the end of %s. This cannot be undone. Save what you need first.",
			before, after, stringOf(planned, "file_path"))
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
	detail := lost(state)
	if detail == "" {
		return nil
	}
	what := "Destroying"
	if replaced {
		what = "Replacing"
	}
	return []*tfprotov5.Diagnostic{{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  fmt.Sprintf("%s this %s deletes its data", what, typeName),
		Detail:   detail,
	}}
}

// dataCutWarning is for a plan that changes the item and keeps it.
func dataCutWarning(typeName string, prior, planned cty.Value) []*tfprotov5.Diagnostic {
	cut, ok := dataCut[typeName]
	if !ok || prior.IsNull() {
		return nil
	}
	detail := cut(prior, planned)
	if detail == "" {
		return nil
	}
	return []*tfprotov5.Diagnostic{{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  fmt.Sprintf("This change of a %s deletes data", typeName),
		Detail:   detail,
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

// GetProviderSchema has in the descriptions what a removed line does (describeRemovals). Here, and not in
// the schemas: a plan or an apply does not need them, and each command starts the provider anew.
func (s *leftOutServer) GetProviderSchema(ctx context.Context, req *tfprotov5.GetProviderSchemaRequest) (*tfprotov5.GetProviderSchemaResponse, error) {
	resp, err := s.GRPCProviderServer.GetProviderSchema(ctx, req)
	if err != nil {
		return resp, err
	}
	resp.ServerCapabilities = planDestroy(resp.ServerCapabilities)
	for name, r := range s.resources {
		if described := resp.ResourceSchemas[name]; described != nil && described.Block != nil {
			r.describeRemovals(described.Block)
		}
	}
	for name := range s.writeOnly {
		if described := resp.ResourceSchemas[name]; described != nil && described.Block != nil {
			s.describeWriteOnly(name, described.Block)
		}
	}
	return resp, nil
}

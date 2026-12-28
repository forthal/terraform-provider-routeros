package routeros

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// thenStartScript runs the script after save, ResourceCreate or ResourceUpdate, when the
// configuration has a launch_trigger.
func thenStartScript(resSchema map[string]*schema.Schema,
	save func(context.Context, map[string]*schema.Schema, *schema.ResourceData, interface{}) diag.Diagnostics,
) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		diags := save(ctx, resSchema, d, m)
		if diags.HasError() {
			return diags
		}

		if d.Get("launch_trigger").(string) != "" {
			startScript(ctx, resSchema, d, m)
		}

		return ResourceRead(ctx, resSchema, d, m)
	}
}

// scriptSourceEqual hides the tabs: RouterOS 7.25 stores each one as four spaces.
func scriptSourceEqual(k, old, new string, d *schema.ResourceData) bool {
	return old == new || old == strings.ReplaceAll(new, "\t", "    ")
}

func startScript(ctx context.Context, s map[string]*schema.Schema, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	// Start the script.
	var resUrl = &URL{
		Path: s[MetaResourcePath].Default.(string),
	}
	if m.(Client).GetTransport() == TransportREST {
		resUrl.Path += "/run"
	}

	err := m.(Client).SendRequest(crudStart, resUrl, MikrotikItem{Id.String(): d.Id()}, nil)
	if err != nil {
		return diag.FromErr(err)
	}

	return nil
}

package routeros

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// thenRunScript runs the script after a create or an update that gives launch_trigger a new value. An error of
// either is one of the whole change: thenRead then leaves the old value in the state, so the next apply runs the script.
func thenRunScript(resSchema map[string]*schema.Schema, change crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		diags := change(ctx, d, m)
		if diags.HasError() || !d.HasChange("launch_trigger") || d.Get("launch_trigger").(string) == "" {
			return diags
		}
		switch err := runScript(resSchema, d, m.(Client)); {
		case err == nil:
		case noAnswer(err) && !dialError(err):
			// Over the API RouterOS stops the script when the connection ends. Over REST it goes on without the client,
			// for 60 seconds in all (measured on 7.24.8, 7.25.3 and 7.26rc4).
			diags = append(diags, diag.Errorf("the router did not answer in time while it ran the script. The script may "+
				"still be running, or RouterOS may have stopped it before its end, and the next apply runs it again. "+
				"The description of launch_trigger says how to run one that takes long: %v", err)...)
		default:
			diags = append(diags, diag.Errorf("the script is on the router, and running it failed: %v", err)...)
		}
		return diags
	}
}

// scriptSourceEqual hides the tabs: RouterOS 7.25 stores each one as four spaces.
func scriptSourceEqual(k, old, new string, d *schema.ResourceData) bool {
	return old == new || old == strings.ReplaceAll(new, "\t", "    ")
}

func runScript(s map[string]*schema.Schema, d *schema.ResourceData, c Client) error {
	path := s[MetaResourcePath].Default.(string)
	if c.GetTransport() == TransportREST {
		path += apiMethodName[crudRun]
	}
	return c.SendRequest(crudRun, &URL{Path: path}, MikrotikItem{Id.String(): d.Id()}, nil)
}

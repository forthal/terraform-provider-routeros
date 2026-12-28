package routeros

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// xfrmTurnOnDiff replaces an interface that goes on again. RouterOS 7.25.3 and 7.26rc4 turn it on in place, and then
// refuse to turn it off or to remove it until the router starts again (failure: interface is currently in use). Only the
// first time since that start does no harm, and nobody can see whether it is the first. One that is off can be removed. A
// value that is not known yet can turn it on, and the apply cannot replace what the plan was to change.
func xfrmTurnOnDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	if d.Id() == "" || !d.HasChange(KeyDisabled) {
		return nil
	}
	if wasOff, _ := d.GetChange(KeyDisabled); wasOff.(bool) {
		return d.ForceNew(KeyDisabled)
	}
	return nil
}

// explainXfrmInUse adds to an answer of RouterOS what to do. It is the same one for two reasons, on 7.25.3 and 7.26rc4: a
// policy works on the interface, until the policy is removed, or the interface was turned on again or got another MTU while
// it was on, until the router starts again.
func explainXfrmInUse(write func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		diags := write(ctx, d, m)
		for i := range diags {
			if diags[i].Severity == diag.Error && strings.Contains(diags[i].Summary, "interface is currently in use") {
				diags[i].Detail = "RouterOS does not turn off or remove an xfrm interface while an IPsec policy of its policy group works on it. " +
					"Remove the policy first; a policy with replace_triggered_by, as in the example of the documentation, goes " +
					"before the interface is replaced. Without such a policy, the interface was turned on again or got another " +
					"MTU on the router, outside of Terraform: restart the router, and apply again."
			}
		}
		return diags
	}
}

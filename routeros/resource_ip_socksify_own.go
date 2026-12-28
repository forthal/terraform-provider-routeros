package routeros

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// updateSocksify writes a change. RouterOS uses the new values only after the service was off, so one that is on and
// stays on gets them together with disabled=yes, and is turned on with a second write. In that order no error leaves a
// service that runs with the old values while the router shows the new ones, which no plan would find: after the first
// write failed nothing is changed, and after the second the service is off.
func updateSocksify(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if d.HasChange(KeyDisabled) || d.Get(KeyDisabled).(bool) || !d.HasChangesExcept(KeyComment, KeyName) {
			return ResourceUpdate(ctx, s, d, m)
		}
		if err := d.Set(KeyDisabled, true); err != nil {
			return diag.FromErr(err)
		}
		diags := ResourceUpdate(ctx, s, d, m)
		if diags.HasError() {
			d.Partial(true) // the state must not have the values that were not written
			return diags
		}
		item := MikrotikItem{KeyDisabled: BoolToMikrotikJSON(false)}
		if _, err := UpdateItem(&ItemId{Id, d.Id()}, GetMetadata(s).Path, item, m.(Client)); err != nil {
			return append(diags, diag.Diagnostic{
				Severity: diag.Error,
				Summary:  fmt.Sprintf("the service %s has its new values and is off now, as turning it on again failed: %v", d.Get(KeyName), err),
				Detail: "The next apply turns it on when the configuration has disabled = false. Without that line the plan shows no change: " +
					"add the line, or turn the service on by hand with /ip/socksify/enable.",
			})
		}
		return append(diags, diag.FromErr(d.Set(KeyDisabled, false))...)
	}
}

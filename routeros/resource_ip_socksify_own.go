package routeros

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// updateSocksify writes a change, and turns a service that was on and stays on off and on again: RouterOS uses the new
// values only then. After an error in between the service is off, and the next plan turns it on.
func updateSocksify(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		diags := ResourceUpdate(ctx, s, d, m)
		if diags.HasError() || d.HasChange(KeyDisabled) || d.Get(KeyDisabled).(bool) || !d.HasChangesExcept(KeyComment, KeyName) {
			return diags
		}
		path := GetMetadata(s).Path
		for _, off := range []bool{true, false} {
			item := MikrotikItem{KeyDisabled: BoolToMikrotikJSON(off)}
			if _, err := UpdateItem(&ItemId{Id, d.Id()}, path, item, m.(Client)); err != nil {
				return append(diags, diag.FromErr(fmt.Errorf(
					"the service has its new values, and turning it off and on for them ended with an error: %w", err))...)
			}
		}
		return diags
	}
}

package routeros

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// updateVrf turns a VRF off before it renames it. In one write RouterOS keeps the old name for itself: no VRF that
// is on can have it again, also after the VRF is removed, and no menu shows why (measured on 7.24.8, 7.25.3 and
// 7.26rc4, over REST and the API: TestAccIpVrfOldName).
//
// This order also gives a VRF a name that RouterOS keeps already, which it refuses only for one that is on. After an
// error in the second write the VRF is off, as the configuration says, and the state has that and the old value of
// the others. Only interfaces has its new value there until the read before the next plan: for a set the SDK returns
// what was planned. That plan then shows all that is left. With safe_mode the state stays as it was (keepUndoneState)
// until the same read, and without it the next apply does both writes again.
func updateVrf(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		wasOff, off := d.GetChange(KeyDisabled)
		if !d.HasChange(KeyName) || wasOff.(bool) || !off.(bool) {
			return ResourceUpdate(ctx, s, d, m)
		}
		turnOff := MikrotikItem{KeyDisabled: BoolToMikrotikJSON(true)}
		if _, err := UpdateItem(&ItemId{Id, d.Id()}, GetMetadata(s).Path, turnOff, m.(Client)); err != nil {
			d.Partial(true)
			return diag.FromErr(err)
		}
		diags := ResourceUpdate(ctx, s, d, m)
		if !diags.HasError() {
			return diags
		}
		for name := range s {
			if name == KeyDisabled || reMetadataFields.MatchString(name) {
				continue
			}
			old, _ := d.GetChange(name)
			if err := d.Set(name, old); err != nil {
				diags = append(diags, diag.FromErr(err)...)
			}
		}
		diags[0].Summary = fmt.Sprintf("the VRF was turned off, and then the write of its new name and its other values ended with an error: %s",
			diags[0].Summary)
		return diags
	}
}

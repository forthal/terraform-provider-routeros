package routeros

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// updateVrf renames a VRF that is on before it turns it off. In one write RouterOS keeps the old name for
// itself: no VRF that is on can have it again, also after the VRF is removed, and no menu shows why (measured on
// 7.24.8, 7.25.3 and 7.26rc4, over REST and the API: TestAccIpVrfOldName).
//
// The name goes first, and alone. A name that RouterOS refuses then changes nothing, and new interfaces never
// join a VRF that is still on. After an error in the second write the old name comes back, as the VRF is still
// on, and what refers to it was not updated either. The state stays as it was in each case: with it the next
// apply takes the same two steps, also without a refresh.
func updateVrf(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		wasOff, off := d.GetChange(KeyDisabled)
		if !d.HasChange(KeyName) || wasOff.(bool) || !off.(bool) {
			return ResourceUpdate(ctx, s, d, m)
		}
		before, after := d.GetChange(KeyName)
		rename := func(name interface{}) error {
			_, err := UpdateItem(&ItemId{Id, d.Id()}, GetMetadata(s).Path, MikrotikItem{KeyName: name.(string)}, m.(Client))
			return err
		}
		if err := rename(after); err != nil {
			d.Partial(true)
			return diag.FromErr(err)
		}
		diags := ResourceUpdate(ctx, s, d, m)
		if !diags.HasError() {
			return diags
		}
		d.Partial(true)
		failed := errors.New(diags[0].Summary)
		if err := rename(before); err != nil {
			return diag.FromErr(fmt.Errorf("the VRF got its new name %q, and the write that turns it off ended with an error. "+
				"The old name %q could not be put back: %w", after, before, errors.Join(failed, err)))
		}
		return diag.FromErr(fmt.Errorf("the VRF has its old name %q again, as the write that turns it off ended with an error: %w", before, failed))
	}
}

package routeros

import (
	"context"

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

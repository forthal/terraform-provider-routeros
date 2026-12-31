package routeros

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// removeAfter does something with an item before it removes it.
func removeAfter(s map[string]*schema.Schema, prepare func(id *ItemId, c Client) error) schema.DeleteContextFunc {
	remove := DefaultDelete(s)
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		metadata := GetMetadata(s)
		id, err := dynamicIdLookup(metadata.IdType, metadata.Path, m.(Client), d)
		if err == nil {
			err = prepare(&ItemId{Id, id}, m.(Client))
		}
		// One that is gone already is for the removal itself to tell.
		if err != nil && err != errorNoLongerExists {
			return diag.FromErr(err)
		}
		return remove(ctx, d, m)
	}
}

// turnOffAndRemove turns the item off before it removes it. RouterOS does not remove a registration authority that waits
// for an answer of its server, and part of it starts again (7.24.8, 7.25.3 and 7.26rc4): action timed out. One that is off
// is gone at once.
func turnOffAndRemove(s map[string]*schema.Schema) schema.DeleteContextFunc {
	return removeAfter(s, func(id *ItemId, c Client) error {
		_, err := UpdateItem(id, s[MetaResourcePath].Default.(string), MikrotikItem{"disabled": "yes"}, c)
		return err
	})
}

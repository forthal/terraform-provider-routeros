package routeros

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// containerMountsRead reads a mount by its .id. State written by earlier
// versions of the provider holds the mount's name (now its list) as the ID:
// the mount of that list with the same dst takes over, so it is not created
// a second time.
func containerMountsRead(s map[string]*schema.Schema) schema.ReadContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if id := d.Id(); id != "" && !strings.HasPrefix(id, "*") {
			items, err := ReadItemsFiltered([]string{"list=" + id}, GetMetadata(s).Path, m.(Client))
			if err != nil {
				return diag.FromErr(err)
			}
			dst := d.Get("dst").(string)
			for _, item := range *items {
				if dst == "" || item["dst"] == dst {
					d.SetId(item.GetID(Id))
					break
				}
			}
		}
		return ResourceRead(ctx, s, d, m)
	}
}

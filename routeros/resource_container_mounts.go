package routeros

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// https://help.mikrotik.com/docs/display/ROS/Container#Container-Addenvironmentvariablesandmounts(optional)
func ResourceContainerMounts() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/container/mounts"),
		MetaId:           PropId(Id),

		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		"name": {
			Type:     schema.TypeString,
			Required: true,
			Description: "Name of the mount list (RouterOS `list`); a container uses the lists named in its " +
				"`mounts`. Several mounts can share a list.",
		},
		"mode": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			Description:  "Access of the container to the mount: `rw` (read-write) or `ro` (read-only).",
			ValidateFunc: validation.StringInSlice([]string{"rw", "ro", "ro,noexec", "rw,noexec"}, false),
		},
		"src": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Specifies source path of the mount, which points to a RouterOS location",
		},
		"dst": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Specifies destination path of the mount, which points to defined location in container",
		},
	}

	return &schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   containerMountsRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}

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

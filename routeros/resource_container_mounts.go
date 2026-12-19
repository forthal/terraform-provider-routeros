package routeros

import (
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
			ValidateFunc: validation.StringInSlice([]string{"rw", "ro"}, false),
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
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}

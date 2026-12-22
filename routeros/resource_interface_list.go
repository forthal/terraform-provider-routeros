package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func ResourceInterfaceList() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/list"),
		MetaId:           PropId(Id),

		"builtin": {
			Type:     schema.TypeBool,
			Computed: true,
		},
		"comment": PropCommentRw,
		"dynamic": PropDynamicRo,
		"exclude": {
			Type:        schema.TypeSet,
			Optional:    true,
			Elem:        ListElem(),
			Description: "Interface lists whose members are left out of this list.",
		},
		"include": {
			Type:        schema.TypeSet,
			Optional:    true,
			Elem:        ListElem(),
			Description: "Interface lists whose members this list includes.",
		},
		"name": PropNameForceNewRw,
	}

	return upgradeStringsToLists(&schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    ResourceInterfaceListV0().CoreConfigSchema().ImpliedType(),
				Upgrade: stateMigrationNameToId(resSchema[MetaResourcePath].Default.(string)),
				Version: 0,
			},
		},

		Schema: resSchema,
	}, "exclude", "include")
}

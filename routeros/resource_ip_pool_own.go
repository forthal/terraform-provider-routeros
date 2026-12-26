package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// resourceIPPoolStateUpgraders replaces the name, which version 0 had as the ID, by .id.
func resourceIPPoolStateUpgraders(resSchema map[string]*schema.Schema) []schema.StateUpgrader {
	return []schema.StateUpgrader{
		{
			Type:    ResourceIPPoolV0().CoreConfigSchema().ImpliedType(),
			Upgrade: stateMigrationNameToId(resSchema[MetaResourcePath].Default.(string)),
			Version: 0,
		},
	}
}

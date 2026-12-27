package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func resourceCapsManChannelStateUpgraders(resSchema map[string]*schema.Schema) []schema.StateUpgrader {
	return []schema.StateUpgrader{
		{
			Type:    ResourceCapsManChannelV0().CoreConfigSchema().ImpliedType(),
			Upgrade: stateMigrationNameToId(resSchema[MetaResourcePath].Default.(string)),
			Version: 0,
		},
		{
			Type:    ResourceCapsManChannelV1().CoreConfigSchema().ImpliedType(),
			Upgrade: stateMigrationScalarToList("frequency", "secondary_frequency"),
			Version: 1,
		},
	}
}

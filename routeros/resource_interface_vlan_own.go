package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func resourceInterfaceVlanStateUpgraders(resSchema map[string]*schema.Schema) []schema.StateUpgrader {
	return []schema.StateUpgrader{
		{
			Type:    ResourceInterfaceVlanV0().CoreConfigSchema().ImpliedType(),
			Upgrade: stateMigrationNameToId(resSchema[MetaResourcePath].Default.(string)),
			Version: 0,
		},
	}
}

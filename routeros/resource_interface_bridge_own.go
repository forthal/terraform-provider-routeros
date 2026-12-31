package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func resourceInterfaceBridgeStateUpgraders(resSchema map[string]*schema.Schema) []schema.StateUpgrader {
	return []schema.StateUpgrader{
		{
			Type:    ResourceInterfaceBridgeV0().CoreConfigSchema().ImpliedType(),
			Upgrade: stateMigrationNameToId(resSchema[MetaResourcePath].Default.(string)),
			Version: 0,
		},
	}
}

package routeros

import "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

func upgradeIPPool(resSchema map[string]*schema.Schema) []schema.StateUpgrader {
	return []schema.StateUpgrader{{
		Type:    ResourceIPPoolV0().CoreConfigSchema().ImpliedType(),
		Upgrade: stateMigrationNameToId(resSchema[MetaResourcePath].Default.(string)),
		Version: 0,
	}}
}

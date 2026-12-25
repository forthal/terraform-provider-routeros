package routeros

import "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

func upgradeRadius() []schema.StateUpgrader {
	return []schema.StateUpgrader{{
		Type:    ResourceRadiusV0().CoreConfigSchema().ImpliedType(),
		Upgrade: stateMigrationScalarToList("service"),
		Version: 0,
	}}
}

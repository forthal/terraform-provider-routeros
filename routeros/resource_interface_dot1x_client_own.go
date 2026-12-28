package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func resourceInterfaceDot1xClientStateUpgraders() []schema.StateUpgrader {
	return []schema.StateUpgrader{
		{
			Type:    ResourceInterfaceDot1xClientV0().CoreConfigSchema().ImpliedType(),
			Upgrade: stateMigrationScalarToList("eap_methods"),
			Version: 0,
		},
	}
}

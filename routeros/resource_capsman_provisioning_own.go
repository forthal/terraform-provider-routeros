package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func resourceCapsManProvisioningStateUpgraders() []schema.StateUpgrader {
	return []schema.StateUpgrader{
		{
			Type:    ResourceCapsManProvisioningV0().CoreConfigSchema().ImpliedType(),
			Upgrade: stateMigrationScalarToList("hw_supported_modes", "ip_address_ranges", "slave_configurations"),
			Version: 0,
		},
	}
}

package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// removedFromConfig tells whether an update removes an attribute: the state has
// a value, also a false or 0, and the configuration and the plan have none.
func removedFromConfig(d *schema.ResourceData, name string) bool {
	state, config, plan := d.GetRawState(), d.GetRawConfig(), d.GetRawPlan()
	if d.Id() == "" || d.IsNewResource() || state.IsNull() || config.IsNull() || plan.IsNull() ||
		!config.IsKnown() || !plan.IsKnown() {
		return false
	}
	return !state.GetAttr(name).IsNull() && config.GetAttr(name).IsNull() && plan.GetAttr(name).IsNull()
}

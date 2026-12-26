package routeros

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// losesProtection tells, in a CustomizeDiff of the settings of a service, whether the plan clears a text that
// protects the service, and leaves the service on: the line was removed, or the configuration of what was imported
// never had it. on is the yes or no that runs the service, with a removal that shows in the plan. It is on if the
// configuration says so, or if only the router does: when on is removed, too, both go in one write. What the
// configuration does not know yet is not lost: the apply plans again.
func losesProtection(d *schema.ResourceDiff, m interface{}, path, protection, on string) (bool, error) {
	config := d.GetRawConfig()
	if !config.IsKnown() || config.IsNull() || !config.GetAttr(protection).IsNull() {
		return false, nil
	}
	// Nobody clears the asterisks of a user who may not see the value (leaveHidden).
	if old, _ := d.GetChange(protection); old.(string) == "" || isHidden(old) {
		return false, nil
	}
	if v := config.GetAttr(on); !v.IsKnown() {
		return false, nil
	} else if !v.IsNull() {
		return v.True(), nil
	}
	if state := d.GetRawState(); !state.IsNull() && !state.GetAttr(on).IsNull() {
		return false, nil
	}
	item, ok, err := readForDiff(m, path, on)
	return ok && BoolFromMikrotikJSON(item[SnakeToKebab(on)]), err
}

// readForDiff reads the settings of a menu for a value that the configuration does not have. Without a client, as
// before the provider is configured, there is no router to ask, and ok is false.
func readForDiff(m interface{}, path, name string) (item MikrotikItem, ok bool, err error) {
	c, ok := m.(Client)
	if !ok {
		return nil, false, nil
	}
	item = MikrotikItem{}
	if err := c.SendRequest(crudRead, &URL{Path: path}, nil, &item); err != nil {
		return nil, false, fmt.Errorf("reading %s of %s, which the configuration does not have: %w", name, path, err)
	}
	return item, true, nil
}

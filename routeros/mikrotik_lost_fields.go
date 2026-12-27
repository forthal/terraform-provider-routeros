package routeros

import (
	"fmt"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// lostFields are the fields of a menu of settings that RouterOS clears with every write that does not have them. So
// the provider sends them with every write (keepLostFields). TestAccToolSmsAllowedNumber asked 7.24.8, 7.25.3 and
// 7.26rc4: after a write of any other field alone, nobody was in the list of who can run scripts by SMS.
var lostFields = map[string][]string{
	"/tool/sms": {"allowed-number"},
}

// keepLostFields adds to a write what RouterOS would clear without it: the value that the router has now, and not the
// one of the state, as somebody can have changed it since. A field that the write sets or clears stays as it is.
func keepLostFields(item MikrotikItem, path string, c Client) error {
	var missing []string
	for _, field := range lostFields[path] {
		_, set := item[field]
		_, unset := item["!"+field]
		if !set && !unset {
			missing = append(missing, field)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	now := MikrotikItem{}
	if err := c.SendRequest(crudRead, &URL{Path: path}, nil, &now); err != nil {
		return fmt.Errorf("nothing was written, as RouterOS would clear %v of %s, and reading it failed: %w", missing, path, err)
	}
	for _, field := range missing {
		if now[field] != "" {
			item[field] = now[field]
		}
	}
	return nil
}

// sentOnChange are attributes that are written only by the first apply, with a new value and to another item, and not with
// every change of another attribute. After a write that failed the state has the old value, so the next apply sends the new one again.
// Three wrong PINs lock a SIM card, and nobody has measured whether RouterOS tries the PIN again when it is written again.
// /tool/sms keeps the PIN through a write without it (TestAccToolSmsPinStays, on 7.24.8, 7.25.3 and 7.26rc4). Nobody has
// asked that of /interface/lte.
// Another YAML text for an app deletes its data (7.25.3), and replaces the resource, so no update has one. The text of the
// state can be another one than that of the router: a login without the policy sensitive does not see that somebody changed it.
var sentOnChange = map[string][]string{
	"/app":           {"yaml"},
	"/interface/lte": {"pin"},
	"/tool/sms":      {"sim_pin"},
}

// dropUnchanged takes those that did not change out of a write, and leaves any other attribute as it is. In a create each
// one is sent, also an empty one, for which HasChange is false: the router can have another. So it is when the ID is not
// that of the state: the name of an LTE interface in the configuration selects the item, and another modem has no PIN yet.
func dropUnchanged(item MikrotikItem, path string, d *schema.ResourceData) {
	if len(sentOnChange[path]) == 0 {
		return
	}
	state := d.GetRawState()
	if d.IsNewResource() || state.IsNull() || !state.IsKnown() || !state.GetAttr("id").RawEquals(cty.StringVal(d.Id())) {
		return
	}
	for _, name := range sentOnChange[path] {
		if !d.HasChange(name) {
			delete(item, SnakeToKebab(name))
		}
	}
}

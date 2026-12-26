package routeros

import (
	"fmt"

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

// sentOnChange are attributes of a menu of settings that are written only with a new value, and not with every change of
// another one. Three wrong PINs lock a SIM card, and nobody has measured whether RouterOS tries the PIN again when it is
// written again. It keeps the PIN through a write without it (TestAccToolSmsPinStays, on 7.24.8, 7.25.3 and 7.26rc4).
var sentOnChange = map[string][]string{
	"/tool/sms": {"sim_pin"},
}

// dropUnchanged takes those that did not change out of an update.
func dropUnchanged(item MikrotikItem, path string, d *schema.ResourceData) {
	if d.Id() == "" || d.IsNewResource() {
		return
	}
	for _, name := range sentOnChange[path] {
		if !d.HasChange(name) {
			delete(item, SnakeToKebab(name))
		}
	}
}

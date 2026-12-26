package routeros

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// deleteSocks turns the server off. The other values stay on the router, as those of
// each menu of settings.
func deleteSocks(s map[string]*schema.Schema) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		path := s[MetaResourcePath].Default.(string)
		if m.(Client).GetTransport() == TransportREST {
			path += "/set"
		}
		if err := m.(Client).SendRequest(crudPost, &URL{Path: path}, MikrotikItem{"enabled": "no"}, nil); err != nil {
			return diag.FromErr(err)
		}
		return SystemResourceDelete(ctx, s, d, m)
	}
}

// socksDiff refuses the plans after which the server lets in clients that the configuration seems to refuse.
func socksDiff(ctx context.Context, d *schema.ResourceDiff, m interface{}) error {
	if config := d.GetRawConfig(); !config.IsKnown() || config.IsNull() {
		return nil
	}
	if err := socksPasswordRemoved(d, m); err != nil {
		return err
	}
	return socksPasswordDiff(d, m)
}

// readSocks reads the settings of the server for a value that the configuration does not have. Without a client,
// as before the provider is configured, there is no router to ask, and ok is false.
func readSocks(m interface{}, name string) (item MikrotikItem, ok bool, err error) {
	c, ok := m.(Client)
	if !ok {
		return nil, false, nil
	}
	item = MikrotikItem{}
	if err := c.SendRequest(crudRead, &URL{Path: "/ip/socks"}, nil, &item); err != nil {
		return nil, false, fmt.Errorf("reading %s of the SOCKS server, which the configuration does not have: %w", name, err)
	}
	return item, true, nil
}

// socksPasswordRemoved refuses a plan that clears auth_method = "password" and leaves the server on, as it asks nobody
// for a password then: the line was removed, or the configuration of an imported server never had it. It is an error
// and no warning, as the SDK has none for a CustomizeDiff, and "password" -> null in the plan does not say that. Who
// wants such a server writes "none". The server is on if the configuration says so, or if only the router does: an
// enabled that is removed turns it off in the same write.
func socksPasswordRemoved(d *schema.ResourceDiff, m interface{}) error {
	config := d.GetRawConfig()
	if old, _ := d.GetChange("auth_method"); old.(string) != "password" || !config.GetAttr("auth_method").IsNull() {
		return nil
	}
	switch enabled := config.GetAttr("enabled"); {
	case !enabled.IsKnown(): // the apply plans again
		return nil
	case !enabled.IsNull():
		if enabled.False() {
			return nil
		}
	default:
		if state := d.GetRawState(); !state.IsNull() && !state.GetAttr("enabled").IsNull() {
			return nil // removed, too
		}
		item, ok, err := readSocks(m, "enabled")
		if err != nil || !ok || !BoolFromMikrotikJSON(item["enabled"]) {
			return err
		}
	}
	return fmt.Errorf("the router has auth_method = \"password\", and the configuration does not, so the apply would remove it while "+
		"the server stays on: it would let in everybody whom no rule refuses, without a password. Set auth_method = \"none\" if "+
		"that is what you want. Otherwise write auth_method = \"password\" and version = \"5\", or turn the server off with "+
		"enabled = false. %s", destroyRefused)
}

// socksPasswordDiff refuses a plan after which the server has auth-method=password with version 4.
// SOCKS 4 has no passwords, and the manual asks for version 5, but RouterOS takes the two together
// without an error (7.24.8, 7.25.3 and 7.26rc4): the user would believe that the server asks for one.
// Version 4 is the default, so it is what a server gets, too, when nobody says the version. A
// value that the configuration does not have is the one of the router, unless the plan clears it.
func socksPasswordDiff(d *schema.ResourceDiff, m interface{}) error {
	config := d.GetRawConfig()
	auth, version := config.GetAttr("auth_method"), config.GetAttr("version")
	if auth.IsNull() && version.IsNull() || !auth.IsKnown() || !version.IsKnown() { // the apply plans again
		return nil
	}
	// after returns what the router has after the apply, and what to say of a value that is not in the configuration.
	after := func(name string, v cty.Value, cleared string) (value, from string, err error) {
		if !v.IsNull() {
			return v.AsString(), "", nil
		}
		if old, _ := d.GetChange(name); old.(string) != "" {
			return cleared, fmt.Sprintf(" Without %s in the configuration, the router gets its default, %s.", name, cleared), nil
		}
		item, ok, err := readSocks(m, name)
		if err != nil || !ok {
			return "", "", err
		}
		value = item[SnakeToKebab(name)]
		return value, fmt.Sprintf(" The configuration has no %s, and the router has %s.", name, value), nil
	}
	method, methodFrom, err := after("auth_method", auth, "none")
	if err != nil || method != "password" {
		return err
	}
	number, numberFrom, err := after("version", version, "4")
	if err != nil || number != "4" {
		return err
	}
	return fmt.Errorf("auth_method = \"password\" needs version = \"5\": SOCKS 4 has no passwords, so the server may let in "+
		"clients without one.%s%s Set version = \"5\", or auth_method = \"none\" for a server without passwords. %s",
		methodFrom, numberFrom, destroyRefused)
}

// validateSocksRate refuses a limit of 0: RouterOS takes it for no limit and reports none,
// so each plan would have it again. Nobody has measured what it makes of a 0 for one of the
// two directions, so that is refused, too. The rates of a burst come after the first space.
func validateSocksRate(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	limit, _, _ := strings.Cut(v, " ")
	for part := range strings.SplitSeq(limit, "/") {
		if n, err := ParseBitValues(part); err == nil && n == 0 {
			return nil, []error{fmt.Errorf("%s = %q has a limit of 0, which RouterOS takes for none: give both directions a "+
				"limit, or leave %s out for no limit", k, v, k)}
		}
	}
	return nil, nil
}

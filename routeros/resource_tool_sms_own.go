package routeros

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// smsSecretDiff refuses a plan after which the router receives messages without a secret, unless the configuration says
// secret = "". A message with the secret runs a script, and the manual calls it mandatory. It does not say what a router
// without one does with a command, and nobody has measured it. It is an error, as the SDK has no warning for a
// CustomizeDiff.
func smsSecretDiff(_ context.Context, d *schema.ResourceDiff, m interface{}) error {
	loses, err := losesProtection(d, m, "/tool/sms", "secret", "receive_enabled")
	if err != nil {
		return err
	}
	if !loses {
		return smsSecretMissing(d, m)
	}
	return fmt.Errorf("the router has a secret, and the configuration does not, so the apply would remove it while the router "+
		"goes on receiving messages: a message could then run a script without it. Set secret = \"\" if that is what you want. "+
		"Otherwise write the secret, or set receive_enabled = false. %s", destroyRefused)
}

// smsSecretMissing refuses receive_enabled = true without a secret in the configuration and on the router. Otherwise one
// apply could remove the secret with receive_enabled, and the next one turn that on again.
func smsSecretMissing(d *schema.ResourceDiff, m interface{}) error {
	config := d.GetRawConfig()
	if !config.IsKnown() || config.IsNull() || !config.GetAttr("secret").IsNull() {
		return nil
	}
	if on := config.GetAttr("receive_enabled"); !on.IsKnown() || on.IsNull() || on.False() {
		return nil
	}
	item, ok, err := readForDiff(m, "/tool/sms", "secret")
	switch {
	case err != nil || !ok:
		return err
	case isHidden(item["secret"]):
		return fmt.Errorf("receive_enabled = true needs a secret, and the configuration has none. Whether the router has one is hidden from "+
			"the user of the provider: write the secret, or give the user the policy sensitive. Set secret = \"\" to receive messages without "+
			"one. %s", destroyRefused)
	case item["secret"] == "":
		return fmt.Errorf("receive_enabled = true needs a secret, and neither the configuration nor the router has one: a message could run a "+
			"script without it. Write the secret, or set secret = \"\" if that is what you want. %s", destroyRefused)
	}
	return nil
}

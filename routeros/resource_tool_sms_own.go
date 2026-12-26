package routeros

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// smsSecretDiff refuses a plan that clears the secret, and leaves the router receiving messages. A message with the
// secret runs a script, and the manual calls it mandatory. It does not say what a router without one does with a
// command, and nobody has measured it. It is an error, as the SDK has no warning for a CustomizeDiff.
func smsSecretDiff(_ context.Context, d *schema.ResourceDiff, m interface{}) error {
	loses, err := losesProtection(d, m, "/tool/sms", "secret", "receive_enabled")
	if err != nil || !loses {
		return err
	}
	return fmt.Errorf("the router has a secret, and the configuration does not, so the apply would remove it while the router "+
		"goes on receiving messages: a message could then run a script without it. Set secret = \"\" if that is what you want. "+
		"Otherwise write the secret, or set receive_enabled = false. %s", destroyRefused)
}

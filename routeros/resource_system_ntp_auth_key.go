package routeros

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// ntpKeyTimeout is how long a new key may be unknown. RouterOS 7.24.8, 7.25.3 and 7.26rc4 took its number after 2 s,
// and refused it right after the key was added.
const (
	ntpKeyTimeout = 10 * time.Second
	ntpKeyPause   = 500 * time.Millisecond
)

// waitForNtpKey tries a create or an update again while RouterOS does not know the number in auth_key. A key that the
// same apply has just added would fail it otherwise. RouterOS refused all of the command then, so nothing is there twice.
func waitForNtpKey(r *schema.Resource) *schema.Resource {
	return waitForNtpKeyUpTo(r, ntpKeyTimeout)
}

func waitForNtpKeyUpTo(r *schema.Resource, timeout time.Duration) *schema.Resource {
	unknown := func(problem diag.Diagnostic) bool {
		return problem.Severity == diag.Error && strings.Contains(problem.Summary, "input does not match any value of auth-key")
	}
	wait := func(send func(context.Context, *schema.ResourceData, any) diag.Diagnostics) func(context.Context, *schema.ResourceData, any) diag.Diagnostics {
		// Not retry.RetryContext: it returns before a send that takes long has ended, and what that did would be lost.
		return func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
			for end := time.Now().Add(timeout); ; {
				diags := send(ctx, d, m)
				i := slices.IndexFunc(diags, unknown)
				if i < 0 {
					return diags
				}
				if !time.Now().Before(end) {
					diags[i].Detail = fmt.Sprintf("RouterOS has no such key in /system/ntp/key, or did not know it after %s. "+
						"auth_key is the key_id of a routeros_system_ntp_key: name it as routeros_system_ntp_key.<name>.key_id, so that "+
						"Terraform adds the key first.", timeout)
					return diags
				}
				select {
				case <-ctx.Done():
					return diags
				case <-time.After(ntpKeyPause):
				}
			}
		}
	}
	r.CreateContext, r.UpdateContext = wait(r.CreateContext), wait(r.UpdateContext)
	return r
}

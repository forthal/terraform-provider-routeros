package routeros

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// ntpKeyTimeout is how long a new key may be unknown. RouterOS 7.24.8, 7.25.3 and 7.26rc4 took its number after 2 s,
// and refused it right after the key was added.
const ntpKeyTimeout = 10 * time.Second

// waitForNtpKey tries a create or an update again while RouterOS does not know the number in auth_key. A key that the
// same apply has just added would fail it otherwise. RouterOS refused all of the command then, so nothing is there twice.
func waitForNtpKey(r *schema.Resource) *schema.Resource {
	return waitForNtpKeyUpTo(r, ntpKeyTimeout)
}

func waitForNtpKeyUpTo(r *schema.Resource, timeout time.Duration) *schema.Resource {
	wait := func(send func(context.Context, *schema.ResourceData, any) diag.Diagnostics) func(context.Context, *schema.ResourceData, any) diag.Diagnostics {
		return func(ctx context.Context, d *schema.ResourceData, m any) (diags diag.Diagnostics) {
			_ = retry.RetryContext(ctx, timeout, func() *retry.RetryError {
				diags = send(ctx, d, m)
				for i, problem := range diags {
					if problem.Severity == diag.Error && strings.Contains(problem.Summary, "input does not match any value of auth-key") {
						diags[i].Detail = fmt.Sprintf("RouterOS has no such key in /system/ntp/key, or did not know it after %s. "+
							"auth_key is the key_id of a routeros_system_ntp_key: name it as routeros_system_ntp_key.<name>.key_id, so that "+
							"Terraform adds the key first.", timeout)
						return retry.RetryableError(errors.New(problem.Summary))
					}
				}
				return nil
			})
			return diags // of the last try
		}
	}
	r.CreateContext, r.UpdateContext = wait(r.CreateContext), wait(r.UpdateContext)
	return r
}

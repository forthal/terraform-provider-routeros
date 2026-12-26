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

// referenceTimeout is how long a new item may be unknown to the field of another one that names it. RouterOS 7.24.8,
// 7.25.3 and 7.26rc4 refused the number of an NTP key right after the key was added, and took it after 2 s.
const (
	referenceTimeout = 10 * time.Second
	referencePause   = 500 * time.Millisecond
)

// waitForReference tries a create or an update again while RouterOS does not know the value of a field, which is from an
// item of menu. An item that the same apply has just added would fail it otherwise. RouterOS refused all of the command
// then, so nothing is there twice. Where a field needs it, the probe has seen (late= in tools/schema_changes/added).
func waitForReference(r *schema.Resource, field, menu string) *schema.Resource {
	return waitForReferenceUpTo(r, field, menu, referenceTimeout)
}

func waitForReferenceUpTo(r *schema.Resource, field, menu string, timeout time.Duration) *schema.Resource {
	unknown := func(problem diag.Diagnostic) bool {
		return problem.Severity == diag.Error && strings.Contains(problem.Summary, "input does not match any value of "+field)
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
					diags[i].Detail = fmt.Sprintf("RouterOS has no such item in %s, or did not know it after %s. Give %s as "+
						"a reference to the resource that adds the item, so that Terraform adds it first.", menu, timeout, KebabToSnake(field))
					return diags
				}
				select {
				case <-ctx.Done():
					return diags
				case <-time.After(referencePause):
				}
			}
		}
	}
	r.CreateContext, r.UpdateContext = wait(r.CreateContext), wait(r.UpdateContext)
	return r
}

package routeros

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// updateSocksify writes a change. RouterOS uses the new values only after the service was off, so one that is on and
// stays on gets them together with disabled=yes, and is turned on with a second write. In that order no error leaves a
// service that runs with the old values while the router shows the new ones, which no plan would find. When the router
// refuses the first write, nothing has changed. When its answer is lost, or the second write fails, the service can have
// the new values and be off, and without a line for disabled no plan would find that either: the error says it.
func updateSocksify(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if d.HasChange(KeyDisabled) || d.Get(KeyDisabled).(bool) || !d.HasChangesExcept(KeyComment, KeyName) {
			return ResourceUpdate(ctx, s, d, m)
		}
		if err := d.Set(KeyDisabled, true); err != nil {
			return diag.FromErr(err)
		}
		const turnOn = "The next apply turns it on when the configuration has disabled = false. Without that line the plan shows no change: " +
			"add the line, or turn the service on by hand with /ip/socksify/enable."
		c := &writeWatcher{Client: m.(Client)}
		diags := ResourceUpdate(ctx, s, d, c)
		if diags.HasError() {
			d.Partial(true) // the state must not have the values that were not written
			if c.mayHaveWritten() {
				diags = append(diags, diag.Diagnostic{
					Severity: diag.Error,
					Summary: fmt.Sprintf("the service %s may have its new values and be off now, as the router can have taken the change before the error",
						d.Get(KeyName)),
					Detail: turnOn,
				})
			}
			return diags
		}
		item := MikrotikItem{KeyDisabled: BoolToMikrotikJSON(false)}
		if _, err := UpdateItem(&ItemId{Id, d.Id()}, GetMetadata(s).Path, item, m.(Client)); err != nil {
			off := "is off now"
			if noAnswer(err) && !dialError(err) {
				off = "may be off now"
			}
			return append(diags, diag.Diagnostic{
				Severity: diag.Error,
				Summary:  fmt.Sprintf("the service %s has its new values and %s, as turning it on again failed: %v", d.Get(KeyName), off, err),
				Detail:   turnOn,
			})
		}
		return append(diags, diag.FromErr(d.Set(KeyDisabled, false))...)
	}
}

// writeWatcher remembers how the last write ended, which the diagnostics of an update do not tell.
type writeWatcher struct {
	Client
	sent bool
	err  error
}

func (c *writeWatcher) under() Client { return c.Client }

func (c *writeWatcher) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	err := c.Client.SendRequest(method, url, item, result)
	if method != crudRead {
		c.sent, c.err = true, err
	}
	return err
}

// mayHaveWritten is false only when the router refused the write, or never got it.
func (c *writeWatcher) mayHaveWritten() bool {
	return c.sent && (c.err == nil || noAnswer(c.err) && !dialError(c.err))
}

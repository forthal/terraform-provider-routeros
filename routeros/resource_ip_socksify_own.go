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
//
// RouterOS finds what listens on the port by the name that the service had when it was turned on. It closes that only when a
// service with this name goes off or is removed (7.24.8, 7.25.3 and 7.26rc4). Under a new name the old one would listen for
// ever, also after a removal. So a service that is on goes off under its old name first, in a write of its own. When somebody
// else has renamed the service, it is the new name that still listens: closeSocksify does that before.
func updateSocksify(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		const turnOn = "The next apply turns it on when the configuration has disabled = false. Without that line no apply does: " +
			"add the line, or turn the service on by hand with /ip/socksify/enable."
		wasOff, _ := d.GetChange(KeyDisabled)
		old, _ := d.GetChange(KeyName)
		staysOff, renamed := d.Get(KeyDisabled).(bool), d.HasChange(KeyName)
		write := func(disabled bool) error {
			item := MikrotikItem{KeyDisabled: BoolToMikrotikJSON(disabled)}
			_, err := UpdateItem(&ItemId{Id, d.Id()}, GetMetadata(s).Path, item, m.(Client))
			return err
		}
		mayBeDone := func(err error) bool { return noAnswer(err) && !dialError(err) }
		detail := turnOn
		if staysOff {
			detail = ""
		}

		if renamed {
			if diags := closeSocksify(ctx, GetMetadata(s).Path, d.Get(KeyName).(string), m.(Client)); diags.HasError() {
				d.Partial(true) // the state must not have the values that were not written
				return diags
			}
		}
		turnedOff := false
		if renamed && !wasOff.(bool) {
			if err := write(true); err != nil {
				d.Partial(true)
				if !mayBeDone(err) {
					return diag.FromErr(err)
				}
				return diag.Diagnostics{{
					Severity: diag.Error,
					Summary: fmt.Sprintf("the service %s still has its old values and may be off now, as the router can have turned it off for its new name "+
						"before the error: %v", old, err),
					Detail: detail,
				}}
			}
			turnedOff = true
		}
		if staysOff || !renamed && (d.HasChange(KeyDisabled) || !d.HasChangesExcept(KeyComment)) {
			diags := ResourceUpdate(ctx, s, d, m)
			if diags.HasError() {
				d.Partial(true)
			}
			return diags
		}

		if err := d.Set(KeyDisabled, true); err != nil {
			return diag.FromErr(err)
		}
		c := &writeWatcher{Client: m.(Client)}
		diags := ResourceUpdate(ctx, s, d, c)
		if diags.HasError() {
			d.Partial(true)
			problem, name := "", old
			switch {
			case turnedOff && c.mayHaveWritten():
				problem = "the service %s is off now, as it was turned off for its new name, and may have its new values, as the router can have " +
					"taken the change before the error"
			case turnedOff:
				problem = "the service %s is off now, as it was turned off for its new name, and still has its old values"
			case c.mayHaveWritten():
				problem, name = "the service %s may have its new values and be off now, as the router can have taken the change before the error", d.Get(KeyName)
			}
			if problem != "" {
				diags = append(diags, diag.Diagnostic{Severity: diag.Error, Summary: fmt.Sprintf(problem, name), Detail: turnOn})
			}
			return diags
		}
		if err := write(false); err != nil {
			off := "is off now"
			if mayBeDone(err) {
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

// closeSocksify closes what still listens under a name that no service has now. RouterOS does that when it adds a service
// with this name that is off, and nothing is ever turned on for it.
func closeSocksify(ctx context.Context, path, name string, c Client) diag.Diagnostics {
	left := func(err error) diag.Diagnostics {
		return diag.Diagnostics{{
			Severity: diag.Error,
			Summary:  fmt.Sprintf("a second service with the name %s, which is off, may be left on the router: %v", name, err),
			Detail: "The provider adds one for a moment before a service gets this name, as RouterOS closes a port that is left open under " +
				"the name then. Remove it by hand in /ip/socksify, and apply again. The settings of the service have not changed, but its port can be closed until the next apply.",
		}}
	}
	res, err := CreateItem(ctx, MikrotikItem{KeyName: name, KeyDisabled: BoolToMikrotikJSON(true)}, path, c)
	if err != nil {
		if noAnswer(err) && !dialError(err) {
			return left(err)
		}
		return diag.FromErr(err)
	}
	if err := DeleteItem(&ItemId{Id, res.GetID(Id)}, path, c); err != nil {
		return left(err)
	}
	return nil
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

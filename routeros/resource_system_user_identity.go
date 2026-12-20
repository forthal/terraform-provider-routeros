package routeros

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// RouterOS hands out the .id of a deleted user or SSH key again: a user created
// after the user with the highest .id was removed and the router rebooted gets
// the same .id, and SSH keys restart their numbering. The .id saved in the state
// can then name a different user or key. The default read would copy that
// object into the state, and the next apply would rename it, set its password
// or delete it.
//
// identityFunc compares the object RouterOS returns for the saved .id with the
// identity saved in the state. It returns why they differ, or "" if they match
// or the state holds no identity yet (an import).
type identityFunc func(d *schema.ResourceData, item MikrotikItem) string

// identityPrior returns the value of key before the planned change, so that a
// planned rename is checked against the old name.
func identityPrior(d *schema.ResourceData, key string) string {
	old, _ := d.GetChange(key)
	s, _ := old.(string)
	return s
}

func userIdentity(d *schema.ResourceData, item MikrotikItem) string {
	if name := identityPrior(d, KeyName); name != "" && item[KeyName] != name {
		return fmt.Sprintf("it is user %q, not %q", item[KeyName], name)
	}
	return ""
}

// RouterOS 7.24 pads the SHA256 fingerprint with '=', 7.25 does not.
func normalizeSshKeyFingerprint(s string) string {
	return strings.TrimRight(s, "=")
}

func sshKeyIdentity(d *schema.ResourceData, item MikrotikItem) string {
	if user := identityPrior(d, "user"); user != "" && item["user"] != user {
		return fmt.Sprintf("it is a key of user %q, not %q", item["user"], user)
	}
	fp := identityPrior(d, "fingerprint")
	if fp != "" && normalizeSshKeyFingerprint(item["fingerprint"]) != normalizeSshKeyFingerprint(fp) {
		return fmt.Sprintf("it is the key %q, not %q", item["fingerprint"], fp)
	}
	return ""
}

// identityLookup reads the object at the saved .id. It returns the object, or
// nil if it no longer exists, and why it is not the saved one, or "" if it is.
func identityLookup(s map[string]*schema.Schema, check identityFunc, d *schema.ResourceData, m interface{}) (MikrotikItem, string, error) {
	path := GetMetadata(s).Path
	res, err := ReadItems(&ItemId{Id, d.Id()}, path, m.(Client))
	if err != nil {
		return nil, "", err
	}
	if len(*res) == 0 {
		return nil, "", nil
	}
	item := (*res)[0]
	if reason := check(d, item); reason != "" {
		return item, fmt.Sprintf("%s %s is not the object in the state: %s", path, d.Id(), reason), nil
	}
	return item, "", nil
}

// The saved object no longer exists, so it is dropped from the state (and
// created again on the next apply) instead of taking over the other object.
func identityGone(d *schema.ResourceData, reason string) diag.Diagnostics {
	d.SetId("")
	return diag.Diagnostics{{
		Severity: diag.Warning,
		Summary:  "RouterOS reused the ID for a different object",
		Detail:   reason + ". The object in the state no longer exists and is removed from it; the other object is left alone.",
	}}
}

// identityRead does what ResourceRead does with the object it has already read.
func identityRead(s map[string]*schema.Schema, check identityFunc) schema.ReadContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, reason, err := identityLookup(s, check, d, m)
		if err != nil {
			return diag.FromErr(err)
		}
		if item == nil {
			d.SetId("")
			return nil
		}
		if reason != "" {
			return identityGone(d, reason)
		}
		d.SetId(item.GetID(Id))
		return MikrotikResourceDataToTerraform(item, s, d)
	}
}

// An update reaches a reused ID only when the plan was made without a refresh
// (or the object changed since), so it stops instead of changing the other object.
//
// When an update returns an error, the SDK saves the planned values in the state
// unless d.Partial is on. A rename that RouterOS refuses would then leave the new
// name in the state, and the next refresh would take the user for another one and
// drop it. So the state keeps its values until the update succeeds.
func identityUpdate(s map[string]*schema.Schema, check identityFunc) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		d.Partial(true)
		_, reason, err := identityLookup(s, check, d, m)
		if err != nil {
			return diag.FromErr(err)
		}
		if reason != "" {
			return diag.Errorf("%s; refresh the state (terraform apply without -refresh=false) to drop the missing object", reason)
		}
		diags := ResourceUpdate(ctx, s, d, m)
		if !diags.HasError() {
			d.Partial(false)
		}
		return diags
	}
}

func identityDelete(s map[string]*schema.Schema, check identityFunc) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		_, reason, err := identityLookup(s, check, d, m)
		if err != nil {
			return diag.FromErr(err)
		}
		if reason != "" {
			return identityGone(d, reason)
		}
		return ResourceDelete(ctx, s, d, m)
	}
}

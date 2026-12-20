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
// identity saved in the state. It returns how they differ, or "" if they match
// or the state holds no identity yet (an import).
type identityFunc func(d *schema.ResourceData, item MikrotikItem) string

// identity says how a resource tells its object from another one at the same .id.
type identity struct {
	check identityFunc
	// ambiguous is set when a mismatch can also be a change made outside
	// Terraform (a user renamed in WinBox), so the read fails with hint instead
	// of dropping the object from the state. A key cannot be changed, so a key
	// that differs is always another one and is dropped.
	ambiguous bool
	hint      string
}

var (
	userIdentityCheck = identity{
		check:     userIdentity,
		ambiguous: true,
		hint: "If the user was renamed outside Terraform, rename it back, or remove it from the state " +
			"(terraform state rm) and import it again under its new name. If RouterOS gave the ID to another " +
			"user after the saved one was deleted, remove the saved user from the state (terraform state rm)",
	}
	sshKeyIdentityCheck = identity{check: sshKeyIdentity}
)

// identityPrior returns the value of key before the planned change, so that a
// planned rename is checked against the old name.
func identityPrior(d *schema.ResourceData, key string) string {
	old, _ := d.GetChange(key)
	s, _ := old.(string)
	return s
}

func userIdentity(d *schema.ResourceData, item MikrotikItem) string {
	if name := identityPrior(d, KeyName); name != "" && item[KeyName] != name {
		return fmt.Sprintf("now belongs to user %q, not %q", item[KeyName], name)
	}
	return ""
}

// RouterOS 7.24 pads the SHA256 fingerprint with '=', 7.25 does not.
func normalizeSshKeyFingerprint(s string) string {
	return strings.TrimRight(s, "=")
}

func sshKeyIdentity(d *schema.ResourceData, item MikrotikItem) string {
	if user := identityPrior(d, "user"); user != "" && item["user"] != user {
		return fmt.Sprintf("now belongs to a key of user %q, not of %q", item["user"], user)
	}
	fp := identityPrior(d, "fingerprint")
	if fp != "" && normalizeSshKeyFingerprint(item["fingerprint"]) != normalizeSshKeyFingerprint(fp) {
		return fmt.Sprintf("now belongs to the key %q, not %q", item["fingerprint"], fp)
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
		return item, fmt.Sprintf("%s ID %s %s", path, d.Id(), reason), nil
	}
	return item, "", nil
}

// mismatch fails when a change outside Terraform can explain the
// mismatch, so that the person decides what to do.
func (id identity) mismatch(reason string) diag.Diagnostics {
	return diag.Errorf("%s. %s.", reason, id.hint)
}

// The saved object no longer exists, so it is dropped from the state (and
// created again on the next apply) instead of taking over the other object.
func identityGone(d *schema.ResourceData, reason string) diag.Diagnostics {
	d.SetId("")
	return diag.Diagnostics{{
		Severity: diag.Warning,
		Summary:  "The object at the saved ID is a different one",
		Detail:   reason + ". That object is left alone, and the saved one is removed from the state.",
	}}
}

// identityRead does what ResourceRead does with the object it has already read.
func identityRead(s map[string]*schema.Schema, id identity) schema.ReadContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, reason, err := identityLookup(s, id.check, d, m)
		if err != nil {
			return diag.FromErr(err)
		}
		if item == nil {
			d.SetId("")
			return nil
		}
		if reason != "" && id.ambiguous {
			return id.mismatch(reason)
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
func identityUpdate(s map[string]*schema.Schema, id identity) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		d.Partial(true)
		_, reason, err := identityLookup(s, id.check, d, m)
		if err != nil {
			return diag.FromErr(err)
		}
		if reason != "" && id.ambiguous {
			return id.mismatch(reason)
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

// A delete never touches the object at the saved .id when it is another one,
// whatever the resource: the saved object is gone from the router either way.
func identityDelete(s map[string]*schema.Schema, id identity) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		_, reason, err := identityLookup(s, id.check, d, m)
		if err != nil {
			return diag.FromErr(err)
		}
		if reason != "" {
			return identityGone(d, reason)
		}
		return ResourceDelete(ctx, s, d, m)
	}
}

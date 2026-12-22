package routeros

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// crudFunc is what the four context functions of a resource have in common.
type crudFunc = func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics

// readAnew wraps a read so that an attribute RouterOS leaves out of its reply
// is not kept from the state. RouterOS does not report a value that is not set
// (auth of an OSPF interface, dr while there is none), and the read changes
// only what it finds in the reply: a value unset on the router outside
// Terraform would stay in the state, and the plan would show no change.
//
// It covers the read-only attributes, the comment, the attributes in
// MetaSetUnsetFields and those given in more. Values that are empty already stay
// as they are, so false and "" of the configuration do not turn into a change.
// A secret RouterOS hides stays as it is, too (keepHidden), and so does
// everything when the read fails: after an update, that is what was written.
func readAnew(s map[string]*schema.Schema, read crudFunc, more ...string) crudFunc {
	unsettable := map[string]struct{}{KeyComment: {}}
	if f, ok := s[MetaSetUnsetFields]; ok {
		for name := range loadSkipFields(f.Default.(string)) {
			unsettable[name] = struct{}{}
		}
	}
	for _, name := range more {
		unsettable[name] = struct{}{}
	}
	return keepHidden(s, func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		cleared := map[string]interface{}{}
		for name, attr := range s {
			if reMetadataFields.MatchString(name) {
				continue
			}
			if _, ok := unsettable[name]; !ok && (!attr.Computed || attr.Optional) {
				continue
			}
			v, ok := d.GetOk(name)
			if !ok {
				continue
			}
			cleared[name] = v
			var unset interface{}
			if attr.Type == schema.TypeBool {
				unset = false
			}
			if err := d.Set(name, unset); err != nil {
				return diag.FromErr(err)
			}
		}
		diags := read(ctx, d, m)
		if diags.HasError() {
			for name, v := range cleared {
				if err := d.Set(name, v); err != nil {
					return append(diags, diag.FromErr(err)...)
				}
			}
			return diags
		}
		// The numbers of removed items are given out again after a reboot: a dynamic item is not the one
		// Terraform added.
		if _, ok := s[KeyDynamic]; ok && d.Id() != "" && d.Get(KeyDynamic).(bool) {
			d.SetId("")
		}
		return diags
	})
}

// deleteStatic removes the item, unless it is gone and a dynamic one has its
// RouterOS ID (readAnew). RouterOS would refuse to remove that one, and the
// warning says why nothing was removed.
func deleteStatic(s map[string]*schema.Schema) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		metadata := GetMetadata(s)
		res, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, m.(Client))
		if err != nil {
			return diag.FromErr(err)
		}
		if len(*res) == 0 {
			d.SetId("")
			return diag.Diagnostics{{Severity: diag.Warning, Summary: errorNoLongerExists.Error()}} // as ResourceDelete
		}
		if BoolFromMikrotikJSON((*res)[0][KeyDynamic]) {
			id := d.Id()
			d.SetId("")
			return diag.Diagnostics{{
				Severity: diag.Warning,
				Summary:  "Nothing removed from the router",
				Detail: fmt.Sprintf("%v item %v is now a dynamic one that RouterOS manages, so the one Terraform added "+
					"is gone: RouterOS gives the IDs of removed items out again after a reboot.", metadata.Path, id),
			}}
		}
		return ResourceDelete(ctx, s, d, m)
	}
}

// hiddenSecret is what RouterOS reports in place of a secret, set or not, to a
// user without the policy "sensitive". A secret it leaves out is not set.
const hiddenSecret = "*****"

// keepHidden wraps a context function so that a secret RouterOS hides keeps the
// value it had. The state would otherwise get the asterisks, and every plan a
// change of the secret.
func keepHidden(s map[string]*schema.Schema, f crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		before := map[string]interface{}{}
		for name, attr := range s {
			if attr.Sensitive {
				before[name] = d.Get(name)
			}
		}
		diags := f(ctx, d, m)
		if d.Id() == "" {
			return diags
		}
		for name, v := range before {
			now := d.Get(name)
			if list, ok := now.([]interface{}); ok && len(list) == 1 {
				now = list[0]
			}
			if now != hiddenSecret {
				continue
			}
			if err := d.Set(name, v); err != nil {
				return append(diags, diag.FromErr(err)...)
			}
		}
		return diags
	}
}

// thenRead ends a create or an update with a read (readAnew): the answer to
// them does not show either what RouterOS no longer reports.
//
// A failed update leaves the state as it was. The SDK would save the planned
// values, and the next refresh corrects all of them but a hidden secret, which
// RouterOS never got. A secret that is no longer in the configuration is not
// sent: the one in the state may be older than the one on the router.
func thenRead(s map[string]*schema.Schema, change, read crudFunc) crudFunc {
	return keepHidden(s, func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		config, leftOut := d.GetRawConfig(), map[string]interface{}{}
		for name, attr := range s {
			// The lists left out of the configuration are not sent anyway.
			if !attr.Sensitive || attr.Type != schema.TypeString || d.HasChange(name) ||
				config.IsNull() || !config.GetAttr(name).IsNull() {
				continue
			}
			v, ok := d.GetOk(name)
			if !ok {
				continue
			}
			leftOut[name] = v
			if err := d.Set(name, nil); err != nil {
				return diag.FromErr(err)
			}
		}
		diags := change(ctx, d, m)
		if diags.HasError() {
			if !d.IsNewResource() {
				d.Partial(true)
			}
			return diags
		}
		if d.Id() == "" {
			return diags
		}
		for name, v := range leftOut {
			if err := d.Set(name, v); err != nil {
				return append(diags, diag.FromErr(err)...)
			}
		}
		return append(diags, read(ctx, d, m)...)
	})
}

// importStatic is ImportStateCustomContext for a menu that also lists dynamic
// items (learned ARP entries, OSPF interfaces of a template), which RouterOS
// does not let Terraform change or remove. It takes the name, the RouterOS ID
// ("*5") or a field=value pair, and works for resources with either type of ID.
func importStatic(s map[string]*schema.Schema) schema.StateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
		field, value := KeyName, d.Id()
		if strings.HasPrefix(value, "*") {
			field = Id.String()
		} else if f, v, ok := strings.Cut(value, "="); ok {
			field, value = SnakeToKebab(f), v
		} else if s[KeyName] == nil {
			return nil, fmt.Errorf("import ID %q: want the RouterOS ID (*5) or field=value", value)
		}

		metadata := GetMetadata(s)
		res, err := ReadItemsFiltered([]string{field + "=" + value}, metadata.Path, m.(Client))
		if err != nil {
			return nil, err
		}
		// RouterOS leaves the flag out of the items of some menus, so it is not part of the query.
		var static []MikrotikItem
		for _, item := range *res {
			if !BoolFromMikrotikJSON(item[KeyDynamic]) {
				static = append(static, item)
			}
		}
		shown := maskValue(metadata.Path, field, value)
		switch {
		case len(*res) == 0:
			return nil, fmt.Errorf("no %v item with %v=%v", metadata.Path, field, shown)
		case len(static) == 0:
			return nil, fmt.Errorf("the %v item with %v=%v is dynamic: RouterOS manages it, Terraform cannot",
				metadata.Path, field, shown)
		case len(static) > 1:
			return nil, fmt.Errorf("%d %v items with %v=%v: import one by its RouterOS ID", len(static),
				metadata.Path, field, shown)
		}
		d.SetId(static[0].GetID(metadata.IdType))

		return []*schema.ResourceData{d}, nil
	}
}

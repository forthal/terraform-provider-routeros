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
// MetaSetUnsetFields and those given in more. A secret is kept: RouterOS may
// leave it out because the user has no policy "sensitive", and taking that for
// an unset one would plan a change without end. Values that are empty already
// stay as they are, so false and "" of the configuration do not turn into a
// change.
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
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		for name, attr := range s {
			if reMetadataFields.MatchString(name) || attr.Sensitive {
				continue
			}
			if _, ok := unsettable[name]; !ok && (!attr.Computed || attr.Optional) {
				continue
			}
			if _, ok := d.GetOk(name); !ok {
				continue
			}
			var unset interface{}
			if attr.Type == schema.TypeBool {
				unset = false
			}
			if err := d.Set(name, unset); err != nil {
				return diag.FromErr(err)
			}
		}
		return read(ctx, d, m)
	}
}

// thenRead ends a create or an update with a read (readAnew): the answer to
// them does not show either what RouterOS no longer reports.
func thenRead(change, read crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		diags := change(ctx, d, m)
		if diags.HasError() || d.Id() == "" {
			return diags
		}
		return append(diags, read(ctx, d, m)...)
	}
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
		switch {
		case len(*res) == 0:
			return nil, fmt.Errorf("no %v item with %v=%v", metadata.Path, field, value)
		case len(static) == 0:
			return nil, fmt.Errorf("the %v item with %v=%v is dynamic: RouterOS manages it, Terraform cannot",
				metadata.Path, field, value)
		case len(static) > 1:
			return nil, fmt.Errorf("%d %v items with %v=%v: import one by its RouterOS ID", len(static),
				metadata.Path, field, value)
		}
		d.SetId(static[0].GetID(metadata.IdType))

		return []*schema.ResourceData{d}, nil
	}
}

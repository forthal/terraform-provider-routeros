package routeros

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// deleteApp turns an app off before it removes it, which stops its containers.
// It asks the router and not the state, as somebody else can have turned the app
// on. /app/cleanup would delete the data of the app for good, so it is left to the
// user, and a warning says what stays.
func deleteApp(s map[string]*schema.Schema) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		metadata, c := GetMetadata(s), m.(Client)
		res, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, c)
		if err != nil && !errors.Is(err, errorNoLongerExists) {
			return diag.FromErr(err)
		}
		if err != nil || len(*res) == 0 {
			return ResourceDelete(ctx, s, d, m)
		}
		app := (*res)[0]
		if !BoolFromMikrotikJSON(app[KeyDisabled]) {
			off := MikrotikItem{KeyDisabled: BoolToMikrotikJSON(true)}
			if _, err := UpdateItem(&ItemId{Id, app.GetID(Id)}, metadata.Path, off, c); err != nil {
				return diag.FromErr(fmt.Errorf("cannot turn the app off before its removal: %w", err))
			}
		}
		diags := ResourceDelete(ctx, s, d, m)
		if diags.HasError() {
			return diags
		}
		return append(diags, appDataStays(app[KeyName]))
	}
}

// appDataStays names what the manual says a removed app leaves, and what can still
// delete it: /app/cleanup needs the app.
func appDataStays(name string) diag.Diagnostic {
	return diag.Diagnostic{
		Severity: diag.Warning,
		Summary:  fmt.Sprintf("The data of the app %q stays on the router", name),
		Detail: fmt.Sprintf("RouterOS removes the app, but not the data and the containers that it has if it was ever on. "+
			"/app/cleanup deletes them only as long as the app exists. Now look for the directory apps/%s on the disk "+
			"that /app/settings names, and for the containers of the app in /container. If nobody needs the data, "+
			"delete them with /container/remove and /file/remove. This cannot be undone. "+
			"Leave the directory apps/layers: other apps use it, too.", name),
	}
}

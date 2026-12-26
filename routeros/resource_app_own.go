package routeros

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// createApp adds an app without its environment, and writes that to the new app: RouterOS
// takes the environment of an add, and drops it (measured on 7.24.8, 7.25.3 and 7.26rc4). The
// app is off until then, so that its containers never start without it.
func createApp(s map[string]*schema.Schema) schema.CreateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, metadata := TerraformResourceDataToMikrotik(s, d)
		environment, c := item["environment"], m.(Client)
		if environment == "" {
			return ResourceCreate(ctx, s, d, m)
		}
		disabled, configured := item[KeyDisabled]
		delete(item, "environment")
		item[KeyDisabled] = BoolToMikrotikJSON(true)
		res, err := CreateItem(ctx, item, metadata.Path, c)
		if err != nil {
			return diag.FromErr(err)
		}
		if res.GetID(Id) == "" {
			return diag.Errorf("RouterOS added the app, and did not say its ID")
		}
		d.SetId(res.GetID(Id))
		updates := []MikrotikItem{{"environment": environment}}
		if configured && !BoolFromMikrotikJSON(disabled) {
			updates = append(updates, MikrotikItem{KeyDisabled: disabled})
		}
		for _, update := range updates {
			if _, err := UpdateItem(&ItemId{Id, d.Id()}, metadata.Path, update, c); err != nil {
				return diag.FromErr(fmt.Errorf("the app was added, but it is not complete: %w", err))
			}
		}
		return ResourceRead(ctx, s, d, m)
	}
}

// updateApp writes a new YAML text and then the environment, before anything else, and what turns the app on comes last,
// as in createApp: a new YAML text clears the environment, also one in the same write (measured on 7.24.8, 7.25.3 and
// 7.26rc4). An environment that is not in the configuration, and was not removed from it, is the one that the router had.
// When it cannot be written, an app that was off stays off. One that is on has none for a moment, as the description
// says: nobody has measured whether an app that runs can be turned off and on again at once.
func updateApp(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if !d.HasChange("yaml") {
			return ResourceUpdate(ctx, s, d, m)
		}
		item, metadata := TerraformResourceDataToMikrotik(s, d)
		id, c := &ItemId{Id, d.Id()}, m.(Client)
		environment, configured := item["environment"] // Empty when its line was removed.
		if !configured {
			apps, err := ReadItems(id, metadata.Path, c)
			if err != nil {
				return diag.FromErr(fmt.Errorf("nothing was written, as a new YAML text clears the environment, and reading it failed: %w", err))
			}
			if len(*apps) == 1 {
				environment = (*apps)[0]["environment"]
			}
			if isHidden(environment) { // The asterisks would be its value then.
				return diag.Errorf("nothing was written: a new YAML text clears the environment that the app has on the router, and the user " +
					"of the provider may not see it to write it again. Write it into the configuration, or give the user the policy sensitive")
			}
		}
		if environment != "" {
			text := MikrotikItem{"yaml": item["yaml"]}
			if BoolFromMikrotikJSON(item[KeyDisabled]) {
				text[KeyDisabled] = item[KeyDisabled]
			}
			if _, err := UpdateItem(id, metadata.Path, text, c); err != nil {
				return diag.FromErr(err)
			}
			if _, err := UpdateItem(id, metadata.Path, MikrotikItem{"environment": environment}, c); err != nil {
				return diag.FromErr(fmt.Errorf("the YAML text of the app is new, but RouterOS cleared its environment, and did not take it again, so "+
					"nothing else was changed, and the app was not turned on. Write the environment into the configuration before the next "+
					"apply, which no longer knows one that only the router had: %w", err))
			}
		}
		return ResourceUpdate(ctx, s, d, m)
	}
}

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

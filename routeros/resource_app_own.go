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

// updateApp writes a new YAML text and then the environment, before anything else, and what turns the app on comes
// last, as in createApp: a new YAML text clears the environment, also one in the same write (measured on 7.24.8, 7.25.3
// and 7.26rc4). An environment that is not in the configuration, and was not removed from it, is the one that the
// router had. When RouterOS refuses it, the old text and the old environment go back: the next plan would otherwise not
// show that only the router had one, and turn the app on without it. The same when RouterOS took the new text and its
// answer was lost. An app that is on has none for a moment, as the description says: nobody has measured whether an app
// that runs can be turned off and on again at once.
func updateApp(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, metadata := TerraformResourceDataToMikrotik(s, d)
		environment, configured := item["environment"] // Empty when its line was removed.
		if !d.HasChange("yaml") || configured && environment == "" {
			return ResourceUpdate(ctx, s, d, m)
		}
		id, c := &ItemId{Id, d.Id()}, m.(Client)
		apps, err := ReadItems(id, metadata.Path, c)
		if err != nil {
			return diag.FromErr(fmt.Errorf("nothing was written, as a new YAML text clears the environment, and reading it failed: %w", err))
		}
		if len(*apps) != 1 {
			return ResourceUpdate(ctx, s, d, m) // It says that the app is gone.
		}
		before := (*apps)[0]
		if !configured {
			environment = before["environment"]
			if isHidden(environment) { // The asterisks would be its value then.
				return diag.Errorf("nothing was written: a new YAML text clears the environment that the app has on the router, and the user " +
					"of the provider may not see it to write it again. Write it into the configuration, or give the user the policy sensitive")
			}
		}
		if environment == "" {
			return ResourceUpdate(ctx, s, d, m)
		}
		text := MikrotikItem{"yaml": item["yaml"]}
		turnedOff := BoolFromMikrotikJSON(item[KeyDisabled])
		if turnedOff {
			text[KeyDisabled] = item[KeyDisabled]
		}
		wasOff := BoolFromMikrotikJSON(before[KeyDisabled])
		if _, err := UpdateItem(id, metadata.Path, text, c); err != nil {
			lost, unread := lostEnvironment(id, metadata.Path, before, c)
			switch {
			case unread != nil:
				return diag.FromErr(fmt.Errorf("it is not known whether RouterOS took the new YAML text of the app, which clears its environment, as "+
					"reading the app failed, too. Look at the environment in %s, and write it into the configuration before the next apply, which "+
					"does not know one that only the router had: %w", metadata.Path, errors.Join(err, unread)))
			case !lost:
				return diag.FromErr(err)
			}
			return diag.FromErr(appIncomplete("RouterOS took the new YAML text of the app, which clears its environment, although the write ended with "+
				"an error", err, restoreApp(id, metadata.Path, before, c), wasOff, turnedOff))
		}
		if _, err := UpdateItem(id, metadata.Path, MikrotikItem{"environment": environment}, c); err != nil {
			return diag.FromErr(appIncomplete("RouterOS did not take the environment of the app after the new YAML text", err,
				restoreApp(id, metadata.Path, before, c), wasOff, turnedOff))
		}
		return ResourceUpdate(ctx, s, d, m)
	}
}

// lostEnvironment tells whether an app has another environment than before the write of a new YAML text that ended with an
// error: RouterOS took the text then, and only the answer was lost. After a plain refusal the app is as before, and
// writing the old text would clear its environment.
func lostEnvironment(id *ItemId, path string, before MikrotikItem, c Client) (bool, error) {
	apps, err := ReadItems(id, path, c)
	if err != nil {
		return false, err
	}
	if len(*apps) != 1 {
		return false, nil // The app is gone, and so is its environment.
	}
	return (*apps)[0]["environment"] != before["environment"], nil
}

// restoreApp writes the YAML text and the environment that the app had. The text goes first, as it clears the environment.
func restoreApp(id *ItemId, path string, before MikrotikItem, c Client) error {
	for _, field := range []string{"yaml", "environment"} {
		if isHidden(before[field]) {
			return fmt.Errorf("the user of the provider may not see the old %s", field)
		}
	}
	for _, field := range []string{"yaml", "environment"} {
		if _, err := UpdateItem(id, path, MikrotikItem{field: before[field]}, c); err != nil {
			return fmt.Errorf("writing the old %s: %w", field, err)
		}
	}
	return nil
}

// appIncomplete says what the app is like after it got a new YAML text and not its environment, and whether the old ones
// are back. wasOff is before the update, and turnedOff what the update asked for.
func appIncomplete(what string, failed, restore error, wasOff, turnedOff bool) error {
	state := "It is on, as before"
	switch {
	case wasOff:
		state = "It was off, and stays off"
	case turnedOff:
		state = "It is off now, as the configuration says"
	case restore != nil:
		state = "It is on, and runs without it"
	}
	if restore == nil {
		return fmt.Errorf("%s, so the app has its old YAML text and environment again. %s. Nothing else was changed: %w", what, state, failed)
	}
	return fmt.Errorf("%s, and the app has none now, as the old one could not be put back. %s. Write the environment into the configuration "+
		"before the next apply, which does not know one that only the router had: %w", what, state, errors.Join(failed, restore))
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

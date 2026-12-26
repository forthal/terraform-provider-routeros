package routeros

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"gopkg.in/yaml.v3"
)

// createApp adds an app without its environment, and writes that to the new app: RouterOS
// takes the environment of an add, and drops it (measured on 7.24.8, 7.25.3 and 7.26rc4). The
// app is off until then, so that its containers never start without it.
func createApp(s map[string]*schema.Schema) schema.CreateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, metadata := TerraformResourceDataToMikrotik(s, d)
		environment, c := item["environment"], m.(Client)
		if err := appNameFree(item["yaml"], metadata.Path, c); err != nil {
			return diag.FromErr(err)
		}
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

// validateAppYAML refuses a text from which RouterOS makes an app without containers. RouterOS adds that app without an
// error, and a new text replaces the old app, which is gone by then, with its data. The error quotes nothing of the text,
// which can have passwords.
func validateAppYAML(v interface{}, key string) ([]string, []error) {
	text, _ := v.(string)
	var app struct {
		Services map[string]struct{ Image any }
	}
	if err := yaml.Unmarshal([]byte(text), &app); err != nil {
		where := ""
		if line := regexp.MustCompile(`line \d+`).FindString(err.Error()); line != "" {
			where = ", see " + line
		}
		return nil, []error{fmt.Errorf("%s is not the YAML text of an app%s", key, where)}
	}
	if len(app.Services) == 0 {
		return nil, []error{fmt.Errorf("%s has no services: RouterOS would add an app without containers", key)}
	}
	for _, service := range slices.Sorted(maps.Keys(app.Services)) {
		if image, _ := app.Services[service].Image.(string); image == "" {
			return nil, []error{fmt.Errorf("%s has no image for one of its services: RouterOS would add an app that cannot start", key)}
		}
	}
	return nil, nil
}

// appNameFree refuses a second app with the name in the YAML text. RouterOS adds it without an error under another name,
// one-2 for one, with data of its own. With create_before_destroy the old app still has the name.
func appNameFree(text, path string, c Client) error {
	var app struct{ Name any }
	if yaml.Unmarshal([]byte(text), &app) != nil || app.Name == nil {
		return nil // RouterOS makes a name.
	}
	name := fmt.Sprint(app.Name)
	apps, err := ReadItems(nil, path, c)
	if err != nil {
		return fmt.Errorf("nothing was added, as reading the names of the apps failed: %w", err)
	}
	for _, app := range *apps {
		if app[KeyName] == name {
			return fmt.Errorf("the router has an app with the name %q already, and nothing was added: RouterOS would call the new one %[1]s-2. "+
				"Choose another name in yaml, or remove or import the other app. A new app cannot come before the old one is gone, so "+
				"create_before_destroy does not work with the same name", name)
		}
	}
	return nil
}

// appDiff refuses a plan that replaces an app and would lose an environment that only the router has: the new app would
// start without it, and the plan does not show it. One that the state has is in the plan, as a removal.
func appDiff(_ context.Context, d *schema.ResourceDiff, m interface{}) error {
	config := d.GetRawConfig()
	if d.Id() == "" || !config.IsKnown() || config.IsNull() || !config.GetAttr("environment").IsNull() ||
		!d.HasChange("yaml") { // A text that is not known yet is a change.
		return nil
	}
	if old, _ := d.GetChange("environment"); old.(*schema.Set).Len() > 0 && !isHidden(old) {
		return nil
	}
	c, ok := m.(Client)
	if !ok { // The provider is not configured yet, so there is no router to ask.
		return nil
	}
	apps, err := ReadItems(&ItemId{Id, d.Id()}, "/app", c)
	if err != nil && !errors.Is(err, errorNoLongerExists) {
		return fmt.Errorf("a new YAML text replaces the app, and reading the environment that this one has failed: %w", err)
	}
	if err != nil || len(*apps) == 0 || (*apps)[0]["environment"] == "" {
		return nil
	}
	return fmt.Errorf("a new YAML text replaces the app, and the new one would not have the environment that this one has on the router. "+
		"It is not in the configuration, and is not shown here, as it can have passwords. Write it into environment, or [] to go without it. %s", destroyRefused)
}

// deleteApp turns an app off before it removes it, which stops its containers.
// It asks the router and not the state, as somebody else can have turned the app
// on. RouterOS deletes the data of the app with it, as the warning in the plan says
// (dataLost). It answers when they are gone, also after 3 seconds for much data, so that
// a replacement can add the new app with the same name at once (7.25.3, hAP ax3).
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
		return ResourceDelete(ctx, s, d, m)
	}
}

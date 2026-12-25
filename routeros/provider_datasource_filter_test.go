package routeros

import (
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// datasourceItems reads a data source and returns the ids of the items in the attribute list.
func datasourceItems(t *testing.T, c Client, name, list string, config map[string]any) []string {
	t.Helper()
	r := Provider().DataSourcesMap[name]
	d := schema.TestResourceDataRaw(t, r.Schema, config)
	if diags := r.ReadContext(t.Context(), d, c); diags.HasError() {
		t.Fatalf("%s with %v: %v", name, config, diags)
	}
	ids := []string{}
	for _, item := range d.Get(list).([]any) {
		ids = append(ids, item.(map[string]any)["id"].(string))
	}
	return ids
}

// filter takes the names of the attributes, also where RouterOS has another one.
func TestDatasourceFilterNames(t *testing.T) {
	testMenuRouter(t, map[string]any{}, func(t *testing.T, r *menuRouter, c Client) {
		r.set(func(r *menuRouter) {
			r.menus["/ip/service"] = []MikrotikItem{
				{".id": "*1", "name": "ssh", "available-from": "192.0.2.0/24", "dynamic": "false"},
				{".id": "*2", "name": "www", "available-from": "", "dynamic": "false"},
				{".id": "*3", "name": "www", "dynamic": "true"},
			}
			r.menus["/ip/firewall/address-list"] = []MikrotikItem{
				{".id": "*1", "list": "a", "address": "192.0.2.1"}, {".id": "*2", "list": "a", "address": "192.0.2.2"},
			}
		})
		for _, tt := range []struct {
			name, list string
			config     map[string]any
			want       []string
		}{
			{"routeros_ip_services", "services", map[string]any{"filter": map[string]any{"id": "*2"}}, []string{"*2"}},
			{"routeros_ip_services", "services", map[string]any{"filter": map[string]any{"address": "192.0.2.0/24"}}, []string{"*1"}},
			{"routeros_ip_services", "services", map[string]any{"filter": map[string]any{"available_from": "192.0.2.0/24"}}, []string{"*1"}},
			{"routeros_ip_services", "dynamic_services", map[string]any{"filter": map[string]any{"id": "*3"}}, []string{"*3"}},
			{"routeros_ip_firewall", "address_list", map[string]any{"address_list": []any{
				map[string]any{"filter": map[string]any{"id": "*2"}}}}, []string{"*2"}},
			{"routeros_ip_firewall", "address_list", map[string]any{"address_list": []any{
				map[string]any{"filter": map[string]any{"address": "192.0.2.1"}}}}, []string{"*1"}},
		} {
			if got := datasourceItems(t, c, tt.name, tt.list, tt.config); !slices.Equal(got, tt.want) {
				t.Errorf("%s with %v: got %q, want %q", tt.name, tt.config, got, tt.want)
			}
		}

		// The name from before RouterOS 7.24.
		setTestRouterOSVersion(t, "7.23")
		r.set(func(r *menuRouter) {
			r.menus["/ip/service"] = []MikrotikItem{{".id": "*1", "address": "192.0.2.0/24", "dynamic": "false"}}
		})
		got := datasourceItems(t, c, "routeros_ip_services", "services", map[string]any{"filter": map[string]any{"address": "192.0.2.0/24"}})
		if !slices.Equal(got, []string{"*1"}) {
			t.Errorf("RouterOS 7.23: got %q, want *1", got)
		}
	})
}

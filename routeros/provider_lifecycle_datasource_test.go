package routeros

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// checkDataSource reads the item of a step with the generated data source of the menu, if
// there is one.
func (r *lifecycleRun) checkDataSource(*terraform.State) error {
	for _, name := range slices.Sorted(maps.Keys(generatedDataSources)) {
		d := Provider().DataSourcesMap[name]
		if d.Schema[MetaResourcePath].Default != r.path {
			continue
		}
		c, closeClient, err := testRouterClient()
		if err != nil {
			return err
		}
		// Some fields change on their own between two reads, such as active of a route.
		for range 3 {
			if err = dataSourceShows(d, generatedDataSourcesLeaveOut[name], r.path, r.id, c); err == nil {
				break
			}
		}
		closeClient()
		if err != nil {
			return fmt.Errorf("data source %s: %w", name, err)
		}
	}
	return nil
}

// dataSourceShows looks for the item with the ID in a data source: by filter, by match, and by
// filter with every flag as it is and the other way round. It compares every value with what
// the router reports, and refuses a field that the data source neither has nor leaves out.
func dataSourceShows(d *schema.Resource, leftOut []string, path, id string, c Client) error {
	list := dataSourceList(d)
	attributes := d.Schema[list].Elem.(*schema.Resource).Schema
	read := func(config map[string]any) ([]any, error) {
		data := d.TestResourceData()
		for k, v := range config {
			if err := data.Set(k, v); err != nil {
				return nil, err
			}
		}
		if diags := d.ReadContext(context.Background(), data, c); diags.HasError() {
			return nil, fmt.Errorf("%v: %v", config, diags)
		}
		return data.Get(list).([]any), nil
	}
	count := func(want int, config map[string]any) (item map[string]any, err error) {
		items, err := read(config)
		if err == nil && len(items) != want {
			err = fmt.Errorf("%v finds %d item(s), want %d", config, len(items), want)
		}
		if err != nil || want == 0 {
			return nil, err
		}
		return items[0].(map[string]any), nil
	}

	byMatch, err := count(1, map[string]any{KeyMatch: []any{matchBlock("id", id, "*FFFFFF0")}})
	if err != nil {
		return err
	}
	reported, err := ReadItems(&ItemId{Id, id}, path, c)
	if err != nil {
		return err
	}
	if len(*reported) != 1 {
		return fmt.Errorf("the router has %d item(s) %s", len(*reported), id)
	}
	fields := map[string]string{}
	var errs []error
	for field, v := range (*reported)[0] {
		name := KebabToSnake(field)
		for attribute, renamed := range AttributeDrift(RouterOSVersion, path) {
			if renamed == field {
				name = attribute
			}
		}
		switch {
		case field == ".id":
			name = "id"
		case strings.HasPrefix(field, ".") || slices.Contains(leftOut, name):
			continue
		case attributes[name] == nil:
			errs = append(errs, fmt.Errorf("RouterOS reports %s, which the data source neither has nor leaves out", field))
			continue
		}
		fields[name] = v
	}
	filter := map[string]any{"id": id}
	for _, name := range slices.Sorted(maps.Keys(attributes)) {
		v, set := fields[name]
		want := expected{value: v, list: true}
		got := byMatch[name]
		var shown string
		switch attributes[name].Type {
		case schema.TypeBool:
			flag := set && (v == "" || yesNoAs(v) == "true") // A flag without a value is set.
			if got != flag || set && v != "" && !slices.Contains([]string{"true", "false"}, yesNoAs(v)) {
				errs = append(errs, fmt.Errorf("%s = %v, and RouterOS reports %q (in the reply: %v)", name, got, v, set))
			}
			if words, ok := datasourceFlagWords[path+" "+name]; !ok || !slices.Equal(words.no, exactFlag(SnakeToKebab(name)).no) {
				filter[name] = fmt.Sprint(flag)
			}
			continue
		case schema.TypeInt:
			if want = (expected{value: v}); !set {
				want.value = "0"
			}
			shown = fmt.Sprint(got)
		case schema.TypeList:
			shown = strings.Join(texts(got.([]any)), ",")
		case schema.TypeSet:
			shown = strings.Join(texts(got.(*schema.Set).List()), ",")
		default:
			want.list = false
			shown = got.(string)
		}
		// The fake router reports yes in one reply and true in the other.
		same := yesNoAs(shown) == yesNoAs(want.value) || want.list && want.matches(MikrotikItem{name: shown}, name)
		if !same {
			errs = append(errs, fmt.Errorf("%s = %q, and RouterOS reports %q (in the reply: %v)", name, shown, v, set))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}

	if _, err := count(1, map[string]any{KeyFilter: filter}); err != nil {
		return err
	}
	if _, err := count(0, map[string]any{KeyFilter: map[string]any{"id": "*FFFFFF0"}}); err != nil {
		return err
	}
	for name, v := range filter {
		if name == "id" {
			continue
		}
		if _, err := count(0, map[string]any{KeyFilter: map[string]any{"id": id, name: fmt.Sprint(v != "true")}}); err != nil {
			return err
		}
	}
	return nil
}

func texts(values []any) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = v.(string)
	}
	return out
}

// dataSourceList is the attribute that has the items.
func dataSourceList(d *schema.Resource) string {
	for name, a := range d.Schema {
		if _, items := a.Elem.(*schema.Resource); items && a.Computed {
			return name
		}
	}
	return ""
}

// printClient keeps what a data source asks for, and answers with its items.
type printClient struct {
	Client
	items []MikrotikItem
	args  []MikrotikItem
}

func (c *printClient) GetTransport() TransportType { return TransportAPI }

func (c *printClient) SendRequest(_ crudMethod, _ *URL, args MikrotikItem, res any) error {
	c.args = append(c.args, args)
	*res.(*[]MikrotikItem) = c.items
	return nil
}

// A new data source asks for the fields that it has, and for no secret. One that was there
// before the generator asks for nothing, as always, and gets all fields.
func TestGeneratedDataSourcesAskFor(t *testing.T) {
	staticTestSetVersion(t)
	before := []string{"routeros_ip_addresses", "routeros_ip_arp", "routeros_ip_dhcp_server_leases"}
	for name := range generatedDataSources {
		d := Provider().DataSourcesMap[name]
		path, list := d.Schema[MetaResourcePath].Default.(string), dataSourceList(d)
		c := &printClient{}
		if diags := d.ReadContext(t.Context(), d.TestResourceData(), c); diags.HasError() {
			t.Fatalf("%s: %v", name, diags)
		}
		if slices.Contains(before, name) {
			if len(c.args) != 1 || len(c.args[0]) != 0 {
				t.Errorf("%s asks with %v", name, c.args)
			}
			continue
		}
		var want []string
		for attribute := range d.Schema[list].Elem.(*schema.Resource).Schema {
			want = append(want, routerPropertyName(path, attribute))
		}
		got := strings.Split(c.args[0][".proplist"], ",")
		slices.Sort(want)
		if slices.Sort(got); !slices.Equal(got, want) || len(c.args[0]) != 1 {
			t.Errorf("%s asks with %v, want .proplist=%v", name, c.args[0], want)
		}
		for _, field := range got {
			if secretField(path, field) {
				t.Errorf("%s asks for the secret %s", name, field)
			}
		}
	}
}

// RouterOS reports a flag without a value where it is set, and leaves it out where not.
func TestGeneratedDataSourceFlag(t *testing.T) {
	staticTestSetVersion(t)
	d := Provider().DataSourcesMap["routeros_ipv6_routes"]
	for want, item := range map[bool]MikrotikItem{true: {".id": "*1", "blackhole": ""}, false: {".id": "*1"}} {
		data := d.TestResourceData()
		if diags := d.ReadContext(t.Context(), data, &printClient{items: []MikrotikItem{item}}); diags.HasError() {
			t.Fatal(diags)
		}
		if got := data.Get("routes.0.blackhole"); got != want {
			t.Errorf("%v: blackhole = %v", item, got)
		}
	}
}

// One that was there before the generator shows such a flag as it did: false.
func TestExistingDataSourceFlag(t *testing.T) {
	staticTestSetVersion(t)
	d := Provider().DataSourcesMap["routeros_ip_arp"]
	data := d.TestResourceData()
	if diags := d.ReadContext(t.Context(), data, &printClient{items: []MikrotikItem{{".id": "*1", "dynamic": "", "complete": "true"}}}); diags.HasError() {
		t.Fatal(diags)
	}
	if dynamic, complete := data.Get("data.0.dynamic"), data.Get("data.0.complete"); dynamic != false || complete != true {
		t.Errorf("dynamic = %v, complete = %v", dynamic, complete)
	}
}

// RouterOS would find nothing for a wrong name, and not say why.
func TestGeneratedDataSourceFilterName(t *testing.T) {
	staticTestSetVersion(t)
	d := Provider().DataSourcesMap["routeros_ppp_secrets"]
	for name, want := range map[string]bool{"name": false, "nmae": true, "password": true} {
		data := schema.TestResourceDataRaw(t, d.Schema, map[string]any{KeyFilter: map[string]any{name: "x"}})
		c := &printClient{}
		diags := d.ReadContext(t.Context(), data, c)
		if diags.HasError() != want || want && (len(c.args) != 0 || !strings.Contains(diags[0].Summary, name)) {
			t.Errorf("filter by %s: %v, %d request(s)", name, diags, len(c.args))
		}
	}
}

// The check of the common test finds each kind of mistake.
func TestDataSourceShows(t *testing.T) {
	testMenuRouter(t, map[string]any{}, func(t *testing.T, r *menuRouter, c Client) {
		const path = "/ppp/secret"
		good := MikrotikItem{".id": "*1", "name": "a", "disabled": "true", "routes": "a,b", "service": "any", "password": "x"}
		r.set(func(r *menuRouter) { r.menus[path] = []MikrotikItem{good, {".id": "*2", "name": "b"}} })
		source := func(change func(items map[string]*schema.Schema)) *schema.Resource {
			d := DatasourcePppSecrets()
			d.Schema[KeyMatch] = propMatch([]string{"id"})
			change(d.Schema["secrets"].Elem.(*schema.Resource).Schema)
			return d
		}
		for name, tt := range map[string]struct {
			change  func(items map[string]*schema.Schema)
			leftOut []string
			want    string
		}{
			"right":         {func(map[string]*schema.Schema) {}, []string{"password"}, ""},
			"another field": {func(map[string]*schema.Schema) {}, nil, "RouterOS reports password"},
			"no such field": {func(s map[string]*schema.Schema) { delete(s, "disabled") }, []string{"password"}, "RouterOS reports disabled"},
			"wrong type": {func(s map[string]*schema.Schema) {
				s["service"] = &schema.Schema{Type: schema.TypeBool, Computed: true}
			},
				[]string{"password"}, "service = false"},
		} {
			err := dataSourceShows(source(tt.change), tt.leftOut, path, "*1", c)
			if (err != nil) != (tt.want != "") || err != nil && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if err := dataSourceShows(source(func(map[string]*schema.Schema) {}), nil, path, "*3", c); err == nil {
			t.Error("an item that is not there: no error")
		}
	})
}

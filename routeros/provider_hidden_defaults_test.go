package routeros

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// createEmpty plans and applies a new resource of this schema with an empty configuration,
// also in each block when blocks is true. It returns the plan, and what goes to the router.
// The other functions of the resource are left out, as they can ask a router.
func createEmpty(t *testing.T, s map[string]*schema.Schema, blocks bool) (cty.Value, MikrotikItem) {
	t.Helper()
	var sent MikrotikItem
	r := &schema.Resource{Schema: s,
		CreateContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
			sent, _ = TerraformResourceDataToMikrotik(s, d)
			d.SetId("*1")
			return nil
		},
		ReadContext:   schema.NoopContext,
		UpdateContext: schema.NoopContext,
		DeleteContext: schema.NoopContext,
	}
	server := schema.NewGRPCProviderServer(&schema.Provider{ResourcesMap: map[string]*schema.Resource{"it": r}})
	ty := r.CoreConfigSchema().ImpliedType()
	config := nullAttributes(ty)
	for name, attr := range s {
		block, ok := attr.Elem.(*schema.Resource)
		if !ok || attr.Computed && !attr.Optional {
			continue
		}
		var values []cty.Value
		if blocks {
			values = append(values, cty.ObjectVal(nullAttributes(block.CoreConfigSchema().ImpliedType())))
		}
		elem := config[name].Type().ElementType()
		switch {
		case attr.Type == schema.TypeSet && blocks:
			config[name] = cty.SetVal(values)
		case attr.Type == schema.TypeSet:
			config[name] = cty.SetValEmpty(elem)
		case blocks:
			config[name] = cty.ListVal(values)
		default:
			config[name] = cty.ListValEmpty(elem)
		}
	}
	encode := func(v cty.Value) *tfprotov5.DynamicValue {
		b, err := msgpack.Marshal(v, ty)
		if err != nil {
			t.Fatal(err)
		}
		return &tfprotov5.DynamicValue{MsgPack: b}
	}
	null, empty := encode(cty.NullVal(ty)), encode(cty.ObjectVal(config))
	plan, err := server.PlanResourceChange(t.Context(), &tfprotov5.PlanResourceChangeRequest{
		TypeName: "it", PriorState: null, ProposedNewState: empty, Config: empty})
	if err != nil || len(plan.Diagnostics) != 0 {
		t.Fatal(err, plan.Diagnostics)
	}
	planned, err := msgpack.Unmarshal(plan.PlannedState.MsgPack, ty)
	if err != nil {
		t.Fatal(err)
	}
	apply, err := server.ApplyResourceChange(t.Context(), &tfprotov5.ApplyResourceChangeRequest{
		TypeName: "it", PriorState: null, PlannedState: plan.PlannedState, Config: empty, PlannedPrivate: plan.PlannedPrivate})
	if err != nil || len(apply.Diagnostics) != 0 {
		t.Fatal(err, apply.Diagnostics)
	}
	return planned, sent
}

// hiddenDefaults has the attributes, "block.attribute" in a block, whose Default the first plan does not show.
// An empty Default is no other value than none.
func hiddenDefaults(t *testing.T, s map[string]*schema.Schema) (hidden []string) {
	t.Helper()
	planned, _ := createEmpty(t, s, true)
	look := func(s map[string]*schema.Schema, at cty.Value, prefix string) {
		for name, attr := range s {
			if attr.Default != nil && attr.Default != "" && !reMetadataFields.MatchString(name) && at.GetAttr(name).IsNull() {
				hidden = append(hidden, prefix+name)
			}
		}
	}
	look(s, planned, "")
	for name, attr := range s {
		if block, ok := attr.Elem.(*schema.Resource); ok {
			if v := planned.GetAttr(name); v.IsKnown() && !v.IsNull() && v.LengthInt() > 0 {
				look(block.Schema, v.AsValueSlice()[0], name+".")
			}
		}
	}
	slices.Sort(hidden)
	return hidden
}

// emptyTexts has the fields that a new resource sends as an empty text, though neither the configuration nor a
// Default has one. A required attribute is not in the configuration here either, so it does not count.
func emptyTexts(t *testing.T, s map[string]*schema.Schema) (empty []string) {
	t.Helper()
	_, sent := createEmpty(t, s, false)
	names := map[string]string{} // of the attributes with another name than their field
	for name, field := range attributeFields(s) {
		names[field] = name
	}
	for field, value := range sent {
		if attr := s[cmp.Or(names[field], KebabToSnake(field))]; value == "" && !strings.HasPrefix(field, "!") && (attr == nil || !attr.Required && attr.Default != "") {
			empty = append(empty, field)
		}
	}
	slices.Sort(empty)
	return empty
}

// A DiffSuppressFunc that hides an attribute without a line in the configuration also hides its Default from the
// first plan. The provider then sends an empty text, which RouterOS refuses for most arguments.
func TestDefaultsInFirstPlan(t *testing.T) {
	defaults := 0
	for name, r := range Provider().ResourcesMap {
		if r.Schema[MetaResourcePath] == nil {
			continue
		}
		for attribute, attr := range r.Schema {
			if attr.Default != nil && !reMetadataFields.MatchString(attribute) {
				defaults++
			}
		}
		for _, attribute := range hiddenDefaults(t, r.Schema) {
			t.Errorf("%s: %s: its DiffSuppressFunc hides the Default from the plan of a new resource: use defaultThenKept, "+
				"TimeEqual or the like, or leave the Default out", name, attribute)
		}
		for _, field := range emptyTexts(t, r.Schema) {
			t.Errorf("%s: a new resource without %s sends it as an empty text", name, field)
		}
	}
	if defaults < 100 {
		t.Errorf("%d attributes with a Default, want more: does the test still see them?", defaults)
	}
}

func TestDefaultsInFirstPlanFinds(t *testing.T) {
	text := func(suppress schema.SchemaDiffSuppressFunc) map[string]*schema.Schema {
		return map[string]*schema.Schema{
			MetaResourcePath: PropResourcePath("/a"),
			MetaId:           PropId(Id),
			"every_time":     {Type: schema.TypeString, Optional: true, Default: "5m", DiffSuppressFunc: suppress},
		}
	}
	for name, tt := range map[string]struct {
		suppress schema.SchemaDiffSuppressFunc
		hidden   bool
	}{
		"none":                         {nil, false},
		"TimeEqual":                    {TimeEqual, false},
		"timeOrWordEqual":              {timeOrWordEqual("none"), false},
		"defaultThenKept":              {defaultThenKept(timeOrWordEqual("none")), false},
		"NotUserProvidedOr":            {NotUserProvidedOr(timeOrWordEqual("none")), true},
		"AlwaysPresentNotUserProvided": {AlwaysPresentNotUserProvided, true},
	} {
		s := text(tt.suppress)
		inBlock := map[string]*schema.Schema{
			MetaResourcePath: PropResourcePath("/a"),
			MetaId:           PropId(Id),
			"block": {Type: schema.TypeList, Optional: true, MaxItems: 1, Elem: &schema.Resource{Schema: map[string]*schema.Schema{
				"every_time": s["every_time"],
			}}},
		}
		var want, wantEmpty []string
		if tt.hidden {
			want, wantEmpty = []string{"every_time"}, []string{"every-time"}
		}
		if got := hiddenDefaults(t, s); !slices.Equal(got, want) {
			t.Errorf("%s: hidden %q, want %q", name, got, want)
		}
		if got := emptyTexts(t, s); !slices.Equal(got, wantEmpty) {
			t.Errorf("%s: sent as empty %q, want %q", name, got, wantEmpty)
		}
		// These functions look no further than the block, which is in the configuration.
		if got := hiddenDefaults(t, inBlock); len(got) != 0 {
			t.Errorf("%s: hidden in a block: %q", name, got)
		}
	}
}

// What a resource without a line for store_leases_disk writes: 5m when it is new, and nothing that the router does
// not have already when the line is removed later. It was so before the attribute took 0 for immediately, too.
func TestDhcpServerConfigLeftOut(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	if os.Getenv(resource.EnvTfAcc) != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	const path = "/ip/dhcp-server/config"
	f := testFakeRouter(t, &lifecycleRun{})
	f.settings[path], f.menus[path] = true, []MikrotikItem{{"store-leases-disk": "1h"}}
	f.broken = func(_, menu string, item MikrotikItem) bool {
		for field, value := range item {
			if strings.HasPrefix(menu, path) && value == "" {
				t.Errorf("%s: %s is sent as an empty text", menu, field)
			}
		}
		return false
	}
	step := func(line, want string) resource.TestStep {
		return resource.TestStep{
			Config: providerConfig + "resource \"routeros_ip_dhcp_server_config\" \"test\" {\n" + line + "\n}\n",
			Check: func(*terraform.State) error {
				f.mu.Lock()
				defer f.mu.Unlock()
				if got := f.menus[path][0]["store-leases-disk"]; got != want {
					return fmt.Errorf("store-leases-disk is %q, want %q", got, want)
				}
				return nil
			},
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			step("", "5m"),
			step(`store_leases_disk = "10m"`, "10m"),
			step("", "10m"),
			step("accounting = false", "10m"),
		},
	})
}

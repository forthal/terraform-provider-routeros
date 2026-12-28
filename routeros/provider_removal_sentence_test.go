package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// removalSentence is in the description of an attribute whose removal brings a value back (backTo in
// tools/schema_changes).
const removalSentence = "Removing the line sets it back to `"

// removalKeeps is in that of an attribute whose removal the plan does not show.
const removalKeeps = "Removing the line changes nothing on the router."

// removalShown tells whether a plan shows that this attribute, with a value in the last apply, is not in the
// configuration any more.
func removalShown(t *testing.T, s map[string]*schema.Schema, name string) bool {
	t.Helper()
	r := &schema.Resource{Schema: s, CreateContext: schema.NoopContext, ReadContext: schema.NoopContext,
		UpdateContext: schema.NoopContext, DeleteContext: schema.NoopContext}
	server := providerServer(&schema.Provider{ResourcesMap: map[string]*schema.Resource{"it": r}})
	ty := r.CoreConfigSchema().ImpliedType()
	encode := func(v cty.Value) *tfprotov5.DynamicValue {
		b, err := msgpack.Marshal(v, ty)
		if err != nil {
			t.Fatal(err)
		}
		return &tfprotov5.DynamicValue{MsgPack: b}
	}
	object := func(also map[string]cty.Value) cty.Value {
		attrs := nullAttributes(ty)
		for name, attr := range s {
			switch _, block := attr.Elem.(*schema.Resource); {
			case block && !attr.Computed && attr.Type == schema.TypeSet:
				attrs[name] = cty.SetValEmpty(attrs[name].Type().ElementType())
			case block && !attr.Computed:
				attrs[name] = cty.ListValEmpty(attrs[name].Type().ElementType())
			}
		}
		for name, v := range also {
			attrs[name] = v
		}
		return cty.ObjectVal(attrs)
	}
	one := func(t cty.Type) cty.Value {
		switch t {
		case cty.Bool:
			return cty.True
		case cty.Number:
			return cty.NumberIntVal(1)
		}
		return cty.StringVal("1")
	}
	var value cty.Value
	switch ty := ty.AttributeType(name); {
	case ty.IsListType():
		value = cty.ListVal([]cty.Value{one(ty.ElementType())})
	case ty.IsSetType():
		value = cty.SetVal([]cty.Value{one(ty.ElementType())})
	default:
		value = one(ty)
	}
	private, err := withRecord(nil, []string{name}, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := map[string]cty.Value{"id": cty.StringVal("*1")}
	without := encode(object(id))
	id[name] = value
	plan, err := server.PlanResourceChange(t.Context(), &tfprotov5.PlanResourceChangeRequest{TypeName: "it",
		PriorState: encode(object(id)), ProposedNewState: without, Config: encode(object(nil)), PriorPrivate: private})
	if err != nil || hasError(plan.Diagnostics) {
		t.Fatal(name, err, plan.Diagnostics)
	}
	planned, err := msgpack.Unmarshal(plan.PlannedState.MsgPack, ty)
	if err != nil {
		t.Fatal(err)
	}
	return !planned.GetAttr(name).RawEquals(value)
}

// The documentation says what a removal brings back only where a removal does anything.
func TestRemovalSentence(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = "7.26"
	said, kept := 0, 0
	for name, r := range Provider().ResourcesMap {
		for attribute, attr := range r.Schema {
			if strings.Contains(attr.Description, removalSentence) {
				said++
				if !removalShown(t, r.Schema, attribute) {
					t.Errorf("%s.%s: its description says what a removal brings back, and no plan shows the removal", name, attribute)
				}
			}
			if strings.Contains(attr.Description, removalKeeps) {
				kept++
				if removalShown(t, r.Schema, attribute) {
					t.Errorf("%s.%s: its description says that a removal changes nothing, and a plan shows the removal", name, attribute)
				}
			}
			if block, ok := attr.Elem.(*schema.Resource); ok {
				for inside, attr := range block.Schema {
					if strings.Contains(attr.Description, removalSentence) || strings.Contains(attr.Description, removalKeeps) {
						t.Errorf("%s.%s.%s: the test does not look into blocks", name, attribute, inside)
					}
				}
			}
		}
	}
	if said < 40 || kept < 20 {
		t.Errorf("%d and %d attributes have the sentences, want more: does the test still find them?", said, kept)
	}
}

// The attribute has the name of one that RouterOS can clear: a plan refuses the removal of another.
func TestRemovalShown(t *testing.T) {
	for name, tt := range map[string]struct {
		attr  schema.Schema
		shown bool
	}{
		"text":           {schema.Schema{Type: schema.TypeString}, true},
		"true":           {schema.Schema{Type: schema.TypeBool}, true},
		"number":         {schema.Schema{Type: schema.TypeInt}, true},
		"list":           {schema.Schema{Type: schema.TypeList, Elem: &schema.Schema{Type: schema.TypeString}}, true},
		"set":            {schema.Schema{Type: schema.TypeSet, Elem: &schema.Schema{Type: schema.TypeString}}, true},
		"TimeValueEqual": {schema.Schema{Type: schema.TypeString, DiffSuppressFunc: TimeValueEqual}, true},
		"TimeEqual":      {schema.Schema{Type: schema.TypeString, DiffSuppressFunc: TimeEqual}, false},
		"HexEqual":       {schema.Schema{Type: schema.TypeString, DiffSuppressFunc: HexEqual}, false},
		"kept":           {schema.Schema{Type: schema.TypeBool, DiffSuppressFunc: AlwaysPresentNotUserProvided}, false},
	} {
		tt.attr.Optional = true
		s := map[string]*schema.Schema{MetaResourcePath: PropResourcePath("/radius"), MetaId: PropId(Id), "domain": &tt.attr}
		if got := removalShown(t, s, "domain"); got != tt.shown {
			t.Errorf("%s: shown %t, want %t", name, got, tt.shown)
		}
	}
}

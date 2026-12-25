package main

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Two functions that do the same with every sample, or have the same name in the
// binary, are not the same when they are written in another way.
func TestFunctionTexts(t *testing.T) {
	const provider = "package routeros\nfunc Provider() { x := &schema.Provider{ResourcesMap: map[string]*schema.Resource{\"routeros_x\": ResourceX()}}; _ = x }\n" +
		"var Validation64k = validation.IntBetween(0, 65535)\n" +
		"var PropShared = &schema.Schema{Type: schema.TypeInt, ValidateFunc: Validation64k}\n" +
		"func PropWords(description string, words ...string) *schema.Schema {\nreturn &schema.Schema{Type: schema.TypeString, " +
		"Description: description, ValidateFunc: validation.StringInSlice(words, false)}\n}\n"
	texts := func(attribute string) schemaFields {
		t.Helper()
		dir := t.TempDir()
		src := provider + "func ResourceX() *schema.Resource {\nresSchema := map[string]*schema.Schema{\n\"a\": " + attribute +
			",\n}\nreturn &schema.Resource{Schema: resSchema}\n}\n"
		if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := loadSources(dir)
		if err != nil {
			t.Fatal(err)
		}
		h, err := s.handmade("ResourceX")
		if err != nil {
			t.Fatal(err)
		}
		return s.functionTexts(h)["a"]
	}
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"{ValidateFunc: validation.IntBetween(0, 65535)}", "PropShared", true},
		{"{ValidateFunc: validation.IntBetween(0, 65535)}", "{ValidateFunc: Validation64k}", true},
		{"{ValidateFunc: validation.IntBetween(0, 65535)}", "{ValidateDiagFunc: validation.ToDiagFunc(Validation64k)}", true},
		{`{ValidateFunc: validation.StringInSlice([]string{"b", "a"}, false)}`, `{ValidateFunc: validation.StringInSlice([]string{"a", "b"}, false)}`, true},
		{`{ValidateFunc: validation.StringInSlice([]string{"a", "b"}, true)}`, `{ValidateFunc: validation.StringInSlice([]string{"a", "b"}, false)}`, false},
		{"{ValidateFunc: validation.IsCIDR}", "{}", false},
		{"{ValidateFunc: validation.IsCIDR}", "{ValidateFunc: ValidationIpAddress}", false},
		{"{DiffSuppressFunc: NotUserProvidedOr(TimeEqual)}", "{DiffSuppressFunc: NotUserProvidedOr(MacAddressEqual)}", false},
		{`PropWords("one", "a", "b")`, `PropWords("two", "b", "a")`, true},
		{`PropWords("one", "a", "b")`, `PropWords("one", "a", "c")`, false},
		{"{Elem: &schema.Schema{Type: schema.TypeString}}", "{Elem: ListElem()}", false},
	} {
		a, b := texts(c.a), texts(c.b)
		if maps.Equal(a, b) != c.same {
			t.Errorf("%s: %v\n%s: %v\nthe same: want %v", c.a, a, c.b, b, c.same)
		}
	}
}

// The samples have the words of the validation by hand.
func TestValidationSamples(t *testing.T) {
	f := testFacts(t)
	src, err := loadSources("../../routeros")
	if err != nil {
		t.Fatal(err)
	}
	h, err := src.handmade("ResourcePPPSecret")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.wordsOf(), "isdn") {
		t.Errorf("no isdn in %s", strings.Join(h.wordsOf(), " "))
	}
	if !slices.Contains(f.validationSamples("/ppp/secret"), "!192.0.2.1") {
		t.Error("no value with !")
	}
}

// Every field of a schema is compared, also one that no resource has yet.
func TestDescribeSchema(t *testing.T) {
	kind := reflect.TypeFor[schema.Schema]()
	for _, name := range described {
		if _, ok := kind.FieldByName(name); !ok {
			t.Errorf("a schema has no field %s", name)
		}
	}
	plain := describeSchema(&schema.Schema{Type: schema.TypeString}, nil)
	for i := range kind.NumField() {
		field := kind.Field(i)
		s := &schema.Schema{Type: schema.TypeString}
		switch v := reflect.ValueOf(s).Elem().Field(i); field.Type.Kind() {
		case reflect.Bool:
			v.SetBool(true)
		case reflect.String:
			v.SetString("x")
		case reflect.Int:
			v.SetInt(int64(schema.TypeInt)) // for the type, too
		case reflect.Slice:
			v.Set(reflect.ValueOf([]string{"x"}))
		case reflect.Func:
			v.Set(reflect.MakeFunc(field.Type, func([]reflect.Value) []reflect.Value {
				out := make([]reflect.Value, field.Type.NumOut())
				for i := range out {
					out[i] = reflect.Zero(field.Type.Out(i))
				}
				return out
			}))
		default: // Default and Elem
			v.Set(reflect.ValueOf(&schema.Schema{Type: schema.TypeInt}))
		}
		if got := describeSchema(s, nil); maps.Equal(got, plain) {
			t.Errorf("nobody compares %s", field.Name)
		}
	}
}

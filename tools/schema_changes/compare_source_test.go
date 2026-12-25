package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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

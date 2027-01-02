package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// The table of the provider is what make generate writes.
func TestWriteOnlyTable(t *testing.T) {
	secrets, err := writeOnlySecrets(routeros.Provider().ResourcesMap, writeOnlyFirst)
	if err != nil {
		t.Fatal(err)
	}
	want, err := writeOnlySource(secrets)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("..", "..", writeOnlyFile))
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s is out of date (%v): run make generate", writeOnlyFile, err)
	}
}

func TestWriteOnlySecrets(t *testing.T) {
	secret := func(change func(*schema.Schema)) *schema.Schema {
		s := &schema.Schema{Type: schema.TypeString, Optional: true, Sensitive: true}
		change(s)
		return s
	}
	plain := func(*schema.Schema) {}
	resource := func(s map[string]*schema.Schema) map[string]*schema.Resource {
		s[routeros.MetaResourcePath] = routeros.PropResourcePath("/x")
		return map[string]*schema.Resource{"it": {Schema: s}, "other": {Schema: map[string]*schema.Schema{"key": secret(plain)}}}
	}
	secrets, err := writeOnlySecrets(resource(map[string]*schema.Schema{
		"b": secret(plain), "a": secret(func(s *schema.Schema) { s.Required, s.Optional = true, false }),
		"read": secret(func(s *schema.Schema) { s.Computed, s.Optional = true, false }), "name": {Type: schema.TypeString, Optional: true},
	}), []string{"it"})
	if err != nil || len(secrets) != 1 || !slices.Equal(secrets["it"], []string{"a", "b"}) {
		t.Errorf("got %v and %v", secrets, err)
	}
	for want, s := range map[string]map[string]*schema.Schema{
		"no text":                {"a": secret(func(s *schema.Schema) { s.Type = schema.TypeMap })},
		"needs a new item":       {"a": secret(func(s *schema.Schema) { s.ForceNew = true })},
		"can make the value":     {"a": secret(func(s *schema.Schema) { s.Computed = true })},
		"attribute of that name": {"a": secret(plain), "a_wo": {Type: schema.TypeString, Optional: true}},
		"into the state":         {"a": secret(func(s *schema.Schema) { s.DiffSuppressFunc = routeros.AlwaysPresentNotUserProvided })},
		"writeOnlyFirst has it":  {"a": {Type: schema.TypeString, Optional: true}},
	} {
		if secrets, err := writeOnlySecrets(resource(maps.Clone(s)), []string{"it"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v and the error %v, want one with %q", secrets, err, want)
		}
	}
}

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
	secrets, without, err := writeOnlySecrets(routeros.Provider().ResourcesMap, writeOnlyFirst)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Join(without, "\n")
	for _, line := range []string{"routeros_system_certificate.import.key_file_content: it is inside a block", "routeros_wifi.security: it is no text", "routeros_radius.secret: not yet"} {
		if !strings.Contains(lines, line) {
			t.Errorf("the list has no %q", line)
		}
	}
	if len(secrets)+len(without) != 121 { // ADR-0005 has the number.
		t.Errorf("the provider sends %d secrets", len(secrets)+len(without))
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
		return map[string]*schema.Resource{"it": {Schema: s}, "other": {Schema: map[string]*schema.Schema{routeros.MetaResourcePath: routeros.PropResourcePath("/y"), "key": secret(plain)}}}
	}
	secrets, without, err := writeOnlySecrets(resource(map[string]*schema.Schema{
		"b": secret(plain), "a": secret(func(s *schema.Schema) { s.Required, s.Optional = true, false }),
		"read": secret(func(s *schema.Schema) { s.Computed, s.Optional = true, false }), "name": {Type: schema.TypeString, Optional: true},
	}), []string{"it"})
	if err != nil || len(secrets) != 1 || !slices.Equal(secrets["it"], []string{"a", "b"}) || len(without) != 1 || !strings.HasPrefix(without[0], "other.key: not yet") {
		t.Errorf("got %v, %v and %v", secrets, without, err)
	}
	for want, s := range map[string]map[string]*schema.Schema{
		"no text":                    {"a": secret(func(s *schema.Schema) { s.Type = schema.TypeMap })},
		"needs a new item":           {"a": secret(func(s *schema.Schema) { s.ForceNew = true })},
		"can make the value":         {"a": secret(func(s *schema.Schema) { s.Computed = true })},
		"attribute of that name":     {"a": secret(plain), "a_wo": {Type: schema.TypeString, Optional: true}},
		"inside a block":             {"a": {Type: schema.TypeList, Optional: true, Elem: &schema.Resource{Schema: map[string]*schema.Schema{"b": secret(plain)}}}},
		"another attribute needs it": {"a": secret(plain), "b": {Type: schema.TypeString, Optional: true, RequiredWith: []string{"a"}}},
		"into the state":             {"a": secret(func(s *schema.Schema) { s.DiffSuppressFunc = routeros.AlwaysPresentNotUserProvided })},
		"writeOnlyFirst has it":      {"a": {Type: schema.TypeString, Optional: true}},
	} {
		if secrets, _, err := writeOnlySecrets(resource(maps.Clone(s)), []string{"it"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v and the error %v, want one with %q", secrets, err, want)
		}
	}
}

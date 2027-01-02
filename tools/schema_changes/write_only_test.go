package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// The table of the provider is what make generate writes.
func TestWriteOnlyTable(t *testing.T) {
	secrets, without := writeOnlySecrets(routeros.Provider().ResourcesMap)
	for name, why := range map[string]string{"routeros_system_certificate.import.key_file_content": "inside a block", "routeros_wifi.security": "no text"} {
		if !slices.ContainsFunc(without, func(s [2]string) bool { return s[0] == name && strings.Contains(s[1], why) }) {
			t.Errorf("the list does not have %s, %s", name, why)
		}
	}
	// The guide lists the same ones, by resource.
	guide, err := os.ReadFile(filepath.Join("..", "..", "templates", "guides", "write_only_secrets.md"))
	if err != nil {
		t.Fatal(err)
	}
	listed, names := regexp.MustCompile("(?m)^\\| `(routeros_\\w+)` \\| (.*) \\|$").FindAllStringSubmatch(string(guide), -1), map[string][]string{}
	for _, secret := range without {
		resource, name, _ := strings.Cut(secret[0], ".")
		names[resource] = append(names[resource], "`"+name+"`")
	}
	for _, row := range listed {
		if row[2] != strings.Join(names[row[1]], ", ") {
			t.Errorf("the guide has %s without a pair for %s, want %s", row[2], row[1], names[row[1]])
		}
		delete(names, row[1])
	}
	if len(names) > 0 {
		t.Errorf("the guide does not say that these have no pair: %v", names)
	}
	with := 0
	for _, names := range secrets {
		with += len(names)
	}
	if with != 81 || len(without) != 40 { // ADR-0005 has the numbers.
		t.Errorf("%d secrets have a twin, and %d have none", with, len(without))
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
	secrets, without := writeOnlySecrets(resource(map[string]*schema.Schema{
		"b": secret(plain), "a": secret(func(s *schema.Schema) { s.Required, s.Optional = true, false }),
		"read": secret(func(s *schema.Schema) { s.Computed, s.Optional = true, false }), "name": {Type: schema.TypeString, Optional: true},
	}))
	if len(secrets) != 2 || !slices.Equal(secrets["it"], []string{"a", "b"}) || !slices.Equal(secrets["other"], []string{"key"}) || len(without) != 0 {
		t.Errorf("got %v and %v", secrets, without)
	}
	for want, s := range map[string]map[string]*schema.Schema{
		"no text":                    {"a": secret(func(s *schema.Schema) { s.Type = schema.TypeMap })},
		"needs a new item":           {"a": secret(func(s *schema.Schema) { s.ForceNew = true })},
		"can make the value":         {"a": secret(func(s *schema.Schema) { s.Computed = true })},
		"attribute of that name":     {"a": secret(plain), "a_wo": {Type: schema.TypeString, Optional: true}},
		"inside a block":             {"a": {Type: schema.TypeList, Optional: true, Elem: &schema.Resource{Schema: map[string]*schema.Schema{"b": secret(plain)}}}},
		"another attribute needs it": {"a": secret(plain), "b": {Type: schema.TypeString, Optional: true, RequiredWith: []string{"a"}}},
		"into the state":             {"a": secret(func(s *schema.Schema) { s.DiffSuppressFunc = routeros.AlwaysPresentNotUserProvided })},
	} {
		secrets, without := writeOnlySecrets(resource(maps.Clone(s)))
		if len(without) != 1 || !strings.HasPrefix(without[0][0], "it.") || !strings.Contains(without[0][1], want) || slices.Contains(secrets["it"], "a") {
			t.Errorf("got %v and %v, want none for the secret, with %q", secrets, without, want)
		}
	}
}

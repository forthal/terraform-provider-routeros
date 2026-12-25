package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestConvert compares own/ with what the converter makes of the data now, and
// checks the values against careful.
func TestConvert(t *testing.T) {
	files, err := convertAll("../../..")
	if err != nil {
		t.Fatal(err)
	}
	have, err := filepath.Glob("own/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range have {
		if files[strings.TrimSuffix(filepath.Base(file), ".yaml")] == nil {
			t.Errorf("%s: no resource with plain functions, or one with its own part already: delete it", file)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		b, err := os.ReadFile(filepath.Join("own", name+".yaml"))
		if err != nil || !bytes.Equal(b, files[name]) {
			t.Errorf("own/%s.yaml is not up to date: go run ./tools/schema_changes/test_values -convert", name)
		}
		checkFile(t, name, files[name])
	}
}

type values map[string][2]yaml.Node

func checkFile(t *testing.T, name string, b []byte) {
	var own struct {
		Careful map[string]carefulRule
		Setup   struct{ Set, Other map[string]string }
		Test    struct {
			Values values
			Fixed  map[string]string
			Apart  []struct {
				With   map[string]yaml.Node
				Values values
			}
		}
	}
	if err := yaml.Unmarshal(b, &own); err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	plain := func(n yaml.Node) string { return yesNo(n.Value) }
	always := own.Test.Values["disabled"]
	allowed := func(attr string, n yaml.Node, off bool) {
		rule, ok := own.Careful[attr]
		if !ok || n.Kind != yaml.ScalarNode || slices.Contains(rule.Only, plain(n)) || off && slices.Contains(rule.Disabled, plain(n)) {
			return
		}
		t.Errorf("%s: careful does not allow %s = %s", name, attr, n.Value)
	}
	off := plain(always[0]) == "yes" && plain(always[1]) == "yes"
	pairs := func(where string, v values, off bool) {
		for attr, pair := range v {
			allowed(attr, pair[0], off)
			allowed(attr, pair[1], off)
			one, err1 := yaml.Marshal(&pair[0])
			two, err2 := yaml.Marshal(&pair[1])
			if err1 != nil || err2 != nil {
				t.Errorf("%s: %s: %s: %v %v", name, where, attr, err1, err2)
			}
			if bytes.Equal(one, two) != (own.Test.Fixed[attr] != "") {
				t.Errorf("%s: %s: %s: want two values, or the same twice and a reason in fixed", name, where, attr)
			}
		}
	}
	// The probe writes these, and a list word by word.
	for _, item := range []map[string]string{own.Setup.Set, own.Setup.Other} {
		for arg, value := range item {
			for _, v := range strings.Split(value, ",") {
				allowed(strings.ReplaceAll(arg, "-", "_"), yaml.Node{Kind: yaml.ScalarNode, Value: v}, item["disabled"] == "yes")
			}
		}
	}
	pairs("values", own.Test.Values, off)
	for _, a := range own.Test.Apart {
		with := a.With["disabled"]
		for attr, n := range a.With {
			allowed(attr, n, off || plain(with) == "yes")
			if _, both := a.Values[attr]; both {
				t.Errorf("%s: apart: %s is in with and in values", name, attr)
			}
		}
		pairs("apart", a.Values, off || plain(with) == "yes")
	}
}

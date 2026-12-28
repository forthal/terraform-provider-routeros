package main

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Some arguments show a default after an unset. The own part says it, for one that an unset clears.
func TestGenerateDefaults(t *testing.T) {
	f := presenceFacts(t, map[string]string{"7.25.3": ""}, "")
	own, err := readOwnPart("routeros_test", []byte(gmpPart))
	if err != nil {
		t.Fatal(err)
	}
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	for why, want := range map[string]string{"A test.": `defaults: map[string]ownSpelling{ "exclude": {as: true, why: "A test."},`, "": "test.defaults: no reason for exclude"} {
		own.Test.Defaults = map[string]ownSpelling{"exclude": {As: yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}, Why: why}}
		text, err := f.testReleases(g, map[string]testPair{"exclude": {}})
		if err != nil {
			text += err.Error()
		}
		if !strings.Contains(strings.Join(strings.Fields(text), " "), want) {
			t.Errorf("want %s, got %v", want, text)
		}
	}
}

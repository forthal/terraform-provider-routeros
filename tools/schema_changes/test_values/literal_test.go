package main

import (
	"go/parser"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLiteralNode(t *testing.T) {
	for in, want := range map[string]any{"-75": -75, "-2.5": -2.5, "75": 75, `"-75"`: "-75", "true": true} {
		e, err := parser.ParseExpr(in)
		if err != nil {
			t.Fatal(err)
		}
		n, err := literalNode(e)
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		b, err := yaml.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		var got any
		if err := yaml.Unmarshal(b, &got); err != nil || got != want {
			t.Errorf("%s: read back as %T %v (%v), want %T %v", in, got, got, err, want, want)
		}
	}
	for _, in := range []string{"!true", "+75", "-x", `-"75"`, "^75", "-'a'", "-(75)"} {
		e, err := parser.ParseExpr(in)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := literalNode(e); err == nil {
			t.Errorf("%s: got %q, want an error", in, n.Value)
		}
	}
}

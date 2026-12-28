package main

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

var reResourceName = regexp.MustCompile(`\brouteros_[a-z0-9_]*[a-z0-9]`)

// namedResources finds the resources that the documentation of an own part names, and that neither the provider nor
// another own part has: a reader looks for them in vain. Where a name ends with _*, some have to begin like that.
func namedResources(all []*generated) error {
	p := routeros.Provider()
	have := slices.Concat(slices.Collect(maps.Keys(p.ResourcesMap)), slices.Collect(maps.Keys(p.DataSourcesMap)))
	for _, g := range all {
		have = append(have, g.own.Resource)
	}
	var errs []error
	for _, g := range all {
		texts := []string{g.own.Description, g.own.Example}
		for _, a := range g.own.Attributes {
			texts = append(texts, a.Description)
		}
		text := strings.Join(texts, "\n")
		var missing []string
		for _, at := range reResourceName.FindAllStringIndex(text, -1) {
			name := text[at[0]:at[1]]
			if strings.HasPrefix(text[at[1]:], "_*") && slices.ContainsFunc(have, func(h string) bool { return strings.HasPrefix(h, name+"_") }) {
				continue
			}
			if !slices.Contains(have, name) {
				missing = append(missing, name)
			}
		}
		if missing = uniqueSorted(missing); len(missing) > 0 {
			errs = append(errs, fmt.Errorf("%s: the documentation names %s, which the provider does not have", g.own.Resource, strings.Join(missing, ", ")))
		}
	}
	return errors.Join(errs...)
}

var reStartsWithNumber = regexp.MustCompile(`^[0-9]`)

var reDigits, reLetters = regexp.MustCompile(`[0-9]+`), regexp.MustCompile(`[A-Za-z]+`)

// valueShape has one digit for each number and one letter for each word: 10M and 2M are the same, and 2M/1M is not.
func valueShape(v string) string {
	return reLetters.ReplaceAllString(reDigits.ReplaceAllString(v, "0"), "a")
}

// untriedExample asks for a test of a value of the example that is written like none that RouterOS was given. It is for
// an attribute without a check of its own: the syntax does not say how it is written, so nobody knows whether RouterOS
// takes the value, or gives it back in another form. Only what begins with a number is asked about: other values are
// names, and of an address the probe knows the forms.
func (f *facts) untriedExample(g *generated, name, arg string) error {
	if _, err := f.addressesOf(g.own.Menu, arg); err == nil {
		return nil
	}
	tried := map[string]bool{}
	add := func(v string) { tried[valueShape(v)] = true }
	for _, p := range f.probes {
		for _, v := range p.Args[g.own.Menu+" "+arg].Values {
			add(v)
		}
	}
	for _, r := range f.reads {
		for v := range r[g.own.Menu+" "+arg].shown {
			add(v)
		}
	}
	for _, pair := range slices.Concat([]map[string]ownPair{g.own.Test.Values}, apartValues(g.own)) {
		for _, node := range pair[name] {
			var v string
			if node.Decode(&v) == nil {
				add(v)
			}
		}
	}
	var spelled string
	if node := g.own.Test.Spelled[name].As; node.Decode(&spelled) == nil {
		add(spelled)
	}
	file, diags := hclsyntax.ParseConfig([]byte(g.own.Example), "example", hcl.InitialPos)
	if diags.HasErrors() {
		return nil // exampleLabel says so
	}
	for _, b := range file.Body.(*hclsyntax.Body).Blocks {
		if b.Type != "resource" || len(b.Labels) != 2 || b.Labels[0] != g.own.Resource || b.Body.Attributes[name] == nil {
			continue
		}
		v, diags := b.Body.Attributes[name].Expr.Value(nil)
		if diags.HasErrors() || v.Type() != cty.String || !reStartsWithNumber.MatchString(v.AsString()) || tried[valueShape(v.AsString())] {
			continue
		}
		return fmt.Errorf("the example has %q, and RouterOS was never given a value like it: put one into test.values", v.AsString())
	}
	return nil
}

func apartValues(o *ownPart) []map[string]ownPair {
	var out []map[string]ownPair
	for _, a := range o.Test.Apart {
		out = append(out, a.Values)
	}
	return out
}

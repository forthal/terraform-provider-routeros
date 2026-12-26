package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// An answer in an own part that changes nothing: the author of a part takes it for what
// the resource does, and it is not. So each one is taken away once, and without it either
// a file is another one, or the generator asks for it.

// idleKeys are the keys whose entries are answers that the generator acts on. The others are
// for the probe and the tests (setup, careful, test, probe), or texts.
var idleKeys = []string{"removal", "replaced", "secrets", "not_secrets", "ordered", "skipped", "left_out", "not_shown",
	"in_use", "harmless", "rename", "required"}

// idleAttributeKeys are those in the entry of an attribute. The answers about the kind of value
// (list, order, words) can be there from before the probe measured the same: that
// misleads nobody, and only one that says something else than the resource is refused (untrue).
var idleAttributeKeys = []string{"words", "quiet", "use", "habits", "default", "reads", "own"}

// ownAnswer is one answer of an own part, and how to take it out of the document.
type ownAnswer struct {
	where, attribute string
	without          func() (undo func())
}

// answersIn are the answers of a part, in the order of the file.
func answersIn(doc *yaml.Node) (out []ownAnswer) {
	if len(doc.Content) == 0 {
		return nil
	}
	cut := func(n *yaml.Node, i, count int) func() func() {
		return func() func() {
			was := n.Content
			n.Content = slices.Delete(slices.Clone(was), i, i+count)
			return func() { n.Content = was }
		}
	}
	pairs := func(n *yaml.Node, f func(key string, value *yaml.Node, i int)) {
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				f(n.Content[i].Value, n.Content[i+1], i)
			}
		}
	}
	root := doc.Content[0]
	pairs(root, func(key string, value *yaml.Node, i int) {
		switch {
		case key == "attributes":
			pairs(value, func(name string, entry *yaml.Node, _ int) {
				pairs(entry, func(k string, v *yaml.Node, j int) {
					where := "attributes: " + name + ": " + k
					switch {
					case !slices.Contains(idleAttributeKeys, k):
					case v.Kind == yaml.SequenceNode:
						for at, item := range v.Content {
							text := item.Value
							pairs(item, func(k string, v *yaml.Node, _ int) {
								if k == "set" {
									text = v.Value
								}
							})
							out = append(out, ownAnswer{where + ": " + text, name, cut(v, at, 1)})
						}
					case v.Kind == yaml.MappingNode:
						pairs(v, func(value string, _ *yaml.Node, at int) {
							out = append(out, ownAnswer{where + ": " + value, name, cut(v, at, 2)})
						})
					default:
						out = append(out, ownAnswer{where, name, cut(entry, j, 2)})
					}
				})
			})
		case !slices.Contains(idleKeys, key):
		case key == "removal":
			pairs(value, func(way string, names *yaml.Node, _ int) {
				for at, name := range names.Content {
					out = append(out, ownAnswer{"removal: " + way, name.Value, cut(names, at, 1)})
				}
			})
		case value.Kind == yaml.MappingNode:
			pairs(value, func(name string, _ *yaml.Node, at int) {
				out = append(out, ownAnswer{key, name, cut(value, at, 2)})
			})
		case value.Kind == yaml.SequenceNode:
			for at, name := range value.Content {
				out = append(out, ownAnswer{key, name.Value, cut(value, at, 1)})
			}
		default:
			out = append(out, ownAnswer{key, "", cut(root, i, 2)})
		}
	})
	return out
}

// idleAnswers refuses the answers of a part that change nothing.
func (f *facts) idleAnswers(name string, b []byte) error {
	files := func(b []byte) (*generated, map[string]string, error) {
		own, err := readOwnPart(name, b)
		if err != nil {
			return nil, nil, err
		}
		g, err := f.generate(own)
		if err != nil {
			return nil, nil, err
		}
		out, err := f.outputs("", []*generated{g}, true)
		return g, out, err
	}
	g, want, err := files(b)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return err
	}
	errs := g.untrue()
	for _, answer := range answersIn(&doc) {
		undo := answer.without()
		less, err := yaml.Marshal(&doc)
		undo()
		if err != nil {
			return err
		}
		if _, got, err := files(less); err != nil || !maps.Equal(got, want) {
			continue
		}
		if strings.HasSuffix(answer.where, ": words") && g.checksWords(answer.attribute) == (g.own.Attributes[answer.attribute].Words == "closed") {
			continue
		}
		where := answer.where
		if answer.attribute != "" && !strings.Contains(where, "attributes: ") {
			where += ": " + answer.attribute
		}
		errs = append(errs, fmt.Errorf("%s: %s changes nothing in the generated files: %s; leave it out", g.own.Resource, where, g.shadowOf(answer)))
	}
	return errors.Join(errs...)
}

// untrue are the answers about lists that the resource does not follow, as the probe has
// measured something else.
func (g *generated) untrue() (errs []error) {
	for _, a := range g.attributes {
		own := g.own.Attributes[a.name]
		if own.Use != "" || a.kind == "" || a.kind == "Block" || a.kind == "Map" {
			continue
		}
		if _, ok := own.sets("Type"); ok {
			continue
		}
		list := a.kind == "List" || a.kind == "Set"
		if own.List != nil && *own.List != list {
			errs = append(errs, fmt.Errorf("%s: %s: list: %v, and RouterOS showed the probe something else, so the attribute is a %s: leave it out", g.own.Resource, a.name, *own.List, a.kind))
		}
		if own.Order != "" && list && (own.Order == "nothing") != (a.kind == "Set") {
			errs = append(errs, fmt.Errorf("%s: %s: order: %s, and RouterOS showed the probe something else, so the attribute is a %s: leave it out", g.own.Resource, a.name, own.Order, a.kind))
		}
	}
	return errs
}

// checksWords tells whether an attribute refuses a word that is not on a list.
func (g *generated) checksWords(name string) bool {
	return slices.ContainsFunc(g.attributes, func(a genAttribute) bool {
		return a.name == name && slices.ContainsFunc(a.fields, func(f field) bool {
			return (f.name == "ValidateFunc" || f.name == "Elem" || f.name == "ValidateDiagFunc") && strings.Contains(f.value, `"`)
		})
	})
}

// shadowOf says what decides in the place of an answer that changes nothing.
func (g *generated) shadowOf(answer ownAnswer) string {
	i := slices.IndexFunc(g.attributes, func(a genAttribute) bool { return a.name == answer.attribute })
	if i < 0 {
		return "the resource is the same without it"
	}
	a := g.attributes[i]
	own := g.own.Attributes[a.name]
	_, helper, _ := strings.Cut(a.helper, ": ")
	helper, _, _ = strings.Cut(helper, "(")
	compare := ""
	for _, field := range a.fields {
		if field.name == "DiffSuppressFunc" {
			compare = field.value
		}
	}
	switch {
	case slices.Contains([]string{"PropEnabled", "PropDisabledRw"}, helper):
		return helper + " keeps the value of the router when the attribute is removed, and the plan shows nothing"
	case helper != "":
		return helper + " has the whole attribute"
	case g.service(a.name) && strings.HasPrefix(answer.where, "removal"):
		return "a removal turns the service off by itself"
	case strings.HasPrefix(answer.where, "removal") && compare != "":
		return compare + " decides what the plan shows of a removal"
	case own.Use != "":
		return own.Use + " has the whole attribute"
	}
	return "the generator does the same without it"
}

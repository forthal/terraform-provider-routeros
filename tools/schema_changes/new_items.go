package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
)

// newItem is what RouterOS says about disabled for an item that was added without it, by release: a line of new_items.txt.
// "" is no answer.
type newItem map[string]string

var reNewItem = regexp.MustCompile(`^(\d+\.\d+[\w.]*)=(?:-/)?(true|false|)$`)

// loadNewItems reads new_items.txt, by menu.
func loadNewItems(file string) (map[string]newItem, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	out := map[string]newItem{}
	for i, line := range strings.Split(string(b), "\n") {
		words := strings.Fields(line)
		if len(words) == 0 || words[0] == "#" {
			continue
		}
		item := newItem{}
		err := errors.New("want a menu, and then release=true or false for each release, with -/ before it where only get has the answer")
		if _, twice := out[words[0]]; twice {
			err = errors.New("the menu is there twice")
		} else if strings.HasPrefix(words[0], "/") && len(words) > 1 {
			err = nil
			for _, word := range words[1:] {
				m := reNewItem.FindStringSubmatch(word)
				if m == nil {
					err = fmt.Errorf("%q is no answer of a release", word)
					break
				}
				if _, twice := item[m[1]]; twice {
					err = fmt.Errorf("%q is the second answer of this release", word)
					break
				}
				item[m[1]] = m[2]
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", file, i+1, err)
		}
		out[words[0]] = item
	}
	return out, nil
}

// disabled is what a removed line sets disabled to: what a new item has. ok is false where the releases differ, and where
// one has no answer.
func (n newItem) disabled() (value string, ok bool) {
	for _, release := range slices.Sorted(maps.Keys(n)) {
		says := n[release]
		if says == "" || value != "" && value != says {
			return "", false
		}
		value = says
	}
	return value, value != ""
}

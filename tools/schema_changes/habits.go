package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// What the resources written by hand have in common, and the standard does not
// make. Each would otherwise be an entry "old" with the same reason in a hundred
// places. A resource that is new has none of them.
var habits = map[string]string{
	"unchecked":      "Any value passes. A check could refuse a configuration that works, so it comes with the next major release.",
	"uncompared":     "Another way to write the same value is a change.",
	"computed":       "What the router has goes into the state also when the configuration leaves it out.",
	"read_only":      "RouterOS takes a value, and the resource only shows it.",
	"required":       "The resource asks for a value that RouterOS does not need.",
	"optional":       "The resource does not ask for a value that RouterOS needs.",
	"no_description": "There is none in the documentation.",
}

// oldDefault is the reason of default.
const oldDefault = "a default of the provider, sent when the configuration leaves the attribute out (ADR-0005 adds no new ones)"

func (a ownAttribute) checkHabits(existing bool) error {
	for _, h := range a.Habits {
		if habits[h] == "" {
			return fmt.Errorf("habits: no %s, only %s", h, strings.Join(slices.Sorted(maps.Keys(habits)), ", "))
		}
	}
	if !existing && (len(a.Habits) > 0 || a.Default != nil) {
		return fmt.Errorf("habits and default are for a resource that was there before (existing: true)")
	}
	return nil
}

// standard tells whether an attribute has nothing that changes the standard one.
func (a ownAttribute) standard() bool {
	return len(a.Own) == 0 && len(a.Habits) == 0 && a.Default == nil && a.Since == ""
}

// withHabits changes the standard fields to what the provider has always done.
func (a ownAttribute) withHabits(fields []field, kind string) []field {
	set := func(name, to string) { fields = changed(fields, []ownChange{{Set: name, To: to}}) }
	has := func(name string) string {
		if i := slices.IndexFunc(fields, func(f field) bool { return f.name == name }); i >= 0 {
			return fields[i].value
		}
		return ""
	}
	for _, h := range a.Habits {
		switch h {
		case "unchecked":
			set("ValidateFunc", "")
			if has("Elem") != "" {
				set("Elem", "&schema.Schema{Type: schema.TypeString}")
			}
		case "uncompared":
			set("DiffSuppressFunc", "")
		case "computed":
			set("Computed", "true")
		case "read_only":
			set("Optional", "")
			set("Required", "")
			set("ValidateFunc", "")
			set("DiffSuppressFunc", "")
			set("Computed", "true")
		case "required":
			set("Optional", "")
			set("DiffSuppressFunc", strings.TrimSuffix(has("DiffSuppressFunc"), "AlwaysPresentNotUserProvided"))
			set("Required", "true")
		case "optional":
			set("Required", "")
			set("Optional", "true")
		case "no_description":
			set("Description", "")
		}
	}
	if a.Default != nil {
		if to, ok := a.sets("Type"); ok {
			kind = strings.TrimPrefix(to, "schema.Type")
		}
		value := *a.Default
		if kind == "String" {
			value = strconv.Quote(value)
		}
		set("Default", value)
		if has("DiffSuppressFunc") == "AlwaysPresentNotUserProvided" {
			set("DiffSuppressFunc", "")
		}
	}
	return fields
}

// comment names the habits of an attribute in the code.
func (a ownAttribute) comment() string {
	names := slices.Clone(a.Habits)
	if a.Default != nil {
		names = append(names, "default")
	}
	if len(names) == 0 {
		return ""
	}
	return "// Old: " + strings.Join(names, ", ") + " (tools/schema_changes/habits.go).\n"
}

package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The recipes: how each kind of task is done here. They are once in a report, and a
// task names the ones that it needs.
//
//go:embed news/*.md news/*.tmpl
var newsFiles embed.FS

const (
	recipeMeasure   = "measure"
	recipeMenu      = "new-menu"
	recipeGenerated = "argument-generated"
	recipeByHand    = "argument-by-hand"
	recipeReadOnly  = "read-only"
	recipeGone      = "gone-or-changed"
	recipeCommand   = "new-command"
	recipeFinish    = "finish"
)

// recipeOrder is the order in the report.
var recipeOrder = []string{recipeMeasure, recipeMenu, recipeGenerated, recipeByHand, recipeReadOnly, recipeGone, recipeCommand, recipeFinish}

// testValuesDir has the test values of the resources by hand.
const testValuesDir = "tools/schema_changes/test_values"

// whatToDo adds the decisions, the recipes, the files and the commands to a task.
func (b *newsBuilder) whatToDo(t *newsTask) {
	if t.Kind == newsMenu || t.Kind == newsWithout {
		name := resourceName(t.Menu)
		t.Resources = []newsResource{{Name: name, File: "routeros/resource_" + strings.TrimPrefix(name, "routeros_") + ".go",
			OwnPart: resourcesDir + "/" + name + ".yaml", Proposal: true}}
	}
	if t.Title == "" {
		t.Title = map[string]string{
			newsGone:     "Changed or gone in " + code(t.Menu) + ", and the provider sends it: " + codes(argNames(t.Arguments)),
			newsCommand:  "New commands in " + code(t.Menu),
			newsArgument: "New in " + code(t.Menu) + ": " + codes(argNames(t.Arguments)),
			newsReadOnly: "New read-only fields in " + code(t.Menu) + ": " + codes(t.ReadOnly),
			newsMenu:     "New menu " + code(t.Menu),
		}[t.Kind]
	}
	if t.Kind == newsGone && len(t.Arguments) == 0 && strings.HasPrefix(t.Title, "Changed") {
		t.Title = code(t.Menu) + " lost a command that the provider uses"
	}
	b.decisions(t)

	secret := t.Kind != newsGone && (slices.ContainsFunc(argNames(t.Arguments), soundsSecret) || slices.ContainsFunc(t.ReadOnly, soundsSecret))
	unset := slices.ContainsFunc(t.Arguments, func(a newsArg) bool { return a.Unset })
	noUnset := slices.ContainsFunc(t.Arguments, func(a newsArg) bool { return !a.Unset })
	measured := !slices.ContainsFunc(t.Arguments, func(a newsArg) bool { return !a.Measured || !b.inDump(t.Menu, a.Name) })
	file := func(names ...string) {
		for _, name := range names {
			path, note, _ := strings.Cut(name, ": ")
			t.Files = append(t.Files, newsFile{path, note})
		}
	}
	run := func(format string, a ...any) { t.Run = append(t.Run, fmt.Sprintf(format, a...)) }
	done := func(format string, a ...any) { t.Done = append(t.Done, fmt.Sprintf(format, a...)) }
	recipe := func(name string) {
		if !slices.Contains(t.Recipes, name) {
			t.Recipes = append(t.Recipes, name)
		}
	}
	measure := func() {
		recipe(recipeMeasure)
		run("gh workflow run menu_probe.yml -R forthal/terraform-provider-routeros -f menus=%s", t.Menu)
		file(syntaxDir+"/", menusDir+"/", "tools/schema_changes/unset/", "tools/schema_changes/{lists,added,cleared,addresses,reads}/",
			"tools/schema_changes/generate.go: syntaxOrder")
	}

	switch t.Kind {
	case newsMenu, newsWithout:
		own := t.Resources[0].OwnPart
		measure()
		recipe(recipeMenu)
		file(own)
		run("go run ./tools/schema_changes -generate %s > %s", t.Menu, own)
		run("go run ./tools/schema_changes -generate %s", t.Resources[0].Name)
		run("make generate")
		done("`%s` has no `TODO`, and the command `-generate %s` names no gap.", own, t.Resources[0].Name)
	case newsArgument, newsReadOnly:
		if !measured {
			measure()
		}
		for _, r := range t.Resources {
			if t.Kind == newsReadOnly {
				recipe(recipeReadOnly)
			}
			if r.OwnPart != "" {
				if t.Kind == newsArgument {
					recipe(recipeGenerated)
					file(protectiveFile + ": when a removed line lets in more than before")
				}
				file(r.OwnPart)
				run("go run ./tools/schema_changes -generate %s", r.Name)
				run("make generate")
				done("`make generate` names no gap of `%s`, and changes nothing when it runs again.", r.Name)
				continue
			}
			if t.Kind == newsArgument {
				recipe(recipeByHand)
			}
			file(r.File)
			for _, test := range testFiles(r.File) {
				file(test)
			}
			if t.Kind == newsArgument {
				file("routeros/mikrotik_min_version.go", protectiveFile+": when a removed line lets in more than before")
				if noUnset {
					file("routeros/mikrotik_clearing_rules.go", "routeros/mikrotik_clear_fields_menus_test.go")
				}
				if unset {
					file("routeros/mikrotik_unset_fields.go", "routeros/mikrotik_unset_fields_menus_test.go")
				}
				if own := testValuesDir + "/own/" + r.Name + ".yaml"; fileExists(own) {
					file(testValuesDir+"/data/values-"+strings.Split(t.Menu, "/")[1]+".txt: two values for the tests", own+": generated")
					run("go run ./%s -convert", testValuesDir)
				}
				if !measured {
					file("tools/schema_changes/known_types.txt: only as long as no probe has a verdict", "tools/schema_changes/README.md: the same, \"Attributes without a verdict\"")
				}
			}
		}
		if t.Kind == newsReadOnly {
			done("A read on RouterOS %s does not warn about a field that is not in the schema.", b.New.Version)
		} else {
			done("A configuration with the attribute applies on RouterOS %s and plans nothing after that; on an older release the plan refuses it.", b.New.Version)
			done("Taking the line out of the configuration does what the documentation of the attribute says.")
		}
	case newsGone:
		recipe(recipeGone)
		for _, r := range t.Resources {
			if r.OwnPart != "" {
				file(r.OwnPart)
			} else {
				file(r.File)
			}
		}
		file("routeros/mikrotik_resource_drift.yaml: for another name", "routeros/mikrotik_compatibility.go: for another form, and for what is not sent",
			"routeros/provider_removed_lines_test.go: TestRemovedLineAfterDowngrade is a model for the test")
		if slices.ContainsFunc(t.Arguments, func(a newsArg) bool { return a.Gone }) {
			file("routeros/mikrotik_min_version.go: the model for a plan that refuses a field")
		}
		for _, ch := range []string{"long-term", "stable"} {
			run("make routeros-news RELEASE=%s:%s ONLY='%s'", ch, b.New.Version, t.Menu)
		}
		done("A configuration from before works as before on every supported release that takes it.")
		done("On RouterOS %s the plan refuses a configuration with a field that protects and is gone, and says what to do. With any other one the apply works, "+
			"and the plan after it is empty.", b.New.Version)
	case newsCommand:
		measure()
		recipe(recipeCommand)
		for _, r := range t.Resources {
			if r.OwnPart != "" {
				file(r.OwnPart)
			} else {
				file(r.File)
			}
		}
		done("A configuration from before plans nothing on RouterOS %s, and a destroy takes away no more than before, unless a person decided otherwise.", b.New.Version)
	}
	if secret {
		file("routeros/provider_hidden_secrets_acc_test.go: secretItems or secretsNotRead", "routeros/log_mask.go",
			"routeros/provider_sensitive_attributes_test.go: notSecret, when it is none")
	}
	recipe(recipeFinish)
	for _, c := range []string{"make docs", "go test -timeout 30m ./routeros ./tools/schema_changes/...", "make schema-check", "make lint"} {
		run("%s", c)
	}
	for _, r := range t.Resources {
		if example := "examples/resources/" + r.Name + "/"; t.Kind == newsMenu || t.Kind == newsWithout {
			file(example + ": generated")
		} else {
			file(example + ": only when it helps to understand the resource")
		}
		file(docsOf(r.Name) + ": generated")
		for _, name := range r.Also {
			file(docsOf(name) + ": generated")
		}
		for _, test := range testFiles(r.File) {
			if names := testNames(test); len(names) > 0 {
				run("make testacc RUN='^(%s)$'", strings.Join(names, "|"))
			}
		}
	}
	done("`go test -timeout 30m ./routeros ./tools/schema_changes/...`, `make schema-check` and `make lint` pass, and a second `make docs` changes nothing.")
	t.Files, t.Run = once(t.Files), once(t.Run)
	for _, name := range t.Recipes {
		text, err := newsFiles.ReadFile("news/" + name + ".md")
		if err != nil {
			panic(err) // the files are in the program
		}
		b.Recipes[name] = strings.TrimSpace(string(text))
	}
}

// inDump tells whether a syntax dump of any release has an argument.
func (b *newsBuilder) inDump(menu, arg string) bool {
	for _, d := range b.is.dumps {
		if _, ok := d.get(menu, arg); ok {
			return true
		}
	}
	return false
}

func argNames(args []newsArg) (names []string) {
	for _, a := range args {
		names = append(names, a.Name)
	}
	return names
}

// once takes the second of two equal entries out, and keeps the order.
func once[T comparable](s []T) []T {
	var out []T
	for _, v := range s {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// testFiles are the tests next to a Go file of a resource.
func testFiles(file string) (out []string) {
	for _, suffix := range []string{"_lifecycle_test.go", "_test.go"} {
		if name := strings.TrimSuffix(file, ".go") + suffix; fileExists(name) {
			out = append(out, name)
		}
	}
	return out
}

func fileExists(name string) bool {
	_, err := os.Stat(filepath.FromSlash(name))
	return err == nil
}

var reAccTest = regexp.MustCompile(`(?m)^func (TestAcc\w+)\(`)

// testNames are the acceptance tests in a file.
func testNames(file string) (names []string) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	for _, m := range reAccTest.FindAllStringSubmatch(string(b), -1) {
		names = append(names, m[1])
	}
	return names
}

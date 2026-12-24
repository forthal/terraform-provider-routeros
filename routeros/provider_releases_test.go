package routeros

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The acceptance tests in CI find only the releases of the provider that
// .github/actions/prepare-router fetched before them. It takes them from the constants that
// match this pattern of sed, so every test names its release with one of them.
const releaseConstants = `^const testAcc[A-Za-z]*Release = "\(.*\)"$`

func TestReleasesOfUpgradeTests(t *testing.T) {
	action, err := os.ReadFile("../.github/actions/prepare-router/action.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(action), "sed -n 's/"+releaseConstants+`/\1/p' routeros/*_test.go`) {
		t.Errorf("prepare-router does not look for %s in routeros/*_test.go", releaseConstants)
	}

	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	fetched, sources := map[string]bool{}, map[string][]byte{}
	constant := regexp.MustCompile("(?m)" + strings.NewReplacer(`\(`, `(`, `\)`, `)`).Replace(releaseConstants))
	for _, file := range files {
		if sources[file], err = os.ReadFile(file); err != nil {
			t.Fatal(err)
		}
		for _, c := range constant.FindAllString(string(sources[file]), -1) {
			fetched[strings.Fields(c)[1]] = true
		}
	}

	used := 0
	positions := token.NewFileSet()
	for _, file := range files {
		parsed, err := parser.ParseFile(positions, file, sources[file], parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			provider, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			fields := map[string]ast.Expr{}
			for _, e := range provider.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if key, ok := kv.Key.(*ast.Ident); ok {
						fields[key.Name] = kv.Value
					}
				}
			}
			source, _ := fields["Source"].(*ast.BasicLit)
			if fields["VersionConstraint"] == nil && (source == nil || source.Value != `"forthal/routeros"`) {
				return true
			}
			used++
			if version, ok := fields["VersionConstraint"].(*ast.Ident); !ok || !fetched[version.Name] {
				t.Errorf("%s: CI does not fetch this release: name it with a constant testAcc...Release", positions.Position(provider.Pos()))
			}
			return true
		})
	}
	if used == 0 || len(fetched) == 0 {
		t.Errorf("found %d tests that start from a release, and %d releases", used, len(fetched))
	}
}

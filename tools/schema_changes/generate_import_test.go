package main

import (
	"slices"
	"strings"
	"testing"
)

const (
	poolExample = "resource \"routeros_ip_pool\" \"lan\" {\n  name = \"lan-pool\"\n}\n"
	poolBlock   = "import {\n  to = routeros_ip_pool.lan\n  id = \"name=lan-pool\"\n}\n"
	poolCommand = `terraform import routeros_ip_pool.lan "name=lan-pool"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/pool get [print show-ids]]
terraform import routeros_ip_pool.lan "*1"
# A note.
`
)

// The block and the command come from import.sh of a resource by hand, and a second run changes nothing.
func TestReadImport(t *testing.T) {
	each := strings.Replace(poolExample, "{\n", "{\n  for_each = local.pools\n", 1)
	for name, tt := range map[string]struct{ command, example, block, written string }{
		"as people wrote it": {`#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/ get [print show-ids]]
# A note.
terraform import routeros_ip_pool.lan *1
#Or you can import a resource using one of its attributes
terraform import routeros_ip_pool.lan "name=xxx"`, poolExample, poolBlock, poolCommand},
		"as it is written": {poolCommand, poolExample, poolBlock, poolCommand},
		"settings": {"terraform import routeros_ip_pool.lan .", poolExample, strings.Replace(poolBlock, "name=lan-pool", ".", 1),
			"terraform import routeros_ip_pool.lan .\n"},
		"another attribute": {"terraform import routeros_ip_pool.lan 'comment=xxx'\nterraform import routeros_ip_pool.lan '*A'", poolExample,
			strings.Replace(poolBlock, "name=lan-pool", "*A", 1), `#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/ip/pool get [print show-ids]]
terraform import routeros_ip_pool.lan "*A"
#Or you can import a resource using one of its attributes
terraform import routeros_ip_pool.lan "comment=xxx"
`},
		"for_each": {`terraform import 'routeros_ip_pool.lan["a"]' "name=a"`, each,
			"import {\n  to = routeros_ip_pool.lan[\"a\"]\n  id = \"name=a\"\n}\n", `terraform import 'routeros_ip_pool.lan["a"]' "name=a"` + "\n"},
	} {
		e, err := readImport("routeros_ip_pool", "/ip/pool", tt.command, tt.example)
		if err != nil || e == nil {
			t.Errorf("%s: %v %v", name, e, err)
			continue
		}
		if e.block() != tt.block || e.command() != tt.written {
			t.Errorf("%s:\n%s%s", name, e.block(), e.command())
		}
	}
	for name, tt := range map[string]struct{ command, example, want string }{
		"no command":        {"#Settings cannot be imported.\n", poolExample, ""},
		"half a command":    {"terraform routeros_ip_pool.lan *1", poolExample, "not understood"},
		"another resource":  {"terraform import routeros_ip_pol.lan *1", poolExample, "routeros_ip_pol is another resource"},
		"another label":     {"terraform import routeros_ip_pool.wan *1", poolExample, "the example has no routeros_ip_pool.wan"},
		"two addresses":     {"terraform import routeros_ip_pool.lan *1\nterraform import routeros_ip_pool.wan name=a", poolExample, "different addresses"},
		"no address":        {"terraform import routeros_ip_pool *1", poolExample, "is no address"},
		"a bare name":       {"terraform import routeros_ip_pool.lan lan", poolExample, "the ID lan"},
		"for the shell":     {`terraform import routeros_ip_pool.lan "name=$(a)"`, poolExample, "the ID name=$(a)"},
		"no key":            {"terraform import routeros_ip_pool.lan *1", each, "the key is needed with for_each"},
		"a key for nothing": {`terraform import 'routeros_ip_pool.lan["a"]' *1`, poolExample, "the key is needed with for_each"},
	} {
		e, err := readImport("routeros_ip_pool", "/ip/pool", tt.command, tt.example)
		if e != nil || (err == nil) != (tt.want == "") || err != nil && !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v %v, want %q", name, e, err, tt.want)
		}
	}
}

// A generated resource shows its name, unless that is a secret or the example does not have it.
func TestImportExampleName(t *testing.T) {
	info, ok := testFacts(t).info("/ip/pool")
	if !ok {
		t.Fatal("no dump has the menu")
	}
	for name, tt := range map[string]struct {
		example string
		fields  []field
		ids     []string
		notes   int
	}{
		"a name":                  {poolExample, nil, []string{"name=lan-pool", "*1"}, 0},
		"a secret":                {poolExample, []field{{"Sensitive", "true"}}, []string{"*1"}, 1},
		"none in the example":     {strings.Replace(poolExample, "name =", "text =", 1), nil, []string{"*1"}, 0},
		"a reference in the text": {strings.Replace(poolExample, `"lan-pool"`, "local.name", 1), nil, []string{"*1"}, 0},
	} {
		g := &generated{own: &ownPart{Resource: "routeros_ip_pool", Menu: "/ip/pool", Example: tt.example}, info: info,
			attributes: []genAttribute{{name: "name", fields: tt.fields}}}
		e, err := g.importExample()
		if err != nil || !slices.Equal(e.ids, tt.ids) || len(e.notes) != tt.notes {
			t.Errorf("%s: %+v %v, want %q", name, e, err, tt.ids)
		}
	}
}

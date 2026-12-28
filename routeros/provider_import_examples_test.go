package routeros

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// noImportExample has the resources that the provider can import, and nobody can use.
var noImportExample = map[string]string{
	"routeros_bridge_mlag": "no supported release of RouterOS has the menu",
}

// importClient has one item, and keeps what the import asks for.
type importClient struct {
	staticTestClient
	query []string
}

func (c *importClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	c.query = append(c.query, url.Query...)
	return c.staticTestClient.SendRequest(method, url, item, result)
}

// Every resource that can be imported shows how, with a block and with a command that have the same address and the same
// ID, and the provider finds the item with each ID there. "make generate" writes the files.
func TestImportExamples(t *testing.T) {
	staticTestSetVersion(t)
	p := Provider()
	documented := map[string]bool{} // menus that have a resource with an example
	for name, r := range p.ResourcesMap {
		if _, err := os.Stat(filepath.Join("../examples/resources", name)); err == nil && r.Schema[MetaResourcePath] != nil {
			documented[r.Schema[MetaResourcePath].Default.(string)] = true
		}
	}
	tested := 0
	for _, name := range slices.Sorted(maps.Keys(p.ResourcesMap)) {
		r, dir := p.ResourcesMap[name], filepath.Join("../examples/resources", name)
		read := func(file string) string {
			b, err := os.ReadFile(file)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			return string(b)
		}
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) && documented[r.Schema[MetaResourcePath].Default.(string)] {
			// An older name of a resource: its page links to that one.
			if page := read("../docs/resources/" + strings.TrimPrefix(name, "routeros_") + ".md"); !strings.Contains(page, "This is an alias") {
				t.Errorf("%s: no example, and the page does not say which resource has one (templates/resources/)", name)
			}
			continue
		}
		example, block, command := read(filepath.Join(dir, "resource.tf")), read(filepath.Join(dir, "import-by-string-id.tf")), read(filepath.Join(dir, "import.sh"))
		if r.Importer == nil || noImportExample[name] != "" {
			if block != "" || strings.Contains(command, "terraform import") {
				t.Errorf("%s: an example, and it cannot be imported", name)
			}
			continue
		}
		if err := checkImportExample(name, r, example, block, command); err != nil {
			t.Error(err)
		}
		if page := read("../docs/resources/" + strings.TrimPrefix(name, "routeros_") + ".md"); block == "" || !strings.Contains(page, block) || !strings.Contains(page, command) {
			t.Errorf("%s: the page does not have both examples (make docs)", name)
		}
		tested++
	}
	if tested < 250 {
		t.Errorf("only %d resources", tested)
	}
}

var (
	reImportBlock   = regexp.MustCompile(`^import \{\n  to = (\S+)\n  id = "([^"]+)"\n\}\n$`)
	reImportCommand = regexp.MustCompile(`(?m)^terraform import ('[^']+'|\S+) (\.|"[^"]+")$`)
	reImportAddress = regexp.MustCompile(`^(\w+)\.([\w-]+)(\["[^"]+"\])?$`)
)

func checkImportExample(name string, r *schema.Resource, example, block, command string) error {
	b, commands := reImportBlock.FindStringSubmatch(block), reImportCommand.FindAllStringSubmatch(command, -1)
	if b == nil || len(commands) == 0 {
		return fmt.Errorf("%s: import.sh and import-by-string-id.tf are missing, or not as the generator writes them", name)
	}
	if n := strings.Count(command, "terraform import"); n != len(commands) {
		return fmt.Errorf("%s: %d commands, and %d with quotation marks around the ID", name, n, len(commands))
	}
	address := reImportAddress.FindStringSubmatch(b[1])
	if address == nil || address[1] != name || !strings.Contains(example, fmt.Sprintf("resource %q %q {", name, address[2])) {
		return fmt.Errorf("%s: %s is not in the example", name, b[1])
	}
	var errs []error
	named := false
	for i, c := range commands {
		id := strings.Trim(c[2], `"`)
		if strings.Trim(c[1], "'") != b[1] || i == 0 && id != b[2] {
			errs = append(errs, fmt.Errorf("%s: the command for %s with %s, and the block for %s with %s", name, c[1], id, b[1], b[2]))
		}
		named = named || strings.HasPrefix(id, "name=")
		if err := importFinds(r, id); err != nil {
			errs = append(errs, fmt.Errorf("%s: %s: %w", name, id, err))
		}
		field, value, byField := strings.Cut(id, "=")
		if s := r.Schema[KebabToSnake(field)]; byField && s != nil && s.Sensitive {
			errs = append(errs, fmt.Errorf("%s: %s is a secret, and Terraform shows the ID of an import", name, field))
		}
		if byField && !regexp.MustCompile(`(^|[^\w.:/-])`+regexp.QuoteMeta(value)+`($|[^\w.:/-])`).MatchString(example) {
			errs = append(errs, fmt.Errorf("%s: %s: the example does not have the value", name, id))
		}
	}
	// Who has the resource knows its name, and not its ID.
	s := r.Schema[KeyName]
	if s != nil && s.Required && !s.Sensitive && !named && importFinds(r, "name=x") == nil {
		errs = append(errs, fmt.Errorf("%s: the provider takes name=, and no example has it", name))
	}
	if named && !strings.HasPrefix(b[2], "name=") {
		errs = append(errs, fmt.Errorf("%s: the block has %s, and could have the name", name, b[2]))
	}
	return errors.Join(errs...)
}

// importFinds says why the import does not find an item with the ID.
func importFinds(r *schema.Resource, id string) error {
	const found = "*7F"
	c := &importClient{staticTestClient: staticTestClient{transport: TransportREST}}
	field, value, byField := strings.Cut(id, "=")
	item := MikrotikItem{".id": found, "name": "x"}
	switch {
	case byField:
		field = SnakeToKebab(field)
		if r.Schema[KebabToSnake(field)] == nil {
			return errors.New("the resource does not have this attribute")
		}
		// The attribute can have another name on this release.
		if as, ok := AttributeDrift(RouterOSVersion, r.Schema[MetaResourcePath].Default.(string))[KebabToSnake(field)]; ok {
			field = SnakeToKebab(as)
		}
		item[field] = value
	case strings.HasPrefix(id, "*"):
		item[".id"] = id
	case id != ".":
		return errors.New("neither an ID of RouterOS nor field=value")
	}
	c.items = []MikrotikItem{item}
	d := r.TestResourceData()
	d.SetId(id)
	if _, err := r.Importer.StateContext(context.Background(), d, c); err != nil {
		return err
	}
	switch {
	case !byField && len(c.query) == 0 && d.Id() == id: // Taken as it is: "." for settings, *1 for an item.
	case !byField && id != "." && slices.Contains(c.query, ".id="+id):
	case byField && slices.Contains(c.query, field+"="+value) && d.Id() != id:
	default:
		return fmt.Errorf("the provider does not understand it: it asks for %q and has the ID %q", c.query, d.Id())
	}
	// The read after the import asks for one item, and for the settings of a menu without saying which.
	c.query = nil
	if diags := r.ReadContext(context.Background(), d, c); diags.HasError() && id != "." {
		return fmt.Errorf("the read after the import: %v", diags)
	}
	if one := len(c.query) > 0; one != (id != ".") {
		return fmt.Errorf("%q is for settings, *1 for an item, and the read asks for %q", ".", c.query)
	}
	return nil
}

// The check finds each kind of mistake.
func TestCheckImportExample(t *testing.T) {
	staticTestSetVersion(t)
	const (
		example = "resource \"routeros_ip_pool\" \"lan\" {\n  name = \"lan\"\n}\n"
		block   = "import {\n  to = routeros_ip_pool.lan\n  id = \"name=lan\"\n}\n"
		command = "terraform import routeros_ip_pool.lan \"name=lan\"\nterraform import routeros_ip_pool.lan \"*1\"\n"
	)
	p := Provider()
	with := func(s, old, new string) string {
		if !strings.Contains(s, old) {
			t.Fatalf("no %s", old)
		}
		return strings.ReplaceAll(s, old, new)
	}
	for name, tt := range map[string]struct{ resource, block, command, want string }{
		"right":                 {"routeros_ip_pool", block, command, ""},
		"no block":              {"routeros_ip_pool", "", command, "missing"},
		"no command":            {"routeros_ip_pool", block, "", "missing"},
		"a bare *1":             {"routeros_ip_pool", block, with(command, `"*1"`, "*1"), "2 commands, and 1"},
		"another resource":      {"routeros_ip_pool", with(block, "ip_pool", "ip_pols"), with(command, "ip_pool", "ip_pols"), "is not in the example"},
		"another label":         {"routeros_ip_pool", with(block, ".lan", ".wan"), with(command, ".lan", ".wan"), "is not in the example"},
		"different addresses":   {"routeros_ip_pool", block, with(command, ".lan", ".wan"), "the command for routeros_ip_pool.wan"},
		"different IDs":         {"routeros_ip_pool", with(block, "name=lan", "name=wan"), command, "and the block for"},
		"no such attribute":     {"routeros_ip_pool", with(block, "name=", "nam="), with(command, "name=", "nam="), "does not have this attribute"},
		"the name is left out":  {"routeros_ip_pool", with(block, "name=lan", "*1"), "terraform import routeros_ip_pool.lan \"*1\"\n", "the provider takes name="},
		"the block without it":  {"routeros_ip_pool", with(block, "name=lan", "*1"), "terraform import routeros_ip_pool.lan \"*1\"\nterraform import routeros_ip_pool.lan \"name=lan\"\n", "could have the name"},
		"an item as settings":   {"routeros_ip_pool", with(block, "name=lan", "."), "terraform import routeros_ip_pool.lan .\n", `looking for name="."`},
		"only the ID is taken":  {"routeros_interface_lte", block, command, "does not understand it"},
		"an item, for settings": {"routeros_ip_upnp", with(block, "name=lan", "*1"), "terraform import routeros_ip_pool.lan \"*1\"\n", "is for settings"},
		"settings, for an item": {"routeros_interface_lte", with(block, "name=lan", "."), "terraform import routeros_ip_pool.lan .\n", "is for settings"},
		"not in the example":    {"routeros_ip_pool", with(block, "name=lan", "name=la"), with(command, "name=lan", "name=la"), "the example does not have the value"},
		"a secret":              {"routeros_snmp_community", block, command, "name is a secret"},
		"without the secret":    {"routeros_snmp_community", with(block, "name=lan", "*1"), "terraform import routeros_ip_pool.lan \"*1\"\n", ""},
		"a bare name":           {"routeros_ip_pool", with(block, "name=lan", "lan"), "terraform import routeros_ip_pool.lan \"lan\"\n", "neither an ID"},
	} {
		x := strings.ReplaceAll(example, "routeros_ip_pool", tt.resource)
		if tt.resource != "routeros_ip_pool" {
			tt.block, tt.command = strings.ReplaceAll(tt.block, "routeros_ip_pool", tt.resource), strings.ReplaceAll(tt.command, "routeros_ip_pool", tt.resource)
		}
		err := checkImportExample(tt.resource, p.ResourcesMap[tt.resource], x, tt.block, tt.command)
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: %v, want %q", name, err, tt.want)
		}
	}
}

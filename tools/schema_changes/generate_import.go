package main

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

const (
	importCommandFile = "import.sh"
	// tfplugindocs looks for this name.
	importBlockFile = "import-by-string-id.tf"
	// Of an attribute that would be the ID, if it was no secret.
	secretImportNote = "#The %s works, too. It is a secret, and Terraform shows the ID of an import in the plan."
)

// importExample is what the documentation of a resource says about its import. The block and the first command have the
// same ID: the name if the resource takes one, as the reader knows it, and else the ID of RouterOS.
type importExample struct {
	resource, label, key string // key is that of for_each: routeros_ip_service.tls["www-ssl"].
	menu                 string
	ids                  []string
	notes                []string
}

func (e *importExample) sort() {
	order := func(id string) int {
		switch {
		case strings.HasPrefix(id, "name="):
			return 0
		case strings.HasPrefix(id, "*"):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(e.ids, func(a, b string) int { return cmp.Compare(order(a), order(b)) })
}

func (e *importExample) address() string {
	if e.key != "" {
		return fmt.Sprintf("%s.%s[%q]", e.resource, e.label, e.key)
	}
	return e.resource + "." + e.label
}

func (e *importExample) block() string {
	return string(hclwrite.Format(fmt.Appendf(nil, "import {\n  to = %s\n  id = %q\n}\n", e.address(), e.ids[0])))
}

func (e *importExample) command() string {
	address := e.address()
	if e.key != "" {
		address = "'" + address + "'"
	}
	var b strings.Builder
	for i, id := range e.ids {
		switch {
		case strings.HasPrefix(id, "*"):
			comment := "#The ID can be found via API or the terminal\n"
			if i > 0 {
				comment = "#Or with the ID of RouterOS, which can be found via API or the terminal\n"
			}
			b.WriteString(comment + "#The command for the terminal is -> :put [" + e.menu + " get [print show-ids]]\n")
		case i > 0:
			b.WriteString("#Or you can import a resource using one of its attributes\n")
		}
		if id != "." {
			// A shell looks for files with a bare *1.
			id = `"` + id + `"`
		}
		b.WriteString("terraform import " + address + " " + id + "\n")
	}
	for _, note := range e.notes {
		b.WriteString(note + "\n")
	}
	return b.String()
}

var (
	reImportCommand = regexp.MustCompile(`^terraform import +('[^']+'|\S+) +(\S.*?) *$`)
	reImportAddress = regexp.MustCompile(`^(\w+)\.([\w-]+)(?:\["([^"]+)"\])?$`)
	reImportID      = regexp.MustCompile(`^(?:\.|\*[0-9A-F]+|[a-z][a-z0-9_-]*=[^"$` + "`" + `\\]+)$`)
	// The comments that command writes.
	reImportComment = regexp.MustCompile(`^# ?(The ID can be found via API or the terminal|The command for the terminal is -> .*|` +
		`Or with the ID of RouterOS, which .*|Or you can import a resource using one of its attributes)$`)
)

// readImport takes import.sh of a resource apart. Nothing, if there is no command in it: the text says why.
func readImport(resource, menu, command, example string) (*importExample, error) {
	e := &importExample{resource: resource, menu: menu}
	var errs []error
	wrong := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	for line := range strings.Lines(command) {
		line = strings.TrimRight(line, " \r\n")
		m := reImportCommand.FindStringSubmatch(line)
		switch {
		case m != nil:
			a := reImportAddress.FindStringSubmatch(strings.Trim(m[1], "'"))
			if a == nil {
				wrong("%s is no address", m[1])
				continue
			}
			if e.label != "" && (e.label != a[2] || e.key != a[3]) {
				wrong("the commands have different addresses")
			}
			if a[1] != resource {
				wrong("%s is another resource", a[1])
			}
			id := strings.Trim(m[2], `"'`)
			if !reImportID.MatchString(id) {
				wrong("the ID %s: want one like name=lan, *1, or . for a menu of settings", id)
			}
			e.label, e.key, e.ids = a[2], a[3], append(e.ids, id)
		case line == "" || reImportComment.MatchString(line):
		case strings.HasPrefix(line, "#"):
			e.notes = append(e.notes, line)
		default:
			wrong("not understood: %s", line)
		}
	}
	if len(errs) > 0 || len(e.ids) == 0 {
		return nil, errors.Join(errs...)
	}
	body, err := exampleResource([]byte(example), resource, e.label)
	if err != nil {
		return nil, err
	}
	if each := body.Attributes["for_each"] != nil || body.Attributes["count"] != nil; each != (e.key != "") {
		return nil, fmt.Errorf("%s: the key is needed with for_each in the example, and only there", e.address())
	}
	for i, id := range e.ids {
		if field, ok := strings.CutSuffix(id, "=xxx"); ok {
			e.ids[i] = field + "=" + cmp.Or(plainValue(body, strings.ReplaceAll(field, "-", "_")), "xxx")
		}
	}
	e.sort()
	return e, nil
}

// exampleResource finds a resource in an example.
func exampleResource(src []byte, resource, label string) (*hclsyntax.Body, error) {
	file, diags := hclsyntax.ParseConfig(src, "example", hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("example: %w", diags)
	}
	for _, b := range file.Body.(*hclsyntax.Body).Blocks {
		if b.Type == "resource" && len(b.Labels) == 2 && b.Labels[0] == resource && b.Labels[1] == label {
			return b.Body, nil
		}
	}
	return nil, fmt.Errorf("the example has no %s.%s", resource, label)
}

// importExamples are the files about the import for the resources by hand: both come from import.sh, by their path in the
// repository.
func importExamples(root string, all []*generated) (map[string]string, error) {
	p := routeros.Provider()
	dirs, err := filepath.Glob(filepath.Join(root, "examples", "resources", "*"))
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	var errs []error
	for _, dir := range dirs {
		resource := filepath.Base(dir)
		if slices.ContainsFunc(all, func(g *generated) bool { return g.own.Resource == resource }) {
			continue
		}
		command, err := os.ReadFile(filepath.Join(dir, importCommandFile))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		example, exampleErr := os.ReadFile(filepath.Join(dir, "resource.tf"))
		if err = errors.Join(err, exampleErr); err != nil {
			return nil, err
		}
		r := p.ResourcesMap[resource]
		if r == nil {
			errs = append(errs, fmt.Errorf("examples/resources/%s: the provider does not have it", resource))
			continue
		}
		e, err := readImport(resource, r.Schema[routeros.MetaResourcePath].Default.(string), string(command), string(example))
		if err != nil {
			errs = append(errs, fmt.Errorf("examples/resources/%s/%s: %w", resource, importCommandFile, err))
		}
		if e != nil {
			path := "examples/resources/" + resource + "/"
			files[path+importCommandFile], files[path+importBlockFile] = e.command(), e.block()
		}
	}
	return files, errors.Join(errs...)
}

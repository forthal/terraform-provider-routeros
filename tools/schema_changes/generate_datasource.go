package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"gopkg.in/yaml.v3"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// The generator of data sources (ADR-0007, amendment of 2026-12-28). A data source has
// every argument and every read-only field of a menu, with the types of the resource. Its
// own part, data_sources/<data source>.yaml, has what neither the dumps nor the resource say.
const dataSourcesDir = "tools/schema_changes/data_sources"

// ownDataSource is data_sources/<data source>.yaml.
type ownDataSource struct {
	DataSource string `yaml:"data_source"`
	Menu       string `yaml:"menu"`
	// Existing: it was there before the generator. It reads all fields, as before, and its
	// description is the whole one.
	Existing bool   `yaml:"existing"`
	Function string `yaml:"function"` // where it is not the name in camel case
	File     string `yaml:"file"`     // datasource_<file>.go, where it is not the name
	List     string `yaml:"list"`     // where it is not the last word of the name
	// Description: what else a user has to know. The standard names the menu, the resource and the secrets.
	Description string `yaml:"description"`
	// LeftOut are fields without an attribute, and why.
	LeftOut    map[string]string           `yaml:"left_out"`
	Attributes map[string]ownDataAttribute `yaml:"attributes"`
	Example    string                      `yaml:"example"`
	// Test is a test by hand, where the resource has no common one.
	Test string `yaml:"test"`
}

type ownDataAttribute struct {
	Type string `yaml:"type"`
	// Why: the reason for another type than the resource has, or for a field that no dump has.
	Why string `yaml:"why"`
	// Description: what a field that the resource does not have says, for the page. Terraform shows none of an
	// attribute in a computed list. With = in front it is a Go expression, for a data source from before.
	Description string `yaml:"description"`
}

// dataSource is a data source to write.
type dataSource struct {
	own        *ownDataSource
	resource   string
	attributes []dataAttribute
	secrets    []string // left out
	leftOut    []string // all that is left out, with the secrets
	alone      []string // what the resource does not have, for the description
}

type dataAttribute struct{ name, kind, description string }

// menuAttribute is what the resource of a menu says about an attribute.
type menuAttribute struct {
	kind     string
	secret   bool
	notShown bool
}

// flags are read-only fields that are yes or no in every menu, and what they say.
var flags = map[string]string{
	"active":   "it is in use",
	"default":  "RouterOS has it from the start",
	"dynamic":  "RouterOS made it by itself",
	"inactive": "it is not in use",
	"invalid":  "RouterOS cannot use it as it is",
	"running":  "it is running",
}

// dataKinds are the types that a data source can have (MikrotikResourceDataToTerraformDatasource).
var dataKinds = []string{"Bool", "Int", "List", "Set", "String"}

func readOwnDataSource(name string, b []byte) (*ownDataSource, error) {
	own := &ownDataSource{}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(own); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	reName := regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+)*$`)
	short, ok := strings.CutPrefix(own.DataSource, "routeros_")
	switch {
	case !ok || !reName.MatchString(short) || own.DataSource+".yaml" != name:
		return nil, fmt.Errorf("%s: data_source: the name of the file without .yaml (routeros_x)", name)
	case !strings.HasPrefix(own.Menu, "/"):
		return nil, fmt.Errorf("%s: menu: the menu of %s (/x)", name, own.DataSource)
	case own.File != "" && (!reName.MatchString(own.File) || strings.HasSuffix(own.File, "_test")):
		return nil, fmt.Errorf("%s: file: the part between datasource_ and .go", name)
	case !everySystem(own.file()):
		return nil, fmt.Errorf("%s: file: a name that Go builds on every system", name)
	case own.List != "" && !reName.MatchString(own.List):
		return nil, fmt.Errorf("%s: list: the name of an attribute", name)
	}
	standard := ownDataSource{DataSource: own.DataSource}
	for key, same := range map[string]bool{"file": own.File == standard.file(), "function": own.Function == standard.function(), "list": own.List == standard.list()} {
		if same {
			return nil, fmt.Errorf("%s: %s: this is the name without the entry", name, key)
		}
	}
	return own, nil
}

func (o *ownDataSource) file() string {
	return cmp.Or(o.File, strings.TrimPrefix(o.DataSource, "routeros_"))
}

func (o *ownDataSource) function() string {
	return cmp.Or(o.Function, "Datasource"+camel(strings.ReplaceAll(strings.TrimPrefix(o.DataSource, "routeros_"), "_", "-")))
}

func (o *ownDataSource) list() string {
	return cmp.Or(o.List, o.DataSource[strings.LastIndex(o.DataSource, "_")+1:])
}

// dataSources generates every own part of a folder. all are the generated resources.
func (f *facts) dataSources(dir string, all []*generated) ([]*dataSource, error) {
	files, err := ownPartFiles(dir)
	if err != nil {
		return nil, err
	}
	var out []*dataSource
	var errs []error
	menus := map[string]string{}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		own, err := readOwnDataSource(filepath.Base(file), b)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if other := menus[own.Menu]; other != "" {
			errs = append(errs, fmt.Errorf("%s: %s has the menu %s, too", own.DataSource, other, own.Menu))
		}
		menus[own.Menu] = own.DataSource
		d, err := f.dataSource(own, all)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, d)
	}
	return out, errors.Join(errs...)
}

// ofMenu returns the resource of a menu, and its attributes by the names that a data
// source gives them.
func (f *facts) ofMenu(menu string, all []*generated) (name string, common bool, attributes map[string]menuAttribute) {
	attributes = map[string]menuAttribute{}
	for _, g := range all {
		if g.own.Menu != menu {
			continue
		}
		for _, a := range g.attributes {
			if a.arg == "" && readHelpers[a.name] == "" {
				continue // The provider has it for itself, or it is a block.
			}
			kind := a.kind
			if i := slices.IndexFunc(a.fields, func(f field) bool { return f.name == "Type" }); kind == "" && i >= 0 {
				kind = strings.TrimPrefix(a.fields[i].value, "schema.Type")
			}
			if _, expression, ok := strings.Cut(a.helper, ": "); kind == "" && ok {
				kind = f.kindOf(expression)
			}
			attributes[f.dataName(menu, cmp.Or(a.arg, a.name))] = menuAttribute{kind: kind,
				secret:   slices.Contains(a.fields, field{"Sensitive", "true"}) || g.own.secret(a.name),
				notShown: g.own.NotShown[a.name] != ""}
		}
		return g.own.Resource, true, attributes
	}
	resources := routeros.Provider().ResourcesMap
	for _, r := range slices.Sorted(maps.Keys(resources)) {
		s := resources[r].Schema
		if path := s[routeros.MetaResourcePath]; path == nil || path.Default != menu {
			continue
		}
		for name, a := range s {
			if _, block := a.Elem.(*schema.Resource); block || strings.HasPrefix(name, "___") {
				continue
			}
			attributes[name] = menuAttribute{kind: strings.TrimPrefix(a.Type.String(), "Type"), secret: a.Sensitive}
		}
		return r, false, attributes
	}
	return "", false, attributes
}

// dataName is the attribute for a field of RouterOS, as MikrotikResourceDataToTerraformDatasource makes it.
func (f *facts) dataName(menu, arg string) string {
	_, now := f.translated(menu)
	for name, renamed := range now {
		if renamed == arg {
			return name
		}
	}
	return routeros.KebabToSnake(arg)
}

func (f *facts) dataSource(own *ownDataSource, all []*generated) (*dataSource, error) {
	d := &dataSource{own: own}
	var errs []error
	wrong := func(format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{own.DataSource}, a...)...))
	}
	info, ok := f.info(own.Menu)
	args := f.arguments(own.Menu)
	switch {
	case !ok || len(args) == 0:
		return nil, fmt.Errorf("%s: no dump has the menu %s", own.DataSource, own.Menu)
	case !info.has("find"):
		return nil, fmt.Errorf("%s: %s has settings and no items: the generator has no data source for that", own.DataSource, own.Menu)
	}
	var common bool
	var of map[string]menuAttribute
	d.resource, common, of = f.ofMenu(own.Menu, all)
	if common == (own.Test != "") {
		wrong("test: the name of a test by hand where no generated resource has the menu, and only there")
	}
	if own.Example == "" {
		wrong("gap: example: the text of data-source.tf")
	} else if err := own.checkExample(); err != nil {
		wrong("%w", err)
	}

	fields := map[string]string{} // attribute: field of RouterOS
	for _, arg := range slices.Concat(slices.Sorted(maps.Keys(args)), info.Read) {
		fields[f.dataName(own.Menu, arg)] = arg
	}
	for _, name := range slices.Sorted(maps.Keys(own.LeftOut)) {
		if fields[name] == "" || strings.TrimSpace(own.LeftOut[name]) == "" {
			wrong("left_out: %s: no such field in %s, or no reason", name, own.Menu)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(of)) {
		if fields[name] == "" && !slices.Contains([]string{"id", "numbers", routeros.KeyPlaceBefore}, name) && !of[name].secret && own.Attributes[name].Why == "" {
			wrong("gap: attributes: %s: the resource has it, and no release that was measured does: why it is there", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(own.Attributes)) {
		a := own.Attributes[name]
		switch {
		case fields[name] == "" && strings.TrimSpace(a.Why) == "":
			wrong("attributes: no release has %s in %s: why it is there", name, own.Menu)
		case own.LeftOut[name] != "":
			wrong("attributes: %s is in left_out, too", name)
		case a.Type != "" && !slices.Contains(dataKinds, a.Type):
			wrong("attributes: %s: type is one of %s", name, strings.Join(dataKinds, ", "))
		case fields[name] == "":
			fields[name] = strings.ReplaceAll(name, "_", "-")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		has, inResource := of[name]
		a, entry := own.Attributes[name]
		secret := has.secret || !inResource && reSecretName.MatchString(strings.ReplaceAll(name, ".", "_"))
		if entry && (secret || has.notShown) {
			wrong("attributes: %s is a secret, or RouterOS never shows it: it is left out", name)
		}
		if secret && own.LeftOut[name] == "" {
			d.secrets = append(d.secrets, name)
		}
		if secret || has.notShown || own.LeftOut[name] != "" {
			d.leftOut = append(d.leftOut, name)
			continue
		}
		if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(name) {
			wrong("gap: left_out: %s is no name of an attribute", name)
			continue
		}
		kind := has.kind
		if kind == "" && flags[name] != "" {
			kind = "Bool"
		}
		if _, argument := args[fields[name]]; argument && kind == "Int" && !f.wholeNumber(own.Menu, fields[name]) {
			kind = "String"
		}
		switch {
		case a.Type == "" && !slices.Contains(dataKinds, kind):
			wrong("gap: attributes: %s: the type (%s), as the resource does not say it, or a reason in left_out", name, strings.Join(dataKinds, ", "))
			continue
		case a.Type != "" && a.Type == kind:
			wrong("attributes: %s has this type without the entry", name)
		case a.Type != "" && kind != "" && strings.TrimSpace(a.Why) == "":
			wrong("attributes: %s: why it is %s, and not %s as in the resource", name, a.Type, kind)
		}
		if !inResource && !own.Existing {
			if a.Description == "" {
				a.Description = flags[name]
			}
			if a.Description == "" {
				wrong("gap: attributes: %s: the description, as the resource does not have it", name)
				continue
			}
			d.alone = append(d.alone, fmt.Sprintf("`%s` (%s)", name, a.Description))
			a.Description = strings.ToUpper(a.Description[:1]) + a.Description[1:] + "."
		} else if a.Description != "" && !own.Existing {
			wrong("attributes: %s: the description is in the resource", name)
		}
		d.attributes = append(d.attributes, dataAttribute{name, cmp.Or(a.Type, kind), a.Description})
	}
	return d, errors.Join(errs...)
}

// wholeNumber tells whether an argument is a number in decimal and nothing else. One text
// in the reply would fail the read of all items.
func (f *facts) wholeNumber(menu, arg string) bool {
	t, _ := f.typeOf(menu, arg)
	return len(t.Ints) > 0 && len(t.Words) == 0 && !t.Hex && !t.Decimal && !t.Time && !t.String && !t.Other && !t.List && !t.Names
}

func (o *ownDataSource) checkExample() error {
	file, diags := hclsyntax.ParseConfig([]byte(o.Example), "example", hcl.InitialPos)
	if diags.HasErrors() {
		return fmt.Errorf("example: %w", diags)
	}
	if string(hclwrite.Format([]byte(o.Example))) != o.Example {
		return errors.New("example: not as terraform fmt writes it")
	}
	for _, b := range file.Body.(*hclsyntax.Body).Blocks {
		if b.Type == "data" && len(b.Labels) == 2 && b.Labels[0] == o.DataSource {
			return nil
		}
	}
	return fmt.Errorf("example: no data source %q in it", o.DataSource)
}

// description is the standard text, and what the own part adds.
func (d *dataSource) description() string {
	if d.own.Existing {
		return d.own.Description
	}
	text := fmt.Sprintf("Reads the items of `%s`.", d.own.Menu)
	if d.resource != "" {
		text += fmt.Sprintf(" The attributes of an item are those of the resource [%s](../resources/%s.md).",
			d.resource, strings.TrimPrefix(d.resource, "routeros_"))
	}
	text += " One that RouterOS does not report is empty, `0` or `false`."
	if len(d.alone) > 0 {
		text += fmt.Sprintf(" Only the data source has %s.", listed(d.alone))
	}
	if len(d.secrets) > 0 {
		text += fmt.Sprintf(" Left out, because Terraform would show it here: `%s`.", strings.Join(d.secrets, "`, `"))
	}
	return strings.TrimSpace(text + " " + strings.TrimSpace(d.own.Description))
}

// listed joins words as a sentence does.
func listed(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

func (d *dataSource) source() ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "func %s() *schema.Resource {\n\tresSchema := map[string]*schema.Schema{\n", d.own.function())
	fmt.Fprintf(&b, "MetaResourcePath: PropResourcePath(%q),\nMetaId: PropId(Id),\n", d.own.Menu)
	if d.own.Existing && len(d.secrets) > 0 { // It gets them with all other fields.
		fmt.Fprintf(&b, "MetaSkipFields: PropSkipFields(%s),\n", goWords(d.secrets))
	}
	filter := "PropFilterNamesRw"
	if d.own.Existing { // It takes any name.
		filter = "PropFilterRw"
	}
	fmt.Fprintf(&b, "\nKeyFilter: %s,\n%q: {\nType: schema.TypeList,\nComputed: true,\nElem: &schema.Resource{\nSchema: map[string]*schema.Schema{\n", filter, d.own.list())
	b.WriteString("\"id\": {\nType: schema.TypeString,\nComputed: true,\n},\n")
	for _, a := range d.attributes {
		fmt.Fprintf(&b, "%q: {\nType: schema.Type%s,\nComputed: true,\n", a.name, a.kind)
		if a.kind == "List" || a.kind == "Set" {
			b.WriteString("Elem: &schema.Schema{Type: schema.TypeString},\n")
		}
		if a.description != "" {
			text, expression := strings.CutPrefix(a.description, "=")
			if !expression {
				text = goText(text)
			}
			fmt.Fprintf(&b, "Description: %s,\n", text)
		}
		b.WriteString("},\n")
	}
	b.WriteString("},\n},\n},\n}\n\nreturn &schema.Resource{\n")
	if text := d.description(); text != "" {
		fmt.Fprintf(&b, "Description: %s,\n", goText(text))
	}
	read := "DatasourceRead"
	if d.own.Existing {
		read = "DatasourceReadAllFields"
	}
	fmt.Fprintf(&b, "ReadContext: %s(resSchema, %q),\nSchema: resSchema,\n}\n}\n", read, d.own.list())
	src, err := goFile(generatedMark+"data_sources/"+d.own.DataSource+".yaml; DO NOT EDIT.\n\npackage routeros\n\n", b.String())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", d.own.DataSource, err)
	}
	return src, nil
}

const (
	dataSourceTable     = "routeros/provider_generated_datasources.go"
	dataSourceTestTable = "routeros/provider_generated_datasources_test.go"
)

// dataSourceChanges are the files of the data sources that are not as the generator writes
// them, as facts.changes has those of the resources.
func dataSourceChanges(root string, all []*dataSource) (map[string]string, error) {
	files := map[string]string{}
	var errs []error
	old, err := goFiles(root)
	if err != nil {
		return nil, err
	}
	var table, tests strings.Builder
	tests.WriteString("// What the generated data sources leave out, for the common test of the resource.\nvar generatedDataSourcesLeaveOut = map[string][]string{\n")
	table.WriteString("// The generated data sources.\nvar generatedDataSources = map[string]func() *schema.Resource{\n")
	for _, d := range all {
		fmt.Fprintf(&table, "%q: %s,\n", d.own.DataSource, d.own.function())
		fmt.Fprintf(&tests, "%q: {%s},\n", d.own.DataSource, goWords(d.leftOut))
		path := "routeros/datasource_" + d.own.file() + ".go"
		src, err := d.source()
		if _, ok := files[path]; ok {
			err = errors.Join(err, fmt.Errorf("%s: two data sources have this file", path))
		}
		files[path] = string(src)
		files["examples/data-sources/"+d.own.DataSource+"/data-source.tf"] = d.own.Example
		if regexp.MustCompile(`"` + d.own.DataSource + `":\s+Datasource`).MatchString(old["routeros/provider.go"]) {
			err = errors.Join(err, fmt.Errorf("%s: provider.go has it, too: take the line and the data source by hand away", d.own.DataSource))
		}
		if d.own.Test != "" && !slices.ContainsFunc(slices.Collect(maps.Values(old)), func(s string) bool {
			return strings.Contains(s, "\nfunc "+d.own.Test+"(")
		}) {
			err = errors.Join(err, fmt.Errorf("%s: test: nothing in routeros/ has %s", d.own.DataSource, d.own.Test))
		}
		errs = append(errs, err)
	}
	for path, text := range map[string]string{dataSourceTable: table.String(), dataSourceTestTable: tests.String()} {
		src, err := goFile(generatedMark+"data_sources/*.yaml; DO NOT EDIT.\n\npackage routeros\n\n", text+"}\n")
		files[path] = string(src)
		errs = append(errs, err)
	}
	if err := errors.Join(append(errs, replaceable(old, files, true))...); err != nil {
		return nil, err
	}
	return files, onlyChanged(root, files)
}

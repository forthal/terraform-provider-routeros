package main

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// testData is what the files in data/ say: see README.md.
type testData struct {
	Values []valueLine
	None   []valueLine // without values, Source is why
	Setup  []itemLine
	Items  []itemLine
}

// valueLine has the values for one argument of a menu. One value alone is
// fixed: the test and the probe never write another one.
type valueLine struct {
	Where, Path, Arg string
	Values           []string
	With             []string // arg=value, or !arg to unset it first
	Needs            []string // menus with the two items of setup.txt
	Source           string
}

// itemLine is one item to add. For is the menu of a line in setup.txt.
type itemLine struct {
	Where, For, Path string
	Args             map[string]string
	Needs            []string
}

func loadData(dir string) (*testData, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no data in %s", dir)
	}
	var d testData
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if err := d.add(filepath.Base(file), fmt.Sprintf("%s:%d", filepath.Base(file), i+1), line); err != nil {
				return nil, fmt.Errorf("%s:%d: %w", filepath.Base(file), i+1, err)
			}
		}
	}
	return &d, nil
}

func (d *testData) add(file, where, line string) error {
	body, source, _ := strings.Cut(line, " # ")
	fields := strings.Fields(body)
	if len(fields) < 2 && file != "items.txt" {
		return fmt.Errorf("too short: %q", line)
	}
	var plain, with, needs []string
	for _, f := range fields[1:] {
		if v, ok := strings.CutPrefix(f, "needs="); ok {
			needs = strings.Split(v, ",")
			continue
		}
		if v, ok := strings.CutPrefix(f, "with="); ok {
			for _, w := range strings.Split(v, ",") {
				w, err := url.PathUnescape(w)
				if err != nil {
					return err
				}
				with = append(with, w)
			}
			continue
		}
		if len(with)+len(needs) > 0 {
			return fmt.Errorf("%s after with= or needs=", f)
		}
		f, err := url.PathUnescape(f)
		if err != nil {
			return err
		}
		plain = append(plain, f)
	}
	switch file {
	case "setup.txt", "items.txt":
		item := itemLine{Where: where, Path: fields[0], Needs: needs, Args: map[string]string{}}
		if file == "setup.txt" {
			item.For, item.Path, plain = fields[0], plain[0], plain[1:]
		}
		for _, a := range plain {
			k, v, ok := strings.Cut(a, "=")
			if !ok {
				return fmt.Errorf("%q is not arg=value", a)
			}
			item.Args[k] = v
		}
		if file == "setup.txt" {
			d.Setup = append(d.Setup, item)
		} else {
			d.Items = append(d.Items, item)
		}
	default:
		v := valueLine{Where: where, Path: fields[0], Arg: plain[0], Values: plain[1:], With: with, Needs: needs, Source: source}
		if source == "" {
			return fmt.Errorf("no source after #")
		}
		if file == "none.txt" {
			d.None = append(d.None, v)
		} else {
			d.Values = append(d.Values, v)
		}
	}
	return nil
}

// reNamed is the name of an item in setup.txt. Lists, VRFs and VXLANs have the names of
// their kind, as RouterOS lets none of them have the name of an interface.
var reNamed = regexp.MustCompile(`^lifecycle-(?:(?:list|vrf|vxlan)-)?([ab])(?:\.txt)?$`)

// writeMissing writes the menus of items without two items in data/, and the fields of the resources with plain functions that
// no test gives two values, and that have none in data/ or in samples.txt.
func writeMissing(w io.Writer, all []*resourceUsage, d *testData, samples string) error {
	b, err := os.ReadFile(samples)
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for _, v := range slices.Concat(d.Values, d.None) {
		has[v.Path+" "+v.Arg] = true
	}
	sampled := func(menu, arg string) bool {
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) < 3 || strings.HasPrefix(f[0], "#") || f[1] != arg {
				continue
			}
			if ok, _ := filepath.Match(f[0], menu); ok {
				return true
			}
		}
		return false
	}
	items := map[string]bool{}
	for _, i := range d.Items {
		items[i.Path] = true
	}
	missing := 0
	for _, u := range all {
		if strings.HasSuffix(u.Functions, " item") || strings.HasSuffix(u.Functions, " rule") {
			if !items[u.Path] {
				_, _ = fmt.Fprintf(w, "%s has no two items (%s)\n", u.Path, u.Name)
			}
		}
		if u.Test == "common" || u.Functions == "special" {
			continue // The common test has the values, or says why not.
		}
		for _, f := range u.Fields {
			if f.Deprecated || len(f.Values) > 1 || has[u.Path+" "+f.Arg] || sampled(u.Path, f.Arg) {
				continue
			}
			missing++
			_, _ = fmt.Fprintf(w, "%s %s (%s)\n", u.Path, f.Arg, u.Name)
		}
	}
	_, _ = fmt.Fprintf(w, "%d without values\n", missing)
	return nil
}

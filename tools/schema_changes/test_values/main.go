// test_values looks at the acceptance tests of the provider: which fields of a
// resource they set, and to how many values. See README.md.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// captured is what the tests of the provider do, of every release.
type captured struct {
	Runs   []testRun
	Writes []write
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "test_values:", err)
		os.Exit(1)
	}
}

func run() error {
	root := flag.String("root", ".", "directory of the repository")
	versions := flag.String("versions", "7.24.8,7.25.3,7.26.4", "RouterOS releases that the tests see, one run each")
	tests := flag.String("run", "^TestAcc", "tests to look at, as for go test -run")
	file := flag.String("captured", "", "file with the configurations: written with -capture, read without")
	doCapture := flag.Bool("capture", false, "run the tests, and write the configurations to -captured")
	format := flag.String("format", "resources", "resources (a table), fields (every field, separated by tabs), needs (other resources), missing (fields without values in data/)")
	doConvert := flag.Bool("convert", false, "write own/<resource>.yaml, from data/ and the schema")
	flag.Parse()
	if *doConvert {
		return writeOwn(*root)
	}
	if *file == "" {
		return fmt.Errorf("-captured names no file")
	}
	if *doCapture {
		return captureAll(*root, *versions, *tests, *file)
	}
	b, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	var c captured
	if err := json.Unmarshal(b, &c); err != nil {
		return err
	}
	resources, err := usage(*root, c)
	if err != nil {
		return err
	}
	switch *format {
	case "resources":
		writeResources(os.Stdout, resources)
	case "fields":
		writeFields(os.Stdout, resources)
	case "needs":
		writeNeeds(os.Stdout, resources)
	case "missing":
		dir := filepath.Join(*root, "tools", "schema_changes")
		d, err := loadData(filepath.Join(dir, "test_values", "data"))
		if err != nil {
			return err
		}
		return writeMissing(os.Stdout, resources, d, filepath.Join(dir, "samples.txt"))
	default:
		return fmt.Errorf("no format %q", *format)
	}
	return nil
}

func captureAll(root, versions, tests, file string) error {
	var all captured
	for _, v := range strings.Split(versions, ",") {
		runs, _, err := capture(root, v, tests, needRouter+"|"+withoutTerraform)
		if err != nil {
			return err
		}
		all.Runs = append(all.Runs, runs...)
	}
	_, writes, err := capture(root, "7.25.3", withoutTerraform, "")
	if err != nil {
		return err
	}
	all.Writes = writes
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return os.WriteFile(file, b, 0o600)
}

// writeOwn writes the files of own/, and removes those of resources that are gone.
func writeOwn(root string) error {
	files, err := convertAll(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "tools", "schema_changes", "test_values", "own")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

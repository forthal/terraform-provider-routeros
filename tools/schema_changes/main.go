package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/fatih/color"
	godiffpatch "github.com/sourcegraph/go-diff-patch"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

var (
	versionRange = flag.String("r", "", "Versions or channels to compare <7.24.8:7.25.3> or <long-term:stable>")
	checkVersion = flag.String("check", "", "Check the provider against versions or channels <long-term,stable>")
	uncovered    = flag.Bool("uncovered", false, "With -check: also list RouterOS arguments the provider has no attribute for")
	verbose      = flag.Bool("v", false, "With -check: also list the known mismatches and those of only some versions")
	knownFile    = flag.String("known", "tools/schema_changes/known.txt", "With -check: file of known mismatches")
	listProbe    = flag.Bool("list-probe", false, "Find out on the test router of ROS_HOSTURL (make testenv-env) which "+
		"arguments take a list, into "+listsDir+"/<version>.txt; it changes the router (-f limits the paths)")
	knownTypes = flag.String("known-types", "tools/schema_changes/known_types.txt", "With -check or -types: file of known type problems")
	typesOnly  = flag.Bool("types", false, "Check only the attribute types against the syntax dumps in "+syntaxDir+" (no download)")
	filter     = flag.String("f", "", "Filter [/routing/bgp]")
	all        = flag.Bool("all", false, "Show all changes")
	markdown   = flag.Bool("markdown", false, "Markdown")
	devScript  = flag.Bool("device-script", false, "Print RouterOS commands that read the provider's menus from a device")
	devImport  = flag.String("device-import", "", "Read the output of those commands from stdin into "+devicesDir+"/<name>.json")
	docsTypes  = flag.String("docs-types", "tools/schema_changes/docs_types.txt",
		"With -check or -types: types from the MikroTik manual for menus CHR has not")
	listTestsOut = flag.Bool("list-tests", false, "Write acceptance tests of list attributes from the probe files into "+
		listTestsFile)
	writeOnlyOut = flag.Bool("write-only", false, "Write the secrets that have a write-only twin into "+writeOnlyFile)
	keywordsOut  = flag.Bool("keywords", false, "Write the keywords that the provider checks for abbreviations from the "+
		"syntax dumps into "+keywordsFile)
	syntaxOut = flag.Bool("syntax-dump", false, "Read the syntax of every add and set argument from the test router of "+
		"ROS_TEST_API_PORT (make testenv-env) into "+syntaxDir+"/<version>.json")
	generate = flag.String("generate", "", "all: write the resources that have an own part in "+resourcesDir+" into the "+
		"provider (make generate); a resource (routeros_ip_pool): print its files; a menu (/ip/pool): print a first own part")
	ownPartOf = flag.String("own-part", "", "Make the own part of existing resources (routeros_ip_pool, several with commas, or all) and prove it: "+
		"the resource of the generator has the same schema. Nothing in routeros/ changes")
	ownPartOut = flag.String("own-part-out", "", "With -own-part: a folder for the files, with a report on the screen")
	schemaOf   = flag.String("schema-of", "", "Print the schema of resources as JSON, for the comparison with generated ones")
	newsOf     = flag.String("news", "", "What a new RouterOS release changes for the provider, as tasks (Markdown): <7.25.3:7.26rc4>, or a version or "+
		"channel, which is compared with the release before it (-f \"/menu\" or \"/menu argument\" limits it)")
	newsOut     = flag.String("news-out", "", "With -news: a folder for routeros-news-<version>.md and .json, instead of the screen")
	newsChannel = flag.String("news-channel", "", "With -news and a version: the channels that it is the newest release of, for the report")
	menuDump    = flag.String("menu-dump", "", "Write the commands, read-only and unset fields of every menu of a version "+
		"into "+menusDir+"/<version>.txt, from its command tree")
)

func main() {
	flag.Parse()

	if *devScript {
		deviceScript(os.Stdout, 25)
		return
	}
	if *devImport != "" {
		s, err := deviceImport(os.Stdin)
		if err != nil {
			log.Fatal(err)
		}
		b, err := json.MarshalIndent(s, "", " ")
		if err != nil {
			log.Fatal(err)
		}
		if err := os.MkdirAll(devicesDir, 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path.Join(devicesDir, *devImport+".json"), append(b, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *schemaOf != "" {
		if err := schemaOfCmd(*schemaOf); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *ownPartOf != "" {
		if err := ownPartCmd(*ownPartOf, *ownPartOut); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *generate != "" {
		if err := generateCmd(*generate); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *menuDump != "" {
		if err := menuDumpCmd(*menuDump); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *newsOf != "" {
		if err := newsCmd(os.Stdout, *newsOf, *newsChannel, *filter, *newsOut); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *syntaxOut {
		if err := syntaxDumpCmd(); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *listTestsOut {
		if err := listTestsCmd(); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *writeOnlyOut {
		if err := writeOnlyCmd(); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *keywordsOut {
		if err := keywordsCmd(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *listProbe {
		if err := listProbeCmd(*filter); err != nil {
			log.Fatal(err)
		}
		return
	}

	if *typesOnly {
		n, err := runTypeCheck(os.Stdout)
		if err != nil {
			log.Fatal(err)
		}
		if n > 0 {
			log.Fatalf("%d type problem(s): fix the provider, or %s", n, *knownTypes)
		}
		return
	}

	if *checkVersion != "" {
		n, err := runCheck(os.Stdout, strings.Split(*checkVersion, ","))
		if err != nil {
			log.Fatal(err)
		}
		if n > 0 {
			os.Exit(1)
		}
		return
	}

	if *versionRange == "" {
		log.Fatalln("'-r' or '-check' must be given")
	}

	vv := strings.Split(*versionRange, ":")
	if len(vv) != 2 {
		log.Fatal("Versions should be specified in 'X:Y' format")
	}
	for i := range vv {
		v, err := resolve(vv[i])
		if err != nil {
			log.Fatal(err)
		}
		vv[i] = v
	}
	oldRos, err := load(vv[0])
	if err != nil {
		log.Fatal(err)
	}
	newRos, err := load(vv[1])
	if err != nil {
		log.Fatal(err)
	}

	if *markdown {
		fmt.Println("```diff")
	}

	fmt.Printf("%v <=> %v\n", color.RedString("-"+vv[0]), color.GreenString("+"+vv[1]))

	var localFilter []string
	if *filter != "" {
		localFilter = []string{*filter}
	} else {
		localFilter = []string{}
		for _, v := range routeros.Provider().ResourcesMap {
			localFilter = append(localFilter, v.Schema[routeros.MetaResourcePath].Default.(string))
		}

		sort.Strings(localFilter)
	}

	if *all {
		localFilter = []string{}
	}

	var resource string
	for _, v := range changedArguments(oldRos, newRos, localFilter) {
		ss := strings.SplitN(v, ":", 2)
		if resource != ss[0][1:] {
			fmt.Println("\n" + ss[0][1:])
		}

		switch v[0] {
		case '-':
			if *markdown {
				fmt.Printf("-%v\n", color.RedString(ss[1]))
			} else {
				fmt.Printf("   %v\n", color.RedString(ss[1]))
			}
		case '+':
			if *markdown {
				fmt.Printf("+%v\n", color.GreenString(ss[1]))
			} else {
				fmt.Printf("   %v\n", color.GreenString(ss[1]))
			}
		}
		resource = ss[0][1:]
	}
	if *markdown {
		fmt.Println("```")
	}
}

// changedArguments are the arguments that only one of two releases has, each
// with - (gone) or + (new) before it: +/routing/bgp/template:input.filter-communities.
func changedArguments(oldRos, newRos Schema, filter []string) []string {
	names := func(s Schema) string {
		all := Go(s, "", filter)
		sort.Strings(all)
		return strings.Join(slices.Compact(all), "\n") + "\n" // or the last line of one differs from the same line in the other
	}
	var out []string
	for _, v := range strings.Split(godiffpatch.GeneratePatch("schema.json", names(oldRos), names(newRos)), "\n") {
		if len(v) < 2 || (v[0] != '-' && v[0] != '+') || v[:2] == "--" || v[:2] == "++" {
			continue
		}
		out = append(out, v)
	}
	return out
}

// runCheck compares the provider with the schemas of versions or channels and
// with the syntax dumps, and returns the number of problems.
func runCheck(out io.Writer, names []string) (int, error) {
	devices, deviceNames, err := loadDevices()
	if err != nil {
		return 0, err
	}
	set, err := loadSchemas(names, syntaxDir)
	if err != nil {
		return 0, err
	}
	if len(set.versions) == 0 {
		return 0, errors.New("no RouterOS schema to check against")
	}
	var results []checkResult
	for i, ros := range set.schemas {
		for _, d := range devices {
			mergeInto(ros, d)
		}
		results = append(results, check(ros, set.versions[i]))
	}
	known, err := loadKnown(*knownFile)
	if err != nil {
		return 0, err
	}
	if len(deviceNames) > 0 {
		fmt.Fprintf(out, "Device schemas: %s\n", strings.Join(deviceNames, ", "))
	}
	n := report(out, set.versions, results, known, len(set.skipped) == 0, *uncovered, *verbose)
	warnMissingDumps(set.releases)
	t, err := runTypeCheck(out)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		log.Printf("%d problem(s) against RouterOS %s: fix the provider, or %s", n,
			strings.Join(set.versions, ", "), *knownFile)
		if len(set.skipped) > 0 {
			log.Printf("not compared with RouterOS %s (skipped above): what only that release has counts as a problem",
				strings.Join(set.skipped, ", "))
		}
	}
	if t > 0 {
		log.Printf("%d type problem(s): fix the provider, or %s", t, *knownTypes)
	}
	return n + t, nil
}

// warnMissingDumps warns of channel releases without a syntax dump: their
// types are not checked until one is made (make schema-dump). A release counts
// also when it has no schema yet.
func warnMissingDumps(releases []string) {
	for _, v := range releases {
		if _, err := os.Stat(path.Join(syntaxDir, v+".json")); err != nil {
			log.Printf("warning: no syntax dump of RouterOS %s, its types are not checked: "+
				"make testenv-up VERSION=%s PACKAGES=all, then make schema-dump", v, v)
		}
	}
}

// filterKnown keeps the lines of known for paths under prefix.
func filterKnown(known map[string]knownType, prefix string) map[string]knownType {
	out := map[string]knownType{}
	for k, v := range known {
		if strings.HasPrefix(k, prefix) {
			out[k] = v
		}
	}
	return out
}

// runTypeCheck compares the provider's attribute types with the syntax
// dumps and returns the number of problems.
func runTypeCheck(out io.Writer) (int, error) {
	dumps, err := loadSyntaxDumps(syntaxDir)
	if err != nil {
		return 0, err
	}
	if len(dumps) == 0 {
		return 0, fmt.Errorf("no syntax dumps in %s", syntaxDir)
	}
	known, err := loadKnownTypes(*knownTypes)
	if err != nil {
		return 0, err
	}
	fmt.Fprintf(out, "Attribute types against the syntax of RouterOS %s\n", strings.Join(sortedVersions(dumps), ", "))
	lists, err := loadProbeDumps(listsDir, addedDir)
	if err != nil {
		return 0, err
	}
	if err := addReads(lists, dumps, "tools/schema_changes"); err != nil {
		return 0, err
	}
	docs, err := loadDocsTypes(*docsTypes)
	if err != nil {
		return 0, err
	}
	manual, err := loadManualVerdicts(manualVerdictsFile)
	if err != nil {
		return 0, err
	}
	findings, unused := allTypeFindings(dumps, lists, docs, manual)
	if *filter != "" {
		findings = slices.DeleteFunc(findings, func(f typeFinding) bool { return !strings.HasPrefix(f.Path, *filter) })
	}
	if *markdown {
		typesMarkdown(out, findings, known, sortedVersions(dumps))
		docsDefaults(out, dumps, docs)
		addedDefaults(out, lists)
		if d := jsonDisagreements(lists); len(d) > 0 {
			fmt.Fprintf(out, "\n#### The probe and print .json disagree (the router wins): %d\n\n", len(d))
			fmt.Fprintln(out, "| Argument | Release | Probe | .json |\n|---|---|---|---|")
			fmt.Fprintln(out, strings.Join(d, "\n"))
		}
		out = io.Discard // still fail on problems
	}
	for _, u := range unused {
		fmt.Fprintln(out, u)
	}
	if *filter != "" {
		return reportTypes(out, findings, filterKnown(known, *filter), *verbose), nil
	}
	return reportTypes(out, findings, known, *verbose) + len(unused), nil
}

var (
	rr = strings.NewReplacer("/add", "", "/set", "", "/reset", "")
)

func filterContains(base string, filter []string) bool {
	base = rr.Replace(base)
	for _, v := range filter {
		if base == v {
			return true
		}
	}
	return false
}

func Go(s Schema, base string, filter []string) []string {
	var res []string

	for k, v := range s {
		// if k == "_type" && v == "dir" {
		// 	fmt.Printf("%2d %v\n", level, base)
		// }
		if k != "_type" && (path.Base(base) == "add" || path.Base(base) == "set" || path.Base(base) == "reset") {
			if len(filter) > 0 {
				if filterContains(base, filter) {
					res = append(res, fmt.Sprintf("%v:%v", path.Dir(base), k))
				}
			} else {
				res = append(res, fmt.Sprintf("%v:%v", path.Dir(base), k))
			}
		}

		switch vv := v.(type) {
		case map[string]any:
			res = append(res, Go(vv, base+"/"+k, filter)...)
		default:
		}
	}

	return res
}

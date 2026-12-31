package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-routeros/routeros/v3"
)

// Syntax dumps: what /console/inspect request=syntax and request=completion
// say about every argument of the add and set commands of a RouterOS
// release, read from a CHR (-syntax-dump). The restraml schemas only name
// the arguments; these give the type of each value (number and range, time,
// address, enum values, yes/no), which -check compares with the provider's
// attribute types (types.go). One file per release, one argument per line,
// so that a diff between two releases shows what changed.
const syntaxDir = "tools/schema_changes/syntax"

// syntaxNode is one line of /console/inspect request=syntax: a symbol, its
// definition or explanation, and how deep it is nested.
type syntaxNode struct {
	Nested int
	Kind   string // "d" definition, "e" explanation
	Symbol string
	Text   string
}

func (n syntaxNode) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{n.Nested, n.Kind, n.Symbol, n.Text})
}

func (n *syntaxNode) UnmarshalJSON(b []byte) error {
	var a []any
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	if len(a) != 4 {
		return fmt.Errorf("syntax node %s: want 4 fields", b)
	}
	nested, _ := a[0].(float64)
	n.Nested = int(nested)
	n.Kind, _ = a[1].(string)
	n.Symbol, _ = a[2].(string)
	n.Text, _ = a[3].(string)
	return nil
}

// argSyntax is what RouterOS says about the value of one argument.
type argSyntax struct {
	// Command the description comes from: set, or add if set lacks the argument.
	Cmd    string       `json:"cmd"`
	Syntax []syntaxNode `json:"syntax,omitempty"`
	// Values the console completes, by style: "arg" for keywords such as
	// yes and no, "none" for values and names of other items.
	Completion map[string][]string `json:"completion,omitempty"`
}

// syntaxDump maps "path argument" (e.g. "/ip/address address") to its syntax.
type syntaxDump map[string]argSyntax

// inspector runs /console/inspect requests on a router.
type inspector struct {
	c *routeros.Client
}

func (in inspector) inspect(ctx context.Context, request, path string) ([]map[string]string, error) {
	args := []string{"/console/inspect", "=request=" + request}
	if path != "" {
		args = append(args, "=path="+path)
	}
	r, err := in.c.RunArgsContext(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("inspect %s %s: %w", request, path, err)
	}
	var out []map[string]string
	for _, s := range r.Re {
		out = append(out, s.Map)
	}
	return out, nil
}

// syntaxOf reads the syntax and completions of one argument (path in the
// comma form of /console/inspect: ip,address,set,address).
func (in inspector) syntaxOf(ctx context.Context, cmd, path string) (argSyntax, error) {
	a := argSyntax{Cmd: cmd}
	syn, err := in.inspect(ctx, "syntax", path)
	if err != nil {
		return a, err
	}
	for _, s := range syn {
		n, _ := strconv.Atoi(s["nested"])
		kind := "d"
		if s["symbol-type"] == "explanation" {
			kind = "e"
		}
		a.Syntax = append(a.Syntax, syntaxNode{Nested: n, Kind: kind, Symbol: s["symbol"], Text: s["text"]})
	}
	comp, err := in.inspect(ctx, "completion", path)
	if err != nil {
		return a, err
	}
	for _, c := range comp {
		if c["show"] != "true" || c["style"] == "syntax-meta" {
			continue
		}
		if a.Completion == nil {
			a.Completion = map[string][]string{}
		}
		a.Completion[c["style"]] = append(a.Completion[c["style"]], c["completion"])
	}
	for _, v := range a.Completion {
		sort.Strings(v)
	}
	return redactMACs(a), nil
}

// reMAC is a MAC address. RouterOS shows those of the router itself: as
// completions (the radios of a real router as labels of /interface/wifi),
// read back (the MAC of a port) and picked for a new item. The files keep
// none of them (redactMAC).
var reMAC = regexp.MustCompile(`\b[0-9A-Fa-f]{2}(:[0-9A-Fa-f]{2}){5}\b`)

const macPlaceholder = "redacted-mac"

// redactMAC puts macPlaceholder in place of every MAC address in s but the
// probe's own samples (02:00:00:00:01:xx), and the addresses that are the
// same on every router: all zeros, all ones (masks, defaults) and
// multicast (01:80:C2:00:00:00, the group address of STP).
func redactMAC(s string) string {
	return reMAC.ReplaceAllStringFunc(s, func(m string) string {
		u := strings.ToUpper(m)
		first, _ := strconv.ParseUint(u[:2], 16, 8)
		if strings.HasPrefix(u, "02:00:00:00:01:") || u == "00:00:00:00:00:00" || u == "FF:FF:FF:FF:FF:FF" ||
			first&1 == 1 {
			return m
		}
		return macPlaceholder
	})
}

func redactMACs(a argSyntax) argSyntax {
	for i := range a.Syntax {
		a.Syntax[i].Text = redactMAC(a.Syntax[i].Text)
	}
	for k, v := range a.Completion {
		for i := range v {
			v[i] = redactMAC(v[i])
		}
		a.Completion[k] = v
	}
	return a
}

// argPath is one argument of an add or set command to read.
type argPath struct {
	path, cmd, arg string
}

// walk lists the arguments of every add and set command under path (comma
// form, "" for the root).
func (in inspector) walk(ctx context.Context, path string, out *[]argPath) error {
	children, err := in.inspect(ctx, "child", path)
	if err != nil {
		return err
	}
	for _, c := range children {
		if c["type"] != "child" {
			continue
		}
		child := c["name"]
		if path != "" {
			child = path + "," + c["name"]
		}
		switch c["node-type"] {
		case "dir", "path":
			if err := in.walk(ctx, child, out); err != nil {
				return err
			}
		case "cmd":
			if c["name"] != "add" && c["name"] != "set" {
				continue
			}
			args, err := in.inspect(ctx, "child", child)
			if err != nil {
				return err
			}
			for _, a := range args {
				if a["type"] == "child" && a["node-type"] == "arg" && !commandArgs[a["name"]] {
					*out = append(*out, argPath{path: "/" + strings.ReplaceAll(path, ",", "/"), cmd: c["name"], arg: a["name"]})
				}
			}
		}
	}
	return nil
}

// dumpSyntax reads the syntax of every add and set argument of the router at
// address and returns it with the router's version.
func dumpSyntax(ctx context.Context, address, user, password string, workers int) (string, syntaxDump, error) {
	c, err := dialAPI(ctx, address, user, password)
	if err != nil {
		return "", nil, err
	}
	defer c.Close()
	c.Async()
	in := inspector{c}

	r, err := c.RunContext(ctx, "/system/resource/print")
	if err != nil || len(r.Re) == 0 {
		return "", nil, fmt.Errorf("version of the router: %v", err)
	}
	version, _, _ := strings.Cut(r.Re[0].Map["version"], " ")
	// arm64 CHR has packages x86 has not (ZeroTier): its dump is kept apart.
	if r.Re[0].Map["architecture-name"] == "arm64" {
		version += "-arm64"
	}

	var args []argPath
	if err := in.walk(ctx, "", &args); err != nil {
		return "", nil, err
	}
	log.Printf("RouterOS %s: %d add and set arguments", version, len(args))

	results := make([]argSyntax, len(args))
	errs := make([]error, len(args))
	var wg sync.WaitGroup
	next := make(chan int)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				a := args[i]
				p := strings.ReplaceAll(strings.Trim(a.path, "/"), "/", ",") + "," + a.cmd + "," + a.arg
				results[i], errs[i] = in.syntaxOf(ctx, a.cmd, p)
			}
		}()
	}
	start := time.Now()
	for i := range args {
		if i > 0 && i%1000 == 0 {
			log.Printf("  %d/%d (%s)", i, len(args), time.Since(start).Round(time.Second))
		}
		next <- i
	}
	close(next)
	wg.Wait()

	dump := syntaxDump{}
	for i, a := range args {
		if errs[i] != nil {
			return "", nil, errs[i]
		}
		key := a.path + " " + a.arg
		// set describes the item; add only for what set does not take.
		if prev, ok := dump[key]; ok && prev.Cmd == "set" {
			continue
		}
		dump[key] = results[i]
	}
	return version, dump, nil
}

// write saves a dump, one argument per line in key order.
func (d syntaxDump) write(w io.Writer) error {
	keys := make([]string, 0, len(d))
	for k := range d {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	bw := bufio.NewWriter(w)
	bw.WriteString("{\n")
	for i, k := range keys {
		kb, _ := json.Marshal(k)
		vb, err := json.Marshal(d[k])
		if err != nil {
			return err
		}
		sep := ","
		if i == len(keys)-1 {
			sep = ""
		}
		fmt.Fprintf(bw, "%s: %s%s\n", kb, vb, sep)
	}
	bw.WriteString("}\n")
	return bw.Flush()
}

// loadSyntaxDumps reads every dump in dir, by version.
func loadSyntaxDumps(dir string) (map[string]syntaxDump, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	dumps := map[string]syntaxDump{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var d syntaxDump
		if err := json.Unmarshal(b, &d); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		dumps[strings.TrimSuffix(filepath.Base(f), ".json")] = d
	}
	return dumps, nil
}

// get returns the syntax of an argument at path.
func (d syntaxDump) get(path, arg string) (argSyntax, bool) {
	a, ok := d[path+" "+arg]
	return a, ok
}

// args lists the arguments of one path, sorted.
func (d syntaxDump) args(path string) []string {
	var out []string
	for k := range d {
		if p, arg, _ := strings.Cut(k, " "); p == path {
			out = append(out, arg)
		}
	}
	slices.Sort(out)
	return out
}

// byMenu lists the arguments of every path, as args does for one.
func (d syntaxDump) byMenu() map[string][]string {
	out := map[string][]string{}
	for k := range d {
		path, arg, _ := strings.Cut(k, " ")
		out[path] = append(out[path], arg)
	}
	for _, args := range out {
		slices.Sort(args)
	}
	return out
}

// syntaxDumpCmd dumps the syntax of the test router that make testenv-env
// describes (plain API port on 127.0.0.1), or of the real router of
// -hardware, into syntaxDir. It only reads.
func syntaxDumpCmd() error {
	address := "127.0.0.1:" + os.Getenv("ROS_TEST_API_PORT")
	if *hardware != "" {
		var err error
		if address, err = hardwareAddress(*hardware); err != nil {
			return err
		}
	} else if os.Getenv("ROS_TEST_API_PORT") == "" {
		return fmt.Errorf(`no test router: eval "$(make -s testenv-env NAME=...)" first`)
	}
	user := os.Getenv("ROS_USERNAME")
	if user == "" {
		user = "admin"
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	version, dump, err := dumpSyntax(ctx, address, user, os.Getenv("ROS_PASSWORD"), 8)
	if err != nil {
		return err
	}
	if *hardware != "" {
		version = hardwareVersion(version, *hardware)
	}
	if err := os.MkdirAll(syntaxDir, 0o755); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(syntaxDir, version+".json"))
	if err != nil {
		return err
	}
	if err := dump.write(f); err != nil {
		f.Close()
		return err
	}
	log.Printf("wrote %s (%d arguments)", f.Name(), len(dump))
	return f.Close()
}

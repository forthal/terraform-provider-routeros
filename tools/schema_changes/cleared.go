package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// cleared/<version>.txt has what clears each argument, as the probe measured it
// (clear_probe.go), one argument a line.
const clearedDir = "tools/schema_changes/cleared"

type clearObservation string

const (
	clearDone    clearObservation = "cleared" // by each of ways=
	clearNever   clearObservation = "never"   // by none of those tried
	clearDiffers clearObservation = "differs" // by another way on another item
	clearUnknown clearObservation = "unknown" // could not be measured
)

// clearBehavior is what the probe saw of one argument.
type clearBehavior struct {
	Obs   clearObservation
	Ways  []string // unset, empty, or the value to send; the best one first
	Value string   // the value that was cleared
	Items []string // the items it was measured on
	New   []string // what each of them had without the argument, "-" when not reported
	Why   string
	// guarded: unknown for no other reason than that the probe does not write what the
	// measurement takes. Only while it runs: the reason in the file says so.
	guarded bool
	// failed: unknown because the measurement itself went wrong, as without an export. Also
	// only while it runs.
	failed bool
}

func (b clearBehavior) line(key string) string {
	f := []string{key, string(b.Obs)}
	if len(b.Ways) > 0 {
		f = append(f, "ways="+escapeValues(b.Ways))
	}
	if len(b.Items) > 0 {
		f = append(f, "value="+escapeValues([]string{b.Value}), "items="+escapeValues(b.Items), "new="+escapeValues(b.New))
	}
	line := strings.Join(f, " ")
	if b.Why != "" {
		line += " # " + strings.Join(strings.Fields(b.Why), " ")
	}
	return line
}

func parseCleared(line string) (string, clearBehavior, error) {
	line, why, _ := strings.Cut(line, " # ")
	fl := strings.Fields(line)
	if len(fl) < 3 || !slices.Contains([]clearObservation{clearDone, clearNever, clearDiffers, clearUnknown}, clearObservation(fl[2])) {
		return "", clearBehavior{}, errors.New(`want "path argument cleared|never|differs|unknown [field...] [# why]"`)
	}
	b := clearBehavior{Obs: clearObservation(fl[2]), Why: why}
	for _, f := range fl[3:] {
		k, v, ok := strings.Cut(f, "=")
		switch {
		case ok && k == "ways":
			b.Ways = unescapeValues(v)
		case ok && k == "value":
			b.Value = unescapeValues(v)[0]
		case ok && k == "items":
			b.Items = unescapeValues(v)
		case ok && k == "new":
			b.New = unescapeValues(v)
		default:
			return "", clearBehavior{}, fmt.Errorf("bad field %q", f)
		}
	}
	switch {
	case (b.Obs == clearDone) != (len(b.Ways) > 0):
		return "", clearBehavior{}, errors.New("cleared needs ways=, and nothing else has it")
	case b.Obs != clearUnknown && len(b.Items) < 2:
		return "", clearBehavior{}, errors.New("a verdict needs two items or more")
	case len(b.New) != len(b.Items):
		return "", clearBehavior{}, errors.New("new= has not one value for each of items=")
	}
	return fl[0] + " " + fl[1], b, nil
}

func writeCleared(file, version string, cleared map[string]clearBehavior) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# What clears each argument of RouterOS %s, so that the item is as one that never had it,\n", version)
	b.WriteString("# as the probe measured it on a test router (go run ./tools/schema_changes -list-probe).\n" +
		"# ways=: unset (!argument), empty, or the value to send, the best one\n" +
		"# first. value= was written before, items= are what it was measured on, each added without the\n" +
		"# argument, and new= what they had without it (-: not reported). never: nothing cleared it;\n" +
		"# differs: another way on another item; unknown: not measured, and why.\n")
	for _, k := range slices.Sorted(maps.Keys(cleared)) {
		b.WriteString(redactMAC(cleared[k].line(k)) + "\n")
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}

// loadCleared reads a file; without one there is nothing.
func loadCleared(file string) (map[string]clearBehavior, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]clearBehavior{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]clearBehavior{}
	for i, line := range strings.Split(string(b), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, c, err := parseCleared(line)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w: %q", file, i+1, err, line)
		}
		out[k] = c
	}
	return out, nil
}

// loadClearedDumps reads cleared/, by release.
func loadClearedDumps(dir string) (map[string]map[string]clearBehavior, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]clearBehavior{}
	for _, file := range files {
		if out[strings.TrimSuffix(filepath.Base(file), ".txt")], err = loadCleared(file); err != nil {
			return nil, err
		}
	}
	return out, nil
}

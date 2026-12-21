package main

import (
	"bufio"
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"strings"
)

const samplesFile = "tools/schema_changes/samples.txt"

// sampleLine gives the list probe the values to write to an argument whose
// syntax does not say what it takes (an address with a mask, a rate with a
// burst), and the arguments RouterOS needs set first (protocol=tcp before
// tcp-flags), from the MikroTik manual.
type sampleLine struct {
	path   string // a menu, or a path.Match pattern (/ip/firewall/*)
	arg    string
	values []string
	with   [][2]string
	source string
}

// loadSamples reads lines of "path argument value [value] [with=a=v,b=v] #
// source". Values are escaped as in the probe files (%20 a space, %2C a
// comma, %23 #, %25 %), so a value of with= can hold a comma; a later line
// of the same path and argument is refused, as only the first would count.
func loadSamples(file string) ([]sampleLine, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []sampleLine
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		body, source, _ := strings.Cut(line, "#")
		f := strings.Fields(body)
		bad := func(why string) error { return fmt.Errorf("%s:%d: %s", file, n, why) }
		if len(f) < 3 {
			return nil, bad(`want "path argument value [value] [with=a=v,b=v] # source"`)
		}
		if strings.TrimSpace(source) == "" {
			return nil, bad("no source after #: say where the values come from (the manual's page)")
		}
		s := sampleLine{path: f[0], arg: f[1], source: strings.TrimSpace(source)}
		if _, err := path.Match(s.path, "/"); err != nil || !strings.HasPrefix(s.path, "/") {
			return nil, bad("bad path " + s.path)
		}
		for _, v := range f[2:] {
			w, ok := strings.CutPrefix(v, "with=")
			if !ok {
				if len(s.with) > 0 {
					return nil, bad("values go before with=")
				}
				s.values = append(s.values, dumpUnescaper.Replace(v))
				continue
			}
			for _, kv := range strings.Split(w, ",") {
				k, val, ok := strings.Cut(kv, "=")
				if !ok || k == "" {
					return nil, bad("with= wants arg=value[,arg=value]")
				}
				s.with = append(s.with, [2]string{k, dumpUnescaper.Replace(val)})
			}
		}
		if len(s.values) == 0 || len(s.values) > 2 {
			return nil, bad("one or two values")
		}
		if seen[s.path+" "+s.arg] {
			return nil, bad("a second line for " + s.path + " " + s.arg)
		}
		seen[s.path+" "+s.arg] = true
		out = append(out, s)
	}
	return out, sc.Err()
}

// samplesFor finds the line of a menu's argument: one that names the menu
// before a pattern, and patterns in the file's order.
func samplesFor(lines []sampleLine, menu, arg string) (sampleLine, bool) {
	for _, s := range lines {
		if s.arg == arg && s.path == menu {
			return s, true
		}
	}
	for _, s := range lines {
		if ok, _ := path.Match(s.path, menu); ok && s.arg == arg {
			return s, true
		}
	}
	return sampleLine{}, false
}

// probeWith sets the arguments a sample needs first, probes arg, and puts
// them back afterwards (after arg, which may need them to be unset).
func (p *prober) probeWith(ctx context.Context, t *probeTarget, arg string, samples []string, with [][2]string) argBehavior {
	for i, kv := range with {
		if _, shown := t.values[kv[0]]; !shown {
			if v, err := p.get(ctx, t, kv[0]); err == nil && v != "" && v != "nil" {
				t.values = maps.Clone(t.values)
				t.values[kv[0]] = strings.ReplaceAll(v, ";", ",")
			}
		}
		if err := p.set(ctx, t, kv[0], kv[1]); err != nil {
			for j := i; j >= 0; j-- {
				p.restore(context.WithoutCancel(ctx), t, with[j][0])
			}
			return argBehavior{Obs: obsUnknown, Why: fmt.Sprintf("%s=%s, needed first, refused: %v", kv[0], kv[1], err)}
		}
	}
	defer func() {
		for j := len(with) - 1; j >= 0; j-- {
			p.restore(context.WithoutCancel(ctx), t, with[j][0])
		}
	}()
	return p.probeArg(ctx, t, arg, samples)
}

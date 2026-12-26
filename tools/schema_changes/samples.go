package main

import (
	"bufio"
	"context"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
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
				if name, unset := strings.CutPrefix(kv, "!"); unset && name != "" && !ok {
					k, ok = kv, true // !arg: unset first
				}
				if !ok || k == "" || strings.HasPrefix(k, "!") && val != "" {
					return nil, bad("with= wants arg=value or !arg[,...]")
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
// them back afterwards (after arg, which may need them to be unset). Those
// written !arg are unset first, the others set in one set, as RouterOS may
// take them only together (type=dns with a DNS name as host of netwatch),
// and put back in one set too.
func (p *prober) probeWith(ctx context.Context, t *probeTarget, arg string, samples []string, with [][2]string) argBehavior {
	if len(with) == 0 {
		return p.probeArg(ctx, t, arg, samples)
	}
	var keys, unset, written []string
	set := map[string]string{}
	for _, kv := range with {
		k, isUnset := strings.CutPrefix(kv[0], "!")
		keys = append(keys, k)
		if isUnset {
			unset = append(unset, k)
			written = append(written, "!"+k)
		} else {
			set[k] = kv[1]
			written = append(written, k+"="+kv[1])
		}
	}
	for i, k := range keys {
		why, _ := p.noWayBackUnseen(ctx, t, k)
		if strings.HasPrefix(with[i][0], "!") && t.values[k] == "" && why != whyNotRead {
			continue // Nothing changes.
		}
		if why != "" {
			return argBehavior{Obs: obsUnknown, Why: k + ", needed first: " + why}
		}
	}
	restore := func() { p.restoreAll(context.WithoutCancel(ctx), t, keys) }
	refused := func(err error) argBehavior {
		restore()
		return argBehavior{Obs: obsUnknown, Why: refusedWhy(strings.Join(written, ",")+", needed first,", err)}
	}
	for _, k := range unset {
		q := []string{t.path + "/unset", "=value-name=" + k}
		if t.id != "" {
			q = append(q, "=numbers="+t.id)
		}
		if _, _, err := p.r.run(ctx, q...); err != nil {
			// A menu without unset (an LTE APN) takes an empty value or
			// none, as restore does.
			if p.clear(ctx, t, k) != nil {
				return refused(err)
			}
		}
	}
	if len(set) > 0 {
		q := append([]string{t.path + "/set"}, t.idArgs()...)
		for _, k := range slices.Sorted(maps.Keys(set)) {
			q = append(q, "="+k+"="+set[k])
		}
		if _, _, err := p.r.run(ctx, q...); err != nil {
			return refused(err)
		}
	}
	defer restore()
	return p.probeArg(ctx, t, arg, samples)
}

// restoreAll puts arguments back as they were before the probe: those that
// had a value in one set (RouterOS may take them only together), then each
// on its own where that set is refused, and those without a value unset. One can
// keep RouterOS from taking another (no certificate for a CAP that is locked to its
// CAPsMAN), so what was refused is tried again as long as others go back.
func (p *prober) restoreAll(ctx context.Context, t *probeTarget, keys []string) {
	left, errs := p.tryRestore(ctx, t, keys)
	if t.created {
		return // An item the probe added is removed after it anyway.
	}
	for i, k := range left {
		p.failedRestores = append(p.failedRestores, notPutBack(t, k, errs[i]))
	}
}

// tryRestore returns what is not back, and why. It writes no secret (secrets.go).
func (p *prober) tryRestore(ctx context.Context, t *probeTarget, keys []string) (failed []string, why []error) {
	if !t.created {
		keys = slices.DeleteFunc(slices.Clone(keys), func(k string) bool {
			no := secretArg(t.path, k) || reMasked.MatchString(t.values[k])
			if no {
				failed, why = append(failed, k), append(why, errSecret)
			}
			return no
		})
	}
	for len(keys) > 0 {
		var left []string
		var errs []error
		together := p.setTogether(ctx, t, keys)
		for _, k := range slices.Backward(keys) {
			if together && t.values[k] != "" {
				continue
			}
			if err := p.putArgBack(ctx, t, k); err != nil {
				left, errs = append(left, k), append(errs, err)
			}
		}
		if len(left) == len(keys) || t.created {
			return append(failed, left...), append(why, errs...)
		}
		slices.Reverse(left)
		keys = left
	}
	return failed, why
}

// setTogether writes the old values of the arguments that had one in one set, where
// there are two or more.
func (p *prober) setTogether(ctx context.Context, t *probeTarget, keys []string) bool {
	q := append([]string{t.path + "/set"}, t.idArgs()...)
	n := 0
	for _, k := range keys {
		if v := t.values[k]; v != "" {
			q = append(q, "="+k+"="+v)
			n++
		}
	}
	if n < 2 {
		return false
	}
	_, _, err := p.r.run(ctx, q...)
	return err == nil
}

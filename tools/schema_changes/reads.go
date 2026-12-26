package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// reads/<version>.txt has what RouterOS shows of each argument after a write: of every
// sample, and of every way to clear it that is a value. A value that comes back in another
// form is a change in every plan, unless the attribute compares the two. The file also has
// what an argument shows after the item that it names was removed (in_use.go).
//
// The probe writes one value over another, and RouterOS can keep a part of that: 0 over 128:0
// is 0:0 for icmp-options. So a value that comes back with a part added is asked again on a
// new item. And a write of one setting can change another one, which is asked of settings.
const readsDir = "tools/schema_changes/reads"

const (
	readAbsent = "(absent)"       // print leaves the argument out
	readSecret = "(another)"      // a secret, and not the one that was written
	goneMark   = "removed@"       // the question about the item of a menu, next to those about values
	goneNumber = "(number)"       // *8: what the argument names is not there any more
	goneName   = "(kept)"         // the name of the item that is gone
	goneItem   = "(removed)"      // the item with the argument went, too
	goneNo     = "(not removed)"  // RouterOS refuses the removal
	newMark    = "new@"           // in front of a value: what a new item shows that was added with it
	byMark     = "by@"            // in front of an argument: what this one shows after a write of that one alone
	byAny      = "*"              // in the place of that argument: no write of another one changed this
	noUseOf    = "in use: "       // in front of the reason why nobody measured that
	noReadOf   = "no sample read" // of the values
)

// readAnswers is what the probe read of one argument.
type readAnswers struct {
	shown map[string]string // by the value written
	gone  map[string]string // by the menu of the item that it named
	fresh map[string]string // on a new item, by the value that it was added with
	by    map[string]string // by the argument that was written alone, and changed this one
	why   string            // what could not be measured
}

// saw keeps what an argument shows after a write. The first answer counts: a later one
// is of an item where the probe has changed more.
func (p *prober) saw(path, arg, written, now string, shown bool) {
	if written == "" {
		return
	}
	switch {
	case !shown:
		now = readAbsent
	case secretArg(path, arg) && now != written && now != "":
		now = readSecret
	}
	a := p.answersOf(path, arg)
	if _, ok := a.shown[written]; !ok {
		a.shown[written] = now
	}
}

func (p *prober) answersOf(path, arg string) readAnswers {
	if p.reads == nil {
		p.reads = map[string]readAnswers{}
	}
	key := path + " " + arg
	if _, ok := p.reads[key]; !ok {
		p.reads[key] = readAnswers{shown: map[string]string{}, gone: map[string]string{}, fresh: map[string]string{}, by: map[string]string{}}
	}
	return p.reads[key]
}

func (p *prober) readFailed(path, arg, why string) {
	a := p.answersOf(path, arg)
	if a.why == "" {
		a.why = why
		p.reads[path+" "+arg] = a
	}
}

// readRest writes the samples that the probe has not read yet, on an item where it may
// write the argument anyway. It returns the last refusal, which matters only where there
// is another way to try. A lost connection stops the probe by itself.
func (p *prober) readRest(ctx context.Context, t *probeTarget, arg string, values []string) (refused error) {
	for _, v := range values {
		if _, ok := p.answersOf(t.path, arg).shown[v]; ok || ctx.Err() != nil {
			continue
		}
		if err := p.set(ctx, t, arg, v); err != nil {
			refused = err
			if lostConnection(err) {
				return err
			}
			continue
		}
		it, err := p.item(ctx, t)
		if err != nil {
			return err
		}
		now, shown := it[arg]
		p.saw(t.path, arg, v, now, shown)
	}
	return refused
}

// readOthers reads the arguments that clearMenu cannot measure, as add refuses to go
// without them: on an item that has them, or on new ones where a set is refused.
func (p *prober) readOthers(ctx context.Context, path string, dump syntaxDump, least map[string]string) {
	for _, arg := range dump.args(path) {
		if ctx.Err() != nil {
			return
		}
		if slices.Contains([]string{"comment", "disabled", "name"}, arg) || hardwareSkip(path, arg) || skipArg(path, arg) ||
			p.leaveAlone[path+" "+arg] != "" || len(p.answersOf(path, arg).shown) > 0 {
			continue
		}
		a, _ := dump.get(path, arg)
		values := p.clearValues(path, arg, a)
		line, _ := samplesFor(p.samples, path, arg)
		args := maps.Clone(least)
		for _, kv := range line.with {
			args[kv[0]] = kv[1]
		}
		if err := p.readOn(ctx, path, arg, args, values); err != nil {
			for _, v := range values { // Maybe only an add takes it.
				args[arg] = v
				if e := p.readOn(ctx, path, arg, args, nil); e != nil {
					err = e
				}
			}
			if len(p.answersOf(path, arg).shown) == 0 {
				p.readFailed(path, arg, routerMessage(err))
			}
		}
	}
}

// readOn adds an item, and reads what it has of the argument, and after each value.
func (p *prober) readOn(ctx context.Context, path, arg string, args map[string]string, values []string) error {
	id, err := p.addItem(ctx, probeItem{path, args})
	if err != nil {
		return err
	}
	t := &probeTarget{path: path, id: id, created: true}
	defer func() { p.remove(context.WithoutCancel(ctx), path, t.id) }()
	if v := args[arg]; v != "" {
		it, err := p.item(ctx, t)
		if err != nil {
			return err
		}
		now, shown := it[arg]
		p.saw(path, arg, v, now, shown)
	}
	return p.readRest(ctx, t, arg, values)
}

// readNew asks again, on new items, for the values that came back with a part added.
func (p *prober) readNew(ctx context.Context, path string, dump syntaxDump, least map[string]string) {
	for _, key := range slices.Sorted(maps.Keys(p.reads)) {
		menu, arg, _ := strings.Cut(key, " ")
		if menu != path {
			continue
		}
		a := p.answersOf(path, arg)
		syntax, _ := dump.get(path, arg)
		line, _ := samplesFor(p.samples, path, arg)
		for _, written := range slices.Sorted(maps.Keys(a.shown)) {
			if ctx.Err() != nil {
				return
			}
			if (wroteRead{written, a.shown[written]}).added() == "" || !meant(arg, syntax, line.values, written) {
				continue
			}
			args := maps.Clone(least)
			for _, kv := range line.with {
				args[kv[0]] = kv[1]
			}
			args[arg] = written
			now, err := p.shownByNew(ctx, path, arg, args)
			if err != nil {
				p.readFailed(path, arg, written+" on a new item: "+routerMessage(err))
				continue
			}
			a.fresh[written] = now
		}
	}
}

// shownByNew adds an item, and says what it shows of the argument.
func (p *prober) shownByNew(ctx context.Context, path, arg string, args map[string]string) (string, error) {
	id, err := p.addItem(ctx, probeItem{path, args})
	if err != nil {
		return "", err
	}
	defer p.remove(context.WithoutCancel(ctx), path, id)
	it, err := p.item(ctx, &probeTarget{path: path, id: id, created: true})
	if err != nil {
		return "", err
	}
	if now, shown := it[arg]; shown {
		return now, nil
	}
	return readAbsent, nil
}

// readOthersAfter asks whether a write of one setting changes another one: /tool/sms loses
// allowed-number with every write that does not have it. All of them get a value that is not
// the default, in one write, and then each is written alone.
func (p *prober) readOthersAfter(ctx context.Context, it *foundItem, dump syntaxDump) {
	path := it.t.path
	values := map[string]string{}
	for _, arg := range it.args {
		if it.blocked(arg) != "" || ctx.Err() != nil {
			continue
		}
		// By what it read, and not by what clears the argument: where another one changes it,
		// that can be without an answer.
		a, _ := dump.get(path, arg)
		shown := p.reads[path+" "+arg].shown
		for _, v := range p.clearValues(path, arg, a) {
			if now := shown[v]; now == "" || now == readAbsent || yesNo(now) == yesNo(it.before[arg]) {
				continue
			}
			next := maps.Clone(values)
			next[arg] = v
			err := p.setAll(ctx, it.t, next)
			if lostConnection(err) {
				return
			}
			if err == nil { // What RouterOS refuses next to the others is left out.
				values = next
				break
			}
		}
	}
	asked := map[string]bool{}
	for _, arg := range slices.Sorted(maps.Keys(values)) {
		if ctx.Err() != nil || p.setAll(ctx, it.t, values) != nil {
			return
		}
		before, err := p.item(ctx, it.t)
		if err != nil {
			return
		}
		a, _ := dump.get(path, arg)
		// Another value first, as RouterOS may do nothing for the one that it has.
		another := slices.DeleteFunc(slices.Clone(p.clearValues(path, arg, a)), func(v string) bool { return v == values[arg] })
		written := slices.ContainsFunc(append(another, values[arg]), func(v string) bool { return ctx.Err() == nil && p.set(ctx, it.t, arg, v) == nil })
		after, err := p.item(ctx, it.t)
		if err != nil {
			return
		}
		if !written {
			continue
		}
		for other := range values {
			if other == arg || before[other] == "" {
				continue
			}
			asked[other] = true
			now, shown := after[other]
			if shown && now == before[other] {
				continue
			}
			switch {
			case !shown:
				now = readAbsent
			case secretArg(path, other) && now != "":
				now = readSecret
			}
			p.answersOf(path, other).by[arg] = now
		}
	}
	for other := range asked {
		if a := p.answersOf(path, other); len(a.by) == 0 {
			a.by[byAny] = goneName
		}
	}
}

// takeReads are the answers of the menu that is done.
func (p *prober) takeReads() map[string]readAnswers {
	out := p.reads
	p.reads = nil
	for key, a := range out {
		if len(a.shown)+len(a.gone)+len(a.fresh)+len(a.by) == 0 && a.why == "" {
			a.why = noReadOf
			out[key] = a
		}
	}
	return out
}

// A value can have an = in it, which here is what ends it.
func escapeWritten(v string) string {
	return strings.ReplaceAll(dumpEscaper.Replace(v), "=", "%3D")
}

func unescapeWritten(v string) string {
	return dumpUnescaper.Replace(strings.ReplaceAll(v, "%3D", "="))
}

func (a readAnswers) line(key string) string {
	line := key
	for _, v := range slices.Sorted(maps.Keys(a.shown)) {
		line += " " + escapeWritten(v) + "=" + dumpEscaper.Replace(a.shown[v])
	}
	for _, menu := range slices.Sorted(maps.Keys(a.gone)) {
		line += " " + goneMark + menu + "=" + dumpEscaper.Replace(a.gone[menu])
	}
	for _, v := range slices.Sorted(maps.Keys(a.fresh)) {
		line += " " + newMark + escapeWritten(v) + "=" + dumpEscaper.Replace(a.fresh[v])
	}
	for _, arg := range slices.Sorted(maps.Keys(a.by)) {
		line += " " + byMark + arg + "=" + dumpEscaper.Replace(a.by[arg])
	}
	if len(a.shown)+len(a.gone)+len(a.fresh)+len(a.by) == 0 {
		line += " unknown"
	}
	if a.why != "" {
		line += " # " + strings.Join(strings.Fields(a.why), " ")
	}
	return line
}

func parseReads(line string) (string, readAnswers, error) {
	line, why, _ := strings.Cut(line, " # ")
	f := strings.Fields(line)
	a := readAnswers{shown: map[string]string{}, gone: map[string]string{}, fresh: map[string]string{}, by: map[string]string{}, why: why}
	if len(f) < 3 {
		return "", a, errors.New(`want "path argument written=shown..." or "path argument unknown # why"`)
	}
	for _, pair := range f[2:] {
		if pair == "unknown" && len(f) == 3 {
			continue
		}
		v, shown, ok := strings.Cut(pair, "=")
		if !ok || v == "" {
			return "", a, fmt.Errorf("bad field %q", pair)
		}
		shown = dumpUnescaper.Replace(shown)
		if menu, ok := strings.CutPrefix(v, goneMark); ok && strings.HasPrefix(menu, "/") {
			a.gone[menu] = shown
		} else if v, ok := strings.CutPrefix(v, newMark); ok {
			a.fresh[unescapeWritten(v)] = shown
		} else if arg, ok := strings.CutPrefix(v, byMark); ok {
			a.by[arg] = shown
		} else {
			a.shown[unescapeWritten(v)] = shown
		}
	}
	return f[0] + " " + f[1], a, nil
}

func writeReads(file, version string, reads map[string]readAnswers) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# What RouterOS %s shows of each argument after a write, as the probe measured it on a test\n", version)
	b.WriteString("# router (go run ./tools/schema_changes -list-probe): written=shown, " + readAbsent + " where print\n" +
		"# leaves it out, " + readSecret + " for a secret that is not the one written. " + goneMark + "menu= is what it shows\n" +
		"# after the item of that menu that it names was removed: " + goneNumber + " that names nothing, the name\n" +
		"# " + goneName + ", the item itself " + goneItem + ", the removal refused " + goneNo + ", or a value.\n" +
		"# " + newMark + "written= is what a new item shows that was added with the value. " + byMark + "argument= is what this one\n" +
		"# shows after a write of that argument alone, which changed it, and " + byMark + byAny + "=" + goneName + " that none did.\n")
	for _, k := range slices.Sorted(maps.Keys(reads)) {
		b.WriteString(redactMAC(reads[k].line(k)) + "\n")
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}

// loadReads reads a file; without one there is nothing.
func loadReads(file string) (map[string]readAnswers, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]readAnswers{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]readAnswers{}
	for i, line := range strings.Split(string(b), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, a, err := parseReads(line)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w: %q", file, i+1, err, line)
		}
		out[k] = a
	}
	return out, nil
}

// loadReadDumps reads reads/, by release.
func loadReadDumps(dir string) (map[string]map[string]readAnswers, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]readAnswers{}
	for _, file := range files {
		if out[strings.TrimSuffix(filepath.Base(file), ".txt")], err = loadReads(file); err != nil {
			return nil, err
		}
	}
	return out, nil
}

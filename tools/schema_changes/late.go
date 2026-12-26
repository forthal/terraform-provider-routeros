package main

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// RouterOS can refuse the name or the number of an item that has just been added, and
// take it a moment later: auth-key of an NTP server does not know a new key for 2 s
// (7.24.8, 7.25.3, 7.26rc4). Terraform adds one right after the other.
var (
	referenceWait  = 10 * time.Second
	referencePause = 500 * time.Millisecond
)

var reUnknownValue = regexp.MustCompile(`input does not match any value of (\S+)`)

// whenKnown runs a command again while RouterOS does not know a value, if the probe has
// just added items that the menu needs.
func (p *prober) whenKnown(ctx context.Context, run func() ([]map[string]string, map[string]string, error)) ([]map[string]string, map[string]string, error) {
	for {
		rows, done, err := run()
		if !routerSays(reUnknownValue, err) || !time.Now().Before(p.settled) || !pause(ctx) {
			return rows, done, err
		}
	}
}

// pause tells whether to go on after it.
func pause(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(referencePause):
		return true
	}
}

// late finds the arguments that do not take the value of a new item at once. For each
// argument that names an item of the setup it adds that one again, and right after it an
// item with the argument. added has the items of the probe, those of the setup first.
func (p *prober) late(ctx context.Context, path string, dump syntaxDump, setup ownSetup, args map[string]string, added *[]string) map[string]string {
	out := map[string]string{}
	drop := func(i int) bool {
		menu, id, _ := strings.Cut((*added)[i], " ")
		failed := len(p.failedRestores)
		p.remove(context.WithoutCancel(ctx), menu, id)
		if len(p.failedRestores) > failed {
			return false
		}
		*added = slices.Delete(*added, i, i+1)
		return true
	}
	for _, arg := range dump.args(path) {
		a, _ := dump.get(path, arg)
		values := p.sampleValues(path, arg, a)
		if v := setup.Set[arg]; v != "" {
			values = []string{v}
		}
		value := ""
		need := slices.IndexFunc(setup.Needs, func(it setupItem) bool {
			for _, k := range slices.Sorted(maps.Keys(it.Set)) {
				if v := it.Set[k]; value == "" && it.Menu != path && !slices.Contains([]string{"yes", "no", ""}, v) && slices.Contains(values, v) {
					value = v
				}
			}
			return value != ""
		})
		if need < 0 || ctx.Err() != nil || slices.ContainsFunc(setup.Needs[need+1:], func(it setupItem) bool {
			return slices.Contains(slices.Collect(maps.Values(it.Set)), value) // it stands on this one
		}) {
			continue
		}
		it := setup.Needs[need]
		for len(*added) > len(setup.Needs) { // the items of the menu, which can name it
			if !drop(len(*added) - 1) {
				return out
			}
		}
		if !drop(need) {
			return out
		}
		id, err := p.addItem(withSetup(ctx), probeItem{it.Menu, it.Set})
		if err != nil {
			return out
		}
		*added = slices.Insert(*added, need, it.Menu+" "+id)
		with := maps.Clone(args)
		with[arg] = value
		refused := false
		for end := time.Now().Add(referenceWait); ; {
			_, done, err := p.r.run(ctx, sentence(path+"/add", with)...)
			if err == nil {
				if *added = append(*added, path+" "+done["ret"]); refused {
					out[arg] = it.Menu
				}
				break
			}
			m := reUnknownValue.FindStringSubmatch(err.Error())
			if m == nil || m[1] != arg || !time.Now().Before(end) || !pause(ctx) {
				break
			}
			refused = true
		}
	}
	return out
}

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// What the list probe sets up around a menu it cannot change as it does the
// others: settings a real router reads only at boot (RouterBOARD), which a
// power cut during the probe would keep, and LEDs, which the probe borrows
// from the router's own items.

// guardUndo puts back what a guard changed. spoilt says that the probe's
// verdicts of the menu cannot be kept (the dead-man's switch wrote the
// settings back while the probe was on them).
type guardUndo func(ctx context.Context) (spoilt bool, err error)

// pathGuard prepares a menu before the probe changes it; one that fails
// leaves the menu unprobed. A nil undo: nothing to put back.
type pathGuard func(p *prober, ctx context.Context, dump syntaxDump) (guardUndo, error)

var pathGuards = map[string]pathGuard{
	"/system/routerboard/settings": (*prober).deadManSwitch,
	"/system/leds":                 (*prober).freeLEDs,
}

// onlyArgs: of these menus the probe writes these arguments, never another.
// A RouterBOARD setting is read at boot, and boot-device or
// protected-routerboot left changed could keep the router from reaching
// RouterOS, where the dead-man's switch runs; these three pick only the
// netboot protocol and server and a CPU clock among the board's own.
var onlyArgs = map[string]map[string]bool{
	"/system/routerboard/settings": {"boot-protocol": true, "cpu-frequency": true, "preboot-etherboot-server": true},
}

const deadManName = "t012-deadman"

// deadManWait is how long after the probe starts on the RouterBOARD settings
// the timer of the dead-man's switch writes them back, should the probe not
// have put them back and removed the switch by then (it takes seconds).
var deadManWait = 10 * time.Minute

// reDeadManValue: a value the switch's script writes back as it is, in
// quotes, with nothing to escape.
var reDeadManValue = regexp.MustCompile(`^[A-Za-z0-9.:_-]*$`)

// deadManSwitch adds two scheduler items that write the RouterBOARD
// settings read now back and remove themselves: one at startup (a power cut
// during the probe), one deadManWait from now (the probe stopped before it
// put them back). undo removes both once the settings read back as before;
// otherwise they stay and do it. The probe never reboots the router.
func (p *prober) deadManSwitch(ctx context.Context, _ syntaxDump) (guardUndo, error) {
	const path = "/system/routerboard/settings"
	left, err := p.deadManItems(ctx)
	if err != nil {
		return nil, err
	}
	if len(left) > 0 {
		return nil, fmt.Errorf("the scheduler has %s of an earlier probe, which holds the settings to put "+
			"back: see to it by hand", strings.Join(slices.Sorted(maps.Keys(left)), ", "))
	}
	rows, _, err := p.r.run(ctx, path+"/print")
	if err != nil || len(rows) != 1 {
		return nil, fmt.Errorf("%s not read (%v)", path, err)
	}
	before := map[string]string{}
	var set []string
	for _, arg := range slices.Sorted(maps.Keys(onlyArgs[path])) {
		v, ok := rows[0][arg]
		if !ok {
			continue // not on this board
		}
		if !reDeadManValue.MatchString(v) {
			return nil, fmt.Errorf("%s=%q: not a value the dead-man's switch can write back", arg, v)
		}
		before[arg] = v
		set = append(set, fmt.Sprintf("%s=%q", arg, v))
	}
	if len(before) == 0 {
		return nil, fmt.Errorf("%s shows none of %s", path, strings.Join(slices.Sorted(maps.Keys(onlyArgs[path])), ", "))
	}
	clock, _, err := p.r.run(ctx, "/system/clock/print")
	if err != nil || len(clock) != 1 {
		return nil, fmt.Errorf("the router's clock not read (%v)", err)
	}
	now, err := time.Parse("2006-01-02 15:04:05", clock[0]["date"]+" "+clock[0]["time"])
	if err != nil {
		return nil, fmt.Errorf("the router's clock: %w", err)
	}
	at := now.Add(deadManWait)
	script := "/system routerboard settings set " + strings.Join(set, " ") +
		"; /system scheduler remove [find name~\"^" + deadManName + "-\"]"
	if _, _, err := p.r.run(ctx, "/system/scheduler/add", "=name="+deadManName+"-boot", "=start-time=startup",
		"=on-event="+script); err != nil {
		return nil, fmt.Errorf("dead-man's switch at startup: %w", err)
	}
	if _, _, err := p.r.run(ctx, "/system/scheduler/add", "=name="+deadManName+"-timer",
		"=start-date="+at.Format("2006-01-02"), "=start-time="+at.Format("15:04:05"), "=interval=1m",
		"=on-event="+script); err != nil {
		p.removeDeadMan(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("dead-man's switch on a timer: %w", err)
	}
	if got, err := p.deadManItems(ctx); err != nil || len(got) != 2 {
		p.removeDeadMan(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("dead-man's switch not read back (%v)", err)
	}
	return func(ctx context.Context) (bool, error) {
		items, err := p.deadManItems(ctx)
		if err != nil {
			return true, fmt.Errorf("dead-man's switch not read (%v): it writes the RouterBOARD settings back "+
				"by %s and at the next boot, and removes itself", err, at.Format("15:04"))
		}
		// Both gone: the timer fired while the probe was on the settings.
		spoilt := len(items) < 2
		rows, _, err := p.r.run(ctx, path+"/print")
		if err != nil || len(rows) != 1 {
			return spoilt, fmt.Errorf("%s not read back (%v): the dead-man's switch %s-* stays", path, err, deadManName)
		}
		for _, arg := range slices.Sorted(maps.Keys(before)) {
			if got := rows[0][arg]; got != before[arg] {
				return spoilt, fmt.Errorf("%s %s is %q, not %q again: the dead-man's switch %s-* stays, writes "+
					"it back by %s and at the next boot, and removes itself", path, arg, got, before[arg],
					deadManName, at.Format("15:04"))
			}
		}
		if err := p.removeDeadMan(ctx); err != nil {
			return spoilt, fmt.Errorf("RouterBOARD settings back, but %v: remove %s-* from the scheduler by hand",
				err, deadManName)
		}
		return spoilt, nil
	}, nil
}

// deadManItems maps the scheduler items of the dead-man's switch, by name,
// to their ids.
func (p *prober) deadManItems(ctx context.Context) (map[string]string, error) {
	rows, _, err := p.r.run(ctx, "/system/scheduler/print")
	if err != nil {
		return nil, fmt.Errorf("the scheduler not read (%v)", err)
	}
	out := map[string]string{}
	for _, it := range rows {
		if strings.HasPrefix(it["name"], deadManName+"-") {
			out[it["name"]] = it[".id"]
		}
	}
	return out, nil
}

// removeDeadMan removes the dead-man's switch and checks that it is gone.
func (p *prober) removeDeadMan(ctx context.Context) error {
	items, err := p.deadManItems(ctx)
	if err != nil {
		return err
	}
	for _, id := range items {
		if _, _, err := p.r.run(ctx, "/system/scheduler/remove", "=numbers="+id); err != nil {
			return fmt.Errorf("dead-man's switch not removed (%v)", err)
		}
	}
	if left, err := p.deadManItems(ctx); err != nil || len(left) > 0 {
		return fmt.Errorf("dead-man's switch still there (%v)", err)
	}
	return nil
}

var reLED = regexp.MustCompile(`^led\d+$`)

// freeLEDs frees two LEDs of a real router for the probe of /system/leds.
// The probe's own item needs an LED that no enabled item has ("One led
// can't have multiple assigments!"), two for a list. An LED no item has
// comes first; else the probe disables the items of one (ledN before
// another, the last first), and enables them again after: the items keep
// their ids and default. A router without LEDs (CHR) is probed as it is.
func (p *prober) freeLEDs(ctx context.Context, dump syntaxDump) (guardUndo, error) {
	a, ok := dump.get("/system/leds", "leds")
	if !ok || len(a.Completion["none"]) < 2 {
		return nil, nil
	}
	rows, _, err := p.r.run(ctx, "/system/leds/print")
	if err != nil {
		return nil, fmt.Errorf("/system/leds not read (%v)", err)
	}
	owners := map[string][]string{}
	for _, it := range rows {
		if it["disabled"] == "true" {
			continue
		}
		for _, l := range strings.Split(it["leds"], ",") {
			owners[l] = append(owners[l], it[".id"])
		}
	}
	leds := slices.Clone(a.Completion["none"])
	slices.Reverse(leds)
	slices.SortStableFunc(leds, func(x, y string) int {
		rank := func(l string) int {
			r := 2 * len(owners[l])
			if !reLED.MatchString(l) {
				r++
			}
			return r
		}
		return rank(x) - rank(y)
	})
	picked := slices.Clone(leds[:2])
	slices.Sort(picked)
	var disabled []string
	for _, l := range picked {
		for _, id := range owners[l] {
			if !slices.Contains(disabled, id) {
				disabled = append(disabled, id)
			}
		}
	}
	enable := func(ctx context.Context) error {
		if len(disabled) == 0 {
			return nil
		}
		if _, _, err := p.r.run(ctx, "/system/leds/enable", "=numbers="+strings.Join(disabled, ",")); err != nil {
			return fmt.Errorf("LED items %s not enabled again (%v): enable them by hand", strings.Join(disabled, ","), err)
		}
		rows, _, err := p.r.run(ctx, "/system/leds/print")
		if err != nil {
			return fmt.Errorf("LED items %s not read back (%v)", strings.Join(disabled, ","), err)
		}
		for _, it := range rows {
			if slices.Contains(disabled, it[".id"]) && it["disabled"] == "true" {
				return fmt.Errorf("LED item %s still disabled: enable it by hand", it[".id"])
			}
		}
		return nil
	}
	if len(disabled) > 0 {
		if _, _, err := p.r.run(ctx, "/system/leds/disable", "=numbers="+strings.Join(disabled, ",")); err != nil {
			return nil, errors.Join(fmt.Errorf("LED items %s not disabled (%v)", strings.Join(disabled, ","), err),
				enable(context.WithoutCancel(ctx)))
		}
	}
	samples := p.samples
	line := sampleLine{path: "/system/leds", arg: "leds", values: picked, source: "freed by the probe"}
	p.samples = append([]sampleLine{line}, samples...)
	return func(ctx context.Context) (bool, error) {
		p.samples = samples
		return false, enable(ctx)
	}, nil
}

var poePort = flag.String("poe-port", "", "With -list-probe -hardware: the PoE-out port (ether1) to probe "+
	"power-cycle-ping-address on, with power-cycle-ping-enabled=no, so that the port is never power-cycled; "+
	"without it the probe leaves PoE alone")

// argItem returns an existing item to probe an argument on, not the menu's
// target, and the arguments to set first (nil: those of samples.txt). The
// probe changes it and puts it back, as the target.
type argItem func(p *prober, ctx context.Context) (*probeTarget, [][2]string, error)

var argItems = map[string]argItem{
	"/interface/ethernet power-cycle-ping-address": (*prober).poeTarget,
	"/interface/wireless secondary-frequency":      (*prober).radio5GHz,
}

// poeTarget is the port of -poe-port, which must be a PoE-out port that does
// not ping now. power-cycle-ping-enabled=no is set first whatever
// samples.txt says: with it off, the address is only stored.
func (p *prober) poeTarget(ctx context.Context) (*probeTarget, [][2]string, error) {
	if *poePort == "" {
		return nil, nil, errors.New("no -poe-port")
	}
	poe, _, err := p.r.run(ctx, "/interface/ethernet/poe/print", "?name="+*poePort)
	if err != nil || len(poe) != 1 {
		return nil, nil, fmt.Errorf("-poe-port %s: not a PoE-out port (%v)", *poePort, err)
	}
	if poe[0]["power-cycle-ping-enabled"] != "false" {
		return nil, nil, fmt.Errorf("-poe-port %s pings to power-cycle now: left alone", *poePort)
	}
	t, err := p.named(ctx, "/interface/ethernet", *poePort)
	return t, [][2]string{{"power-cycle-ping-enabled", "no"}}, err
}

// radio5GHz is the radio (wlan2 of a hAP ac3) whose band is 5 GHz: a second
// frequency is one of 80+80 MHz, which only a 5 GHz radio has.
func (p *prober) radio5GHz(ctx context.Context) (*probeTarget, [][2]string, error) {
	rows, _, err := p.r.run(ctx, "/interface/wireless/print")
	if err != nil {
		return nil, nil, err
	}
	for _, it := range rows {
		if it["default-name"] != "" && strings.HasPrefix(it["band"], "5ghz") {
			t, err := p.named(ctx, "/interface/wireless", it["name"])
			return t, nil, err
		}
	}
	return nil, nil, errors.New("no 5 GHz radio")
}

// named is the item of a menu with this name, as a target.
func (p *prober) named(ctx context.Context, path, name string) (*probeTarget, error) {
	rows, _, err := p.r.run(ctx, path+"/print", "?name="+name)
	if err != nil || len(rows) != 1 {
		return nil, fmt.Errorf("%s %s not found (%v)", path, name, err)
	}
	t := &probeTarget{path: path, id: rows[0][".id"], values: rows[0]}
	t.json = p.jsonItem(ctx, t)
	return t, nil
}

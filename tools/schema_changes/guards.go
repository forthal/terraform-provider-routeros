package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// What the list probe sets up around a menu it cannot change as it does the
// others: settings a real router reads only at boot (RouterBOARD), which it
// checks are back at the end, and LEDs, which it borrows from the router's
// own items.

// guardUndo puts back or checks what a guard changed.
type guardUndo func(ctx context.Context) error

// pathGuard prepares a menu before the probe changes it; one that fails
// leaves the menu unprobed. A nil undo: nothing to put back.
type pathGuard func(p *prober, ctx context.Context, dump syntaxDump) (guardUndo, error)

var pathGuards = map[string]pathGuard{
	"/system/routerboard/settings": (*prober).bootSettings,
	"/system/leds":                 (*prober).freeLEDs,
}

// onlyArgs: of these menus the probe writes these arguments, never another.
// A RouterBOARD setting is read at boot, and boot-device or
// protected-routerboot left changed could keep the router from reaching
// RouterOS; these three pick only the netboot protocol and server and a CPU
// clock among the board's own (the completion of its syntax dump).
var onlyArgs = map[string]map[string]bool{
	"/system/routerboard/settings": {"boot-protocol": true, "cpu-frequency": true, "preboot-etherboot-server": true},
}

// bootSettings reads the RouterBOARD settings the probe writes before it
// probes them, and logs them with the command that writes them back. Each
// value the probe writes it puts back right after, as for every argument;
// undo reads all of them again at the end and fails, with that command, if
// one differs. No scheduler or script goes on the router, and it never
// reboots: a setting read at boot stays as it is until the next one.
func (p *prober) bootSettings(ctx context.Context, _ syntaxDump) (guardUndo, error) {
	const path = "/system/routerboard/settings"
	read := func(ctx context.Context) (map[string]string, error) {
		rows, _, err := p.r.run(ctx, path+"/print")
		if err != nil || len(rows) != 1 {
			return nil, fmt.Errorf("%s not read (%v)", path, err)
		}
		return rows[0], nil
	}
	now, err := read(ctx)
	if err != nil {
		return nil, err
	}
	before := map[string]string{}
	if p.leaveAlone == nil {
		p.leaveAlone = map[string]string{}
	}
	var hidden []string
	for arg := range onlyArgs[path] {
		if v, ok := now[arg]; ok {
			before[arg] = v
		} else {
			// Its old value is unknown: it could not be put back or checked.
			hidden = append(hidden, path+" "+arg)
			p.leaveAlone[path+" "+arg] = "not shown when read before the probe, so its value could not be put back"
		}
	}
	if len(before) == 0 {
		return nil, fmt.Errorf("%s shows none of %s", path, strings.Join(slices.Sorted(maps.Keys(onlyArgs[path])), ", "))
	}
	restore := restoreCommand(path, "", before)
	log.Printf("RouterBOARD settings before the probe; to write them back by hand: %s", restore)
	return func(ctx context.Context) error {
		for _, k := range hidden {
			delete(p.leaveAlone, k)
		}
		after, err := read(ctx)
		if err != nil {
			return fmt.Errorf("%v: check them and write them back by hand: %s", err, restore)
		}
		var differ []string
		for _, arg := range slices.Sorted(maps.Keys(before)) {
			if after[arg] != before[arg] {
				differ = append(differ, fmt.Sprintf("%s is %q, was %q", arg, after[arg], before[arg]))
			}
		}
		if len(differ) > 0 {
			return fmt.Errorf("RouterBOARD settings not as before the probe (%s): write them back by hand "+
				"before the router reboots: %s", strings.Join(differ, ", "), restore)
		}
		log.Printf("RouterBOARD settings as before the probe")
		return nil
	}, nil
}

// restoreCommand is the console command that writes the values back, on
// the item with this id ("" for a menu without items).
func restoreCommand(path, id string, values map[string]string) string {
	cmd := strings.ReplaceAll(path, "/", " ")[1:] + " set"
	if id != "" {
		cmd += " " + id
	}
	for _, arg := range slices.Sorted(maps.Keys(values)) {
		v := values[arg]
		if v != "" && reSecretArg.MatchString(arg) { // The report is in a public log.
			v = "<the old value, a secret>"
		}
		cmd += fmt.Sprintf(" %s=%q", arg, v)
	}
	return "/" + cmd
}

// unsetCommand is the console command that unsets an argument.
func unsetCommand(path, id, arg string) string {
	cmd := "/" + strings.ReplaceAll(path, "/", " ")[1:] + " unset"
	if id != "" {
		cmd += " " + id
	}
	return cmd + " value-name=" + arg
}

// clearCommand is the same for a menu without the command unset.
func clearCommand(path, id, arg string) string {
	cmd := "/" + strings.ReplaceAll(path, "/", " ")[1:] + " set"
	if id != "" {
		cmd += " " + id
	}
	return cmd + " !" + arg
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
	enableCmd := "/system leds enable numbers=" + strings.Join(disabled, ",")
	enable := func(ctx context.Context) error {
		if len(disabled) == 0 {
			return nil
		}
		if _, _, err := p.r.run(ctx, "/system/leds/enable", "=numbers="+strings.Join(disabled, ",")); err != nil {
			return fmt.Errorf("LED items %s not enabled again (%v): %s", strings.Join(disabled, ","), err, enableCmd)
		}
		rows, _, err := p.r.run(ctx, "/system/leds/print")
		if err != nil {
			return fmt.Errorf("LED items %s not read back (%v): %s", strings.Join(disabled, ","), err, enableCmd)
		}
		enabled := map[string]bool{}
		for _, it := range rows {
			enabled[it[".id"]] = it["disabled"] == "false"
		}
		for _, id := range disabled {
			if !enabled[id] {
				return fmt.Errorf("LED item %s not back enabled: %s", id, enableCmd)
			}
		}
		return nil
	}
	if len(disabled) > 0 {
		log.Printf("LED items %s disabled for the probe; to enable them by hand: %s", strings.Join(disabled, ","), enableCmd)
		if _, _, err := p.r.run(ctx, "/system/leds/disable", "=numbers="+strings.Join(disabled, ",")); err != nil {
			return nil, errors.Join(fmt.Errorf("LED items %s not disabled (%v)", strings.Join(disabled, ","), err),
				enable(context.WithoutCancel(ctx)))
		}
	}
	samples := p.samples
	line := sampleLine{path: "/system/leds", arg: "leds", values: picked, source: "freed by the probe"}
	p.samples = append([]sampleLine{line}, samples...)
	return func(ctx context.Context) error {
		p.samples = samples
		return enable(ctx)
	}, nil
}

var poePort = flag.String("poe-port", "", "With -list-probe -hardware: the PoE-out port (ether1) to probe "+
	"power-cycle-ping-address on, with power-cycle-ping-enabled=no, so that the port is never power-cycled; "+
	"without it the probe leaves PoE alone")

// argItem returns an existing item to probe an argument on, not the menu's
// target, the arguments to set first (nil: those of samples.txt), and a
// check run after the probe (nil: none). The probe changes the item and puts
// it back, as the target.
type argItem func(p *prober, ctx context.Context) (*probeTarget, [][2]string, guardUndo, error)

var argItems = map[string]argItem{
	"/interface/ethernet power-cycle-ping-address": (*prober).poeTarget,
	"/interface/wireless secondary-frequency":      (*prober).radio5GHz,
}

// poeTarget is the port of -poe-port, which must be a PoE-out port that does
// not ping now. power-cycle-ping-enabled=no is set first whatever
// samples.txt says: with it off, the address is only stored. Its PoE
// settings are logged first with the console command that writes them back,
// and read again after the probe: one that differs fails with that command.
func (p *prober) poeTarget(ctx context.Context) (*probeTarget, [][2]string, guardUndo, error) {
	if *poePort == "" {
		return nil, nil, nil, errors.New("no -poe-port")
	}
	const poePath = "/interface/ethernet/poe"
	poe, _, err := p.r.run(ctx, poePath+"/print", "?name="+*poePort)
	if err != nil || len(poe) != 1 {
		return nil, nil, nil, fmt.Errorf("-poe-port %s: not a PoE-out port (%v)", *poePort, err)
	}
	if poe[0]["power-cycle-ping-enabled"] != "false" {
		return nil, nil, nil, fmt.Errorf("-poe-port %s pings to power-cycle now: left alone", *poePort)
	}
	t, err := p.named(ctx, "/interface/ethernet", *poePort)
	if err != nil {
		return nil, nil, nil, err
	}
	id, before, set, unset := poe[0][".id"], poeSettings(poe[0]), map[string]string{}, []string{}
	for k, v := range before {
		if v == "" {
			unset = append(unset, unsetCommand(poePath, id, k))
		} else {
			set[k] = v
		}
	}
	slices.Sort(unset)
	byHand := strings.Join(append([]string{restoreCommand(poePath, id, set)}, unset...), "; ")
	log.Printf("PoE of %s before the probe; to write it back by hand: %s", *poePort, byHand)
	check := func(ctx context.Context) error {
		rows, _, err := p.r.run(ctx, poePath+"/print", "?name="+*poePort)
		if err != nil || len(rows) != 1 {
			return fmt.Errorf("PoE of %s not read after the probe (%v); to write it back by hand: %s", *poePort, err, byHand)
		}
		var diff []string
		after := poeSettings(rows[0])
		keys := maps.Clone(before)
		maps.Copy(keys, after) // a setting shown only after the probe counts too
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			if after[k] != before[k] {
				diff = append(diff, fmt.Sprintf("%s %q, was %q", k, after[k], before[k]))
			}
		}
		if len(diff) > 0 {
			return fmt.Errorf("PoE of %s not back after the probe (%s); by hand: %s", *poePort, strings.Join(diff, ", "), byHand)
		}
		return nil
	}
	return t, [][2]string{{"power-cycle-ping-enabled", "no"}}, check, nil
}

// poeSettings are the PoE and power-cycle settings of a row of
// /interface/ethernet/poe.
func poeSettings(row map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range row {
		if strings.HasPrefix(k, "poe-") || strings.HasPrefix(k, "power-cycle-") {
			out[k] = v
		}
	}
	return out
}

// radio5GHz is the radio (wlan2 of a hAP ac3) whose band is 5 GHz: a second
// frequency is one of 80+80 MHz, which only a 5 GHz radio has.
func (p *prober) radio5GHz(ctx context.Context) (*probeTarget, [][2]string, guardUndo, error) {
	rows, _, err := p.r.run(ctx, "/interface/wireless/print")
	if err != nil {
		return nil, nil, nil, err
	}
	for _, it := range rows {
		if it["default-name"] != "" && strings.HasPrefix(it["band"], "5ghz") {
			t, err := p.named(ctx, "/interface/wireless", it["name"])
			return t, nil, nil, err
		}
	}
	return nil, nil, nil, errors.New("no 5 GHz radio")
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

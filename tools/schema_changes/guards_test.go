package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// fakeRB is a router with RouterBOARD settings, a scheduler and a clock.
type fakeRB struct {
	settings map[string]string
	sched    []map[string]string
	next     int
}

func (f *fakeRB) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	args, _ := sentenceArgs(sentence)
	switch sentence[0] {
	case "/system/routerboard/settings/print":
		return []map[string]string{maps.Clone(f.settings)}, nil, nil
	case "/system/clock/print":
		return []map[string]string{{"date": "2026-12-22", "time": "23:55:00"}}, nil, nil
	case "/system/scheduler/print":
		var out []map[string]string
		for _, it := range f.sched {
			out = append(out, maps.Clone(it))
		}
		return out, nil, nil
	case "/system/scheduler/add":
		f.next++
		it := maps.Clone(args)
		it[".id"] = fmt.Sprintf("*%d", f.next)
		f.sched = append(f.sched, it)
		return nil, map[string]string{"ret": it[".id"]}, nil
	case "/system/scheduler/remove":
		f.sched = slices.DeleteFunc(f.sched, func(it map[string]string) bool { return it[".id"] == args["numbers"] })
		return nil, nil, nil
	}
	return nil, nil, fmt.Errorf("fake: %v", sentence)
}

func TestDeadManSwitch(t *testing.T) {
	for _, mode := range []string{"back", "not-back", "fired", "left", "bad-value"} {
		t.Run(mode, func(t *testing.T) {
			f := &fakeRB{settings: map[string]string{"boot-protocol": "bootp", "cpu-frequency": "auto",
				"preboot-etherboot-server": "any", "boot-device": "nand-if-fail-then-ethernet"}}
			switch mode {
			case "left":
				f.sched = []map[string]string{{".id": "*9", "name": deadManName + "-boot"}}
			case "bad-value":
				f.settings["preboot-etherboot-server"] = `a"b`
			}
			p := &prober{r: f}
			undo, err := p.deadManSwitch(context.Background(), nil)
			if mode == "left" || mode == "bad-value" {
				if err == nil || undo != nil {
					t.Fatalf("set up: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(f.sched) != 2 {
				t.Fatalf("scheduler: %v", f.sched)
			}
			want := `/system routerboard settings set boot-protocol="bootp" cpu-frequency="auto" ` +
				`preboot-etherboot-server="any"; /system scheduler remove [find name~"^t012-deadman-"]`
			boot, timer := f.sched[0], f.sched[1]
			if boot["start-time"] != "startup" || boot["on-event"] != want || timer["on-event"] != want {
				t.Errorf("script: %v", f.sched)
			}
			if timer["start-date"] != "2026-12-23" || timer["start-time"] != "00:05:00" {
				t.Errorf("timer at %s %s, want 10 minutes after the router's clock", timer["start-date"], timer["start-time"])
			}
			switch mode {
			case "not-back":
				f.settings["cpu-frequency"] = "448MHz"
			case "fired":
				f.sched = nil // the timer ran its script
			}
			spoilt, err := undo(context.Background())
			switch mode {
			case "back":
				if spoilt || err != nil || len(f.sched) != 0 {
					t.Errorf("undo: spoilt %v, %v, scheduler %v", spoilt, err, f.sched)
				}
			case "not-back":
				if err == nil || !strings.Contains(err.Error(), "stays") || len(f.sched) != 2 {
					t.Errorf("undo: %v, scheduler %v", err, f.sched)
				}
			case "fired":
				if !spoilt || err != nil {
					t.Errorf("undo: spoilt %v, %v", spoilt, err)
				}
			}
		})
	}
}

// fakeLEDs is /system/leds of a hAP ax3: every LED has a default item.
type fakeLEDs struct{ items []map[string]string }

func (f *fakeLEDs) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	args, _ := sentenceArgs(sentence)
	switch sentence[0] {
	case "/system/leds/print":
		var out []map[string]string
		for _, it := range f.items {
			out = append(out, maps.Clone(it))
		}
		return out, nil, nil
	case "/system/leds/disable", "/system/leds/enable":
		for _, id := range strings.Split(args["numbers"], ",") {
			for _, it := range f.items {
				if it[".id"] == id {
					it["disabled"] = fmt.Sprint(sentence[0] == "/system/leds/disable")
				}
			}
		}
		return nil, nil, nil
	}
	return nil, nil, fmt.Errorf("fake: %v", sentence)
}

func TestFreeLEDs(t *testing.T) {
	dump := syntaxDump{"/system/leds leds": {Cmd: "set", Completion: map[string][]string{
		"none": {"led1", "led2", "led3", "led4", "led5", "poe-led"}}}}
	items := func(skip string) []map[string]string {
		out := []map[string]string{{".id": "*1", "leds": "poe-led", "disabled": "false", "default": "true"}}
		for i := 1; i <= 5; i++ {
			if l := fmt.Sprintf("led%d", i); l != skip {
				out = append(out, map[string]string{".id": fmt.Sprintf("*%d", i+1), "leds": l, "disabled": "false", "default": "true"})
			}
		}
		return out
	}
	for _, c := range []struct {
		name, skip string
		disabled   []string
	}{
		{"all taken", "", []string{"*5", "*6"}},
		{"led5 free", "led5", []string{"*5"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeLEDs{items: items(c.skip)}
			before := []sampleLine{{path: "/x", arg: "y"}}
			p := &prober{r: f, samples: before}
			undo, err := p.freeLEDs(context.Background(), dump)
			if err != nil || undo == nil {
				t.Fatal(err)
			}
			var got []string
			for _, it := range f.items {
				if it["disabled"] == "true" {
					got = append(got, it[".id"])
				}
			}
			if !slices.Equal(got, c.disabled) {
				t.Errorf("disabled %v, want %v", got, c.disabled)
			}
			if s := p.sampleValues("/system/leds", "leds", argSyntax{}); !slices.Equal(s, []string{"led4", "led5"}) {
				t.Errorf("samples %v", s)
			}
			if spoilt, err := undo(context.Background()); spoilt || err != nil {
				t.Fatal(spoilt, err)
			}
			for _, it := range f.items {
				if it["disabled"] != "false" {
					t.Errorf("%s left disabled", it[".id"])
				}
			}
			if len(p.samples) != 1 {
				t.Errorf("samples not put back: %v", p.samples)
			}
		})
	}
	// No LEDs (CHR): nothing to free.
	p := &prober{r: &fakeLEDs{}}
	if undo, err := p.freeLEDs(context.Background(), syntaxDump{"/system/leds leds": {Cmd: "set"}}); undo != nil || err != nil {
		t.Errorf("CHR: %v", err)
	}
}

func TestPoeTarget(t *testing.T) {
	defer func(s string) { *poePort = s }(*poePort)
	ping := "false"
	r := routerFunc(func(sentence ...string) ([]map[string]string, map[string]string, error) {
		switch sentence[0] {
		case "/interface/ethernet/poe/print":
			if sentence[1] != "?name=ether1" {
				return nil, nil, nil
			}
			return []map[string]string{{".id": "*4", "name": "ether1", "power-cycle-ping-enabled": ping}}, nil, nil
		case "/interface/ethernet/print":
			return []map[string]string{{".id": "*1", "name": "ether1"}}, nil, nil
		}
		return nil, nil, fmt.Errorf("fake: %v", sentence)
	})
	p := &prober{r: r}
	*poePort = ""
	if _, _, err := p.poeTarget(context.Background()); err == nil {
		t.Error("probed without -poe-port")
	}
	*poePort = "ether2"
	if _, _, err := p.poeTarget(context.Background()); err == nil {
		t.Error("probed on a port without PoE")
	}
	*poePort = "ether1"
	tg, with, err := p.poeTarget(context.Background())
	if err != nil || tg.id != "*1" || !slices.Equal(with, [][2]string{{"power-cycle-ping-enabled", "no"}}) {
		t.Errorf("target %v, with %v, %v", tg, with, err)
	}
	ping = "true"
	if _, _, err := p.poeTarget(context.Background()); err == nil {
		t.Error("probed a port that pings")
	}
}

func TestSameShape(t *testing.T) {
	n := func(sym, text string) []syntaxNode {
		return []syntaxNode{{0, "d", sym, ""}, {1, "d", "", text}, {1, "d", "", "0..4294967295    (integer number)"}}
	}
	if !sameShape(argSyntax{Cmd: "set", Syntax: n("NrBand", "")}, argSyntax{Cmd: "set", Syntax: n("Band", "")}) {
		t.Error("nr-band and band of a CHR differ")
	}
	if sameShape(argSyntax{Cmd: "set", Syntax: n("NrBand", "")}, argSyntax{Cmd: "set", Syntax: n("Band", "1 | 2 | 3")}) {
		t.Error("another text taken for the same shape")
	}
}

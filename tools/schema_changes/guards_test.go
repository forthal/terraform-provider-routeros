package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// fakeRB is a router with RouterBOARD settings: any other command fails,
// so a scheduler item or a script would fail the guard.
type fakeRB struct{ settings map[string]string }

func (f *fakeRB) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	if sentence[0] == "/system/routerboard/settings/print" {
		return []map[string]string{maps.Clone(f.settings)}, nil, nil
	}
	return nil, nil, fmt.Errorf("fake: %v", sentence)
}

func TestBootSettings(t *testing.T) {
	restore := `system routerboard settings set boot-protocol="bootp" cpu-frequency="auto" preboot-etherboot-server="any"`
	for _, mode := range []string{"back", "not-back", "none"} {
		t.Run(mode, func(t *testing.T) {
			f := &fakeRB{settings: map[string]string{"boot-protocol": "bootp", "cpu-frequency": "auto",
				"preboot-etherboot-server": "any", "boot-device": "nand-if-fail-then-ethernet"}}
			if mode == "none" {
				f.settings = map[string]string{} // a CHR
			}
			p := &prober{r: f}
			undo, err := p.bootSettings(context.Background(), nil)
			if mode == "none" {
				if err == nil || undo != nil {
					t.Fatalf("probed a router without the settings: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode == "not-back" {
				f.settings["cpu-frequency"] = "1056MHz"
			}
			err = undo(context.Background())
			switch {
			case mode == "back" && err != nil:
				t.Errorf("undo: %v", err)
			case mode == "not-back" && (err == nil || !strings.Contains(err.Error(), restore) ||
				!strings.Contains(err.Error(), `cpu-frequency is "1056MHz", was "auto"`)):
				t.Errorf("undo: %v, want the values and %s", err, restore)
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
			if err := undo(context.Background()); err != nil {
				t.Fatal(err)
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

func TestLoadManualVerdicts(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) string {
		f := dir + "/m.txt"
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	got, err := loadManualVerdicts(write("# c\n/a x list # manual: https://manual.mikrotik.com/docs/a/#b (a): x multi\n"))
	if err != nil || got["/a x"].Obs != obsList || !strings.HasPrefix(got["/a x"].Reason, "manual: ") {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{
		"/a x list # https://manual.mikrotik.com/docs/a/\n",         // no manual: marker
		"/a x list # manual: https://example.com/a\n",               // not the manual
		"/a x both # manual: https://manual.mikrotik.com/docs/a/\n", // not list or single
		"/a x list\n", // no source
		"/a x list # manual: https://manual.mikrotik.com/docs/a/\n/a x single # manual: https://manual.mikrotik.com/docs/a/\n",
	} {
		if _, err := loadManualVerdicts(write(bad)); err == nil {
			t.Errorf("taken: %q", bad)
		}
	}
}

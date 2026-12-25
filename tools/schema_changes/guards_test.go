package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	api "github.com/go-routeros/routeros/v3"
	"github.com/go-routeros/routeros/v3/proto"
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
	restore := `/system routerboard settings set boot-protocol="bootp" cpu-frequency="auto" preboot-etherboot-server="any"`
	for _, mode := range []string{"back", "not-back", "none", "hidden"} {
		t.Run(mode, func(t *testing.T) {
			f := &fakeRB{settings: map[string]string{"boot-protocol": "bootp", "cpu-frequency": "auto",
				"preboot-etherboot-server": "any", "boot-device": "nand-if-fail-then-ethernet"}}
			switch mode {
			case "none":
				f.settings = map[string]string{} // a CHR
			case "hidden":
				delete(f.settings, "cpu-frequency") // not shown: its old value is unknown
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
			if left := p.leaveAlone["/system/routerboard/settings cpu-frequency"]; (left != "") != (mode == "hidden") {
				t.Errorf("cpu-frequency left alone: %q", left)
			}
			err = undo(context.Background())
			if len(p.leaveAlone) != 0 {
				t.Errorf("left alone after the menu: %v", p.leaveAlone)
			}
			switch {
			case (mode == "back" || mode == "hidden") && err != nil:
				t.Errorf("undo: %v", err)
			case mode == "not-back" && (err == nil || !strings.Contains(err.Error(), restore) ||
				!strings.Contains(err.Error(), `cpu-frequency is "1056MHz", was "auto"`)):
				t.Errorf("undo: %v, want the values and %s", err, restore)
			}
		})
	}
}

// fakeLEDs is /system/leds of a hAP ax3: every LED has a default item.
type fakeLEDs struct {
	items []map[string]string
	lose  string // an item gone after the probe
}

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
		if sentence[0] == "/system/leds/enable" && f.lose != "" {
			f.items = slices.DeleteFunc(f.items, func(it map[string]string) bool { return it[".id"] == f.lose })
		}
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
	// An item gone after the probe is not "enabled again".
	f := &fakeLEDs{items: items(""), lose: "*6"}
	p0 := &prober{r: f}
	undo, err := p0.freeLEDs(context.Background(), dump)
	if err != nil {
		t.Fatal(err)
	}
	if err := undo(context.Background()); err == nil || !strings.Contains(err.Error(), "/system leds enable numbers=*5,*6") {
		t.Errorf("a missing item passed: %v", err)
	}
	// No LEDs (CHR): nothing to free.
	p := &prober{r: &fakeLEDs{}}
	if undo, err := p.freeLEDs(context.Background(), syntaxDump{"/system/leds leds": {Cmd: "set"}}); undo != nil || err != nil {
		t.Errorf("CHR: %v", err)
	}
}

func TestPoeTarget(t *testing.T) {
	defer func(s string) { *poePort = s }(*poePort)
	ping, addr := "false", ""
	r := routerFunc(func(sentence ...string) ([]map[string]string, map[string]string, error) {
		switch sentence[0] {
		case "/interface/ethernet/poe/print":
			if sentence[1] != "?name=ether1" {
				return nil, nil, nil
			}
			row := map[string]string{".id": "*4", "name": "ether1", "poe-out": "auto-on",
				"power-cycle-ping-enabled": ping, "power-cycle-ping-address": addr}
			if addr == "absent" {
				delete(row, "power-cycle-ping-address")
			}
			return []map[string]string{row}, nil, nil
		case "/interface/ethernet/print":
			return []map[string]string{{".id": "*1", "name": "ether1"}}, nil, nil
		}
		return nil, nil, fmt.Errorf("fake: %v", sentence)
	})
	p := &prober{r: r}
	*poePort = ""
	if _, _, _, err := p.poeTarget(context.Background()); err == nil {
		t.Error("probed without -poe-port")
	}
	*poePort = "ether2"
	if _, _, _, err := p.poeTarget(context.Background()); err == nil {
		t.Error("probed on a port without PoE")
	}
	*poePort = "ether1"
	var logged strings.Builder
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	tg, with, check, err := p.poeTarget(context.Background())
	if err != nil || tg.id != "*1" || !slices.Equal(with, [][2]string{{"power-cycle-ping-enabled", "no"}}) || check == nil {
		t.Fatalf("target %v, with %v, %v", tg, with, err)
	}
	byHand := `/interface ethernet poe set *4 poe-out="auto-on" power-cycle-ping-enabled="false"; ` +
		`/interface ethernet poe unset *4 value-name=power-cycle-ping-address`
	if !strings.Contains(logged.String(), byHand) {
		t.Errorf("log without the restore command: %s", logged.String())
	}
	if err := check(context.Background()); err != nil {
		t.Errorf("all back, but: %v", err)
	}
	addr = "192.0.2.1"
	if err := check(context.Background()); err == nil || !strings.Contains(err.Error(), byHand) ||
		!strings.Contains(err.Error(), `power-cycle-ping-address "192.0.2.1", was ""`) {
		t.Errorf("an address left behind: %v", err)
	}
	// A setting the port did not show before (RouterOS shows an unset
	// address not at all) is noticed when it shows after.
	addr = "absent"
	if _, _, check, err = p.poeTarget(context.Background()); err != nil {
		t.Fatal(err)
	}
	addr = "192.0.2.1"
	if err := check(context.Background()); err == nil || !strings.Contains(err.Error(), `power-cycle-ping-address "192.0.2.1", was ""`) {
		t.Errorf("an address that shows only after the probe: %v", err)
	}
	addr, ping = "", "true"
	if _, _, _, err := p.poeTarget(context.Background()); err == nil {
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

// A guard's leaveAlone keeps probeMenu from writing the argument at all.
func TestProbeMenuLeaveAlone(t *testing.T) {
	f := &fakeRouter{values: map[string]string{"a": "old", "b": "old"}, behavior: map[string]string{}}
	p := &prober{r: f, leaveAlone: map[string]string{"/m a": "not shown"}}
	p.samples = []sampleLine{{path: "/m", arg: "a", values: []string{"s1", "s2"}}, {path: "/m", arg: "b", values: []string{"s1", "s2"}}}
	seen := map[string]argBehavior{}
	var unprobed []string
	p.probeMenu(context.Background(), "/m", syntaxDump{}, []probeCandidate{{arg: "a"}, {arg: "b"}}, seen, &unprobed)
	if b := seen["/m a"]; b.Obs != obsUnknown || !strings.Contains(b.Why, "not shown") {
		t.Errorf("a: %+v", b)
	}
	if seen["/m b"].Obs == obsUnknown {
		t.Errorf("b not probed: %+v", seen["/m b"])
	}
}

func TestLostConnection(t *testing.T) {
	trap := &api.DeviceError{Sentence: &proto.Sentence{Word: "!trap", Map: map[string]string{"message": "failure"}}}
	fatal := &api.DeviceError{Sentence: &proto.Sentence{Word: "!fatal"}}
	for _, c := range []struct {
		err  error
		lost bool
	}{
		{nil, false},
		{trap, false},
		{fmt.Errorf("set: %w", trap), false},
		{fatal, true},
		{io.EOF, true},
		{errors.New("write tcp: broken pipe"), true},
	} {
		if got := lostConnection(c.err); got != c.lost {
			t.Errorf("%v: lost %v, want %v", c.err, got, c.lost)
		}
	}
}

func TestCheckHardwareBoard(t *testing.T) {
	if err := checkHardwareBoard("hapax3", "hAP ax^3"); err != nil {
		t.Error(err)
	}
	if err := checkHardwareBoard("hapax3", "RBD53GR-5HacD2HnD"); err == nil {
		t.Error("the hAP ac3 taken for the hAP ax3")
	}
	if err := checkHardwareBoard("crs310", "CRS310-8G+2S+"); err == nil {
		t.Error("a name without a board taken")
	}
}

// The command by hand is in the log of a public run: it names a secret, and does not have it.
func TestRestoreCommandSecret(t *testing.T) {
	got := restoreCommand("/interface/wireguard", "*7", map[string]string{"mtu": "1400", "private-key": "hunter"})
	if want := `/interface wireguard set *7 mtu="1400" private-key="<the old value, a secret>"`; got != want {
		t.Error(got)
	}
	// A menu that the provider does not have: the name of the argument tells.
	if got := restoreCommand("/a/menu", "", map[string]string{"auth-password": "hunter"}); strings.Contains(got, "hunter") {
		t.Error(got)
	}
	// None is no secret, and whoever writes the command has to know it.
	if got := restoreCommand("/interface/wireguard", "*7", map[string]string{"private-key": ""}); got != `/interface wireguard set *7 private-key=""` {
		t.Error(got)
	}
	// The same in the report of a restore that failed.
	target := &probeTarget{path: "/interface/wireguard", id: "*7", values: map[string]string{"private-key": "hunter"}}
	if got := notPutBack(target, "private-key", errSecret); strings.Contains(got, "hunter") {
		t.Error(got)
	}
}

func TestRestoreCommand(t *testing.T) {
	if got := restoreCommand("/interface/ethernet", "*3", map[string]string{"mtu": "1500"}); got != `/interface ethernet set *3 mtu="1500"` {
		t.Error(got)
	}
	if got := unsetCommand("/interface/bridge", "*6", "admin-mac"); got != "/interface bridge unset *6 value-name=admin-mac" {
		t.Error(got)
	}
}

// A probe's verdict wins over a line of manual_verdicts.txt that says
// otherwise, and the line is reported as of no use.
func TestManualVerdictLosesToProbe(t *testing.T) {
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	manual := map[string]manualVerdict{"/interface/lte nr_band": {Obs: obsList, Reason: "manual: https://manual.mikrotik.com/x"}}
	lists := map[string]probeDump{"7.25.3-hapac3": {Args: map[string]argBehavior{
		"/interface/lte nr-band": {Obs: obsSingle, Values: []string{"1", "2"}}}}}
	var kinds []string
	for _, f := range checkTypes(dumps, lists, manual) {
		if f.Path == "/interface/lte" && f.Attr == "nr_band" {
			kinds = append(kinds, f.Kind)
		}
	}
	if !slices.Contains(kinds, "not-list") {
		t.Errorf("nr_band findings %v: the probe's single should make the set attribute not-list", kinds)
	}
	unused := unusedManual(lists, manual)
	if len(unused) != 1 || !strings.Contains(unused[0], "the router wins") {
		t.Errorf("unused %v", unused)
	}
	// Without the probe's verdict, the manual's list settles it: no finding.
	for _, f := range checkTypes(dumps, map[string]probeDump{}, manual) {
		if f.Path == "/interface/lte" && f.Attr == "nr_band" {
			t.Errorf("finding without a probe: %+v", f)
		}
	}
}

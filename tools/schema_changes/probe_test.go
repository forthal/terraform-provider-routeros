package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// fakeRouter is one item of a menu (/m, id *1) whose arguments behave as
// RouterOS arguments do towards the probe.
type fakeRouter struct {
	values   map[string]string
	behavior map[string]string // array, refuse-two, ignore-two, text, bad-second, ignore
	failSet  string            // an argument whose writes all fail (restore too)
}

func (f *fakeRouter) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	args := map[string]string{}
	for _, w := range sentence[1:] {
		if k, v, ok := strings.Cut(strings.TrimPrefix(w, "="), "="); ok && strings.HasPrefix(w, "=") {
			args[k] = v
		}
	}
	switch sentence[0] {
	case "/m/print":
		it := map[string]string{".id": "*1"}
		for k, v := range f.values {
			if !strings.HasPrefix(f.behavior[k], "hidden") {
				it[k] = v
			}
		}
		return []map[string]string{it}, nil, nil
	case "/m/set":
		for k, v := range args {
			if k == ".id" {
				continue
			}
			if k == f.failSet {
				return nil, nil, errors.New("failure: cannot set")
			}
			two := strings.Contains(v, ",")
			switch b := f.behavior[k]; {
			case b == "ignore":
			case b == "bad-second" && strings.Contains(v, "s2"):
				return nil, nil, errors.New("failure: s2 already have")
			case two && (b == "refuse-two" || b == "hidden-refuse-two"):
				return nil, nil, errors.New("failure: invalid value")
			case two && b == "ignore-two":
			case two && b == "first-of-two":
				f.values[k], _, _ = strings.Cut(v, ",")
			default:
				f.values[k] = v
			}
		}
		return nil, nil, nil
	case "/m/unset":
		delete(f.values, args["value-name"])
		return nil, nil, nil
	case "/x/set", "/x/unset":
		return nil, nil, errors.New("no such command")
	case "/execute":
		arg := strings.TrimSuffix(strings.Fields(args["script"])[len(strings.Fields(args["script"]))-1], "]]")
		ty := "str"
		if f.behavior[arg] == "array" {
			ty = "array"
		}
		return nil, map[string]string{"ret": ty}, nil
	}
	return nil, nil, fmt.Errorf("fake: %v", sentence)
}

func TestProbeArg(t *testing.T) {
	tests := []struct {
		behavior string
		want     listObservation
	}{
		{"array", obsList},          // :typeof array even with one value
		{"refuse-two", obsSingle},   // v1,v2 refused after each alone was taken
		{"ignore-two", obsSingle},   // v1,v2 taken but not kept
		{"first-of-two", obsSingle}, // v1,v2 taken, v1 kept
		{"text", obsBoth},           // v1,v2 kept as text
		{"bad-second", obsUnknown},  // v2 alone refused: no verdict, not single
		{"ignore", obsUnknown},      // nothing written: no verdict
	}
	for _, tt := range tests {
		f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": tt.behavior}}
		p := &prober{r: f}
		target := &probeTarget{path: "/m", id: "*1", values: map[string]string{"a": "old"}}
		got, why := p.probeArg(context.Background(), target, "a", []string{"s1", "s2"})
		if got != tt.want || (got == obsUnknown) != (why != "") {
			t.Errorf("%s: got %q (%s), want %q", tt.behavior, got, why, tt.want)
		}
		if f.values["a"] != "old" {
			t.Errorf("%s: not restored: %q", tt.behavior, f.values["a"])
		}
	}
}

func TestProbeRestoreFailure(t *testing.T) {
	f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{}, failSet: "a"}
	p := &prober{r: f}
	target := &probeTarget{path: "/m", id: "*1", values: map[string]string{"a": "old"}}
	if obs, _ := p.probeArg(context.Background(), target, "a", []string{"s1", "s2"}); obs != obsUnknown {
		t.Error("a verdict without a write")
	}
	// The unset of the fake works: nothing is left over.
	if len(p.failedRestores) != 0 {
		t.Errorf("failed restores: %v", p.failedRestores)
	}
	f.values["a"] = "changed"
	p.restore(context.Background(), &probeTarget{path: "/x", values: map[string]string{"a": "old"}}, "a")
	if len(p.failedRestores) != 1 || !strings.Contains(restoreReport(p.failedRestores), "not put back") {
		t.Errorf("a failed restore is not reported: %v", p.failedRestores)
	}
}

func TestSafeToChange(t *testing.T) {
	for _, tt := range []struct {
		item map[string]string
		want bool
	}{
		{map[string]string{"interface": "ether2"}, true},
		{map[string]string{"interface": "ether1"}, false},
		{map[string]string{"dynamic": "true"}, false},
		{map[string]string{"builtin": "true"}, false},
		{map[string]string{"default": "false"}, true},
	} {
		if got := safeToChange(tt.item); got != tt.want {
			t.Errorf("%v: got %v", tt.item, got)
		}
	}
}

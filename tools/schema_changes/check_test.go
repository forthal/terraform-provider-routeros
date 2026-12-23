package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

func TestProviderArgs(t *testing.T) {
	s := map[string]*schema.Schema{
		routeros.MetaResourcePath: {Default: "/x"},
		routeros.MetaTransformSet: {Default: `"basic_rates_ag: basic-rates-a/g"`},
		routeros.MetaSkipFields:   {Default: `"skipped"`},
		"basic_rates_ag":          {Type: schema.TypeString, Optional: true},
		"skipped":                 {Type: schema.TypeString, Optional: true},
		"read_only":               {Type: schema.TypeString, Computed: true},
		"old":                     {Type: schema.TypeString, Optional: true, Deprecated: "gone"},
		"renamed":                 {Type: schema.TypeString, Optional: true},
		"output": {Type: schema.TypeList, Optional: true, MaxItems: 1, Elem: &schema.Resource{Schema: map[string]*schema.Schema{
			"add_path": {Type: schema.TypeString, Optional: true},
		}}},
	}
	got := providerArgs(s, map[string]string{"renamed": "new-name"})
	want := map[string]string{"basic_rates_ag": "basic-rates-a/g", "renamed": "new-name", "output.add_path": "output.add-path"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q", k, got[k], v)
		}
	}
}

func TestReport(t *testing.T) {
	results := []checkResult{
		{unknown: map[string][]string{"/a": {"gone", "new", "known"}}, missingPaths: []string{"/hw"}},
		{unknown: map[string][]string{"/a": {"gone", "known"}}, missingPaths: []string{"/hw"}},
	}
	known := filepath.Join(t.TempDir(), "known.txt")
	if err := os.WriteFile(known, []byte("# comment\n/a known # reason\n/hw # hardware\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	k, err := loadKnown(known)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if n := report(&buf, []string{"7.24.8", "7.25.3"}, results, k, true, false, false); n != 1 {
		t.Errorf("got %d problems, want 1 (/a gone):\n%s", n, buf.String())
	}
	if !strings.Contains(buf.String(), "/a gone: not in RouterOS 7.24.8, 7.25.3") {
		t.Errorf("output:\n%s", buf.String())
	}
}

func TestReportWildcardAndStale(t *testing.T) {
	results := []checkResult{{unknown: map[string][]string{"/switch": {"a", "b"}}}}
	known := map[string]string{"/switch *": "hardware", "/fixed x": "was a bug"}
	var buf bytes.Buffer
	if n := report(&buf, []string{"7.25.3"}, results, known, true, false, false); n != 1 {
		t.Errorf("got %d problems, want 1 (the stale /fixed x):\n%s", n, buf.String())
	}
	if !strings.Contains(buf.String(), "/fixed x: in known.txt but no longer a mismatch") {
		t.Errorf("output:\n%s", buf.String())
	}
}

func TestMergeInto(t *testing.T) {
	dst := map[string]any{"ip": map[string]any{"address": map[string]any{"set": map[string]any{"a": 1}}}}
	src := map[string]any{"ip": map[string]any{"address": map[string]any{"set": map[string]any{"b": 2}}}, "zerotier": map[string]any{}}
	mergeInto(dst, src)
	set := dst["ip"].(map[string]any)["address"].(map[string]any)["set"].(map[string]any)
	if len(set) != 2 || dst["zerotier"] == nil {
		t.Errorf("merged: %v", dst)
	}
}

func TestDeviceImport(t *testing.T) {
	in := "spawn ssh ...\nA interface,ethernet,set poe-out\nA interface,ethernet,print proplist\nA interface,ethernet,switch,port,set l3-hw-offloading\nE ip,foo\n"
	s, err := deviceImport(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	args, ok := s.args("/interface/ethernet")
	if !ok || !args["poe-out"] || args["proplist"] {
		t.Errorf("/interface/ethernet: %v", args)
	}
	if args, _ := s.args("/interface/ethernet/switch/port"); !args["l3-hw-offloading"] {
		t.Errorf("/interface/ethernet/switch/port: %v", args)
	}
	if _, err := deviceImport(strings.NewReader("nothing\n")); err == nil {
		t.Error("no error for an input without arguments")
	}
}

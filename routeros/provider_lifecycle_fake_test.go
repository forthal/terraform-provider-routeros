package routeros

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// fakeRouter is the REST service of a router that takes every argument of every
// menu, keeps it and reports it as it was sent. It has none of the rules of
// RouterOS: what it accepts, a router may refuse.
type fakeRouter struct {
	mu       sync.Mutex
	settings map[string]bool           // the menus with set and no add
	menus    map[string][]MikrotikItem // the items by path
	last     int
	refuses  map[string]string // the arguments that have no empty value, and the error
	only     map[string]string // the arguments with one possible value, which an empty one becomes
	// broken, when set, changes a request before the router acts on it. It
	// makes a router, or a provider, with a bug.
	broken func(method, path string, item MikrotikItem) (ignore bool)
}

// envFakeProcess is set in a process of testFakeProcess: the case of the test to
// run, or "-".
const envFakeProcess = "ROS_TEST_FAKE_PROCESS"

// testFakeProcess runs the test t again in a process of its own. The provider,
// the version of the router and the environment belong to the whole process, so
// only that lets tests with a fake router run at the same time.
func testFakeProcess(t *testing.T, name string) (string, error) {
	t.Helper()
	run := strings.Split(t.Name(), "/")
	if name != "" {
		run = run[:1] // The process has the case from the environment.
	}
	for i := range run {
		run[i] = "^" + regexp.QuoteMeta(run[i]) + "$"
	}
	// go test keeps a result as long as the variables that this process read
	// are the same: it does not see what the other one reads.
	for _, env := range []string{"PATH", "HOME", "TMPDIR", "ROS_STRICT_SCHEMA", "ROS_LOG_COLOR", "TF_LOG", "TF_LOG_PROVIDER",
		"TF_CLI_ARGS", "TF_CLI_CONFIG_FILE", "TF_ACC_TERRAFORM_PATH", "TF_ACC_TERRAFORM_VERSION"} {
		_ = os.Getenv(env)
	}
	// The process ends before this one does, with what it wrote so far: by its
	// own time limit, or else it is killed. WaitDelay is for a Terraform that
	// it started and that still holds the output.
	limit := 5 * time.Minute
	if deadline, ok := t.Deadline(); ok {
		limit = max(min(limit, time.Until(deadline)-15*time.Second), time.Second)
	}
	ctx, cancel := context.WithTimeout(t.Context(), limit+5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run="+strings.Join(run, "/"), "-test.v", "-test.timeout="+limit.String())
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), envFakeProcess+"="+cmp.Or(name, "-"))
	b, err := cmd.CombinedOutput()
	out := string(b)
	if err == nil && !strings.Contains(out, "--- PASS: "+strings.Split(t.Name(), "/")[0]+" ") {
		err = errors.New("the process did not run the test")
	}
	return out, err
}

// testFakeRouter starts a router for the test r and points the provider at it.
func testFakeRouter(t *testing.T, r *lifecycleRun) *fakeRouter {
	t.Helper()
	f := &fakeRouter{settings: map[string]bool{}, menus: map[string][]MikrotikItem{}, refuses: map[string]string{}, only: map[string]string{}}
	for name := range r.refused {
		f.refuses[r.field(name)] = cmp.Or(r.own.refusedAs[name], "invalid value for argument "+r.field(name))
	}
	if r.settings {
		item := MikrotikItem{}
		if v, ok := r.values[KeyName]; ok {
			item = MikrotikItem{".id": "*A", KeyName: fmt.Sprint(plain(v[0]))}
		}
		f.settings[r.path] = true
		f.menus[r.path] = []MikrotikItem{item}
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	for _, env := range []string{"HOSTURL", "USERNAME", "PASSWORD", "CA_CERTIFICATE", "INSECURE", "TLS_FINGERPRINT", "VERSION"} {
		for _, prefix := range []string{"ROS_", "MIKROTIK_"} {
			if _, ok := os.LookupEnv(prefix + env); ok {
				t.Setenv(prefix+env, "")
			}
		}
	}
	t.Setenv("ROS_HOSTURL", srv.URL)
	t.Setenv("ROS_USERNAME", "admin")
	version := RouterOSVersion
	t.Cleanup(func() { RouterOSVersion = version })
	for name, c := range r.own.onlyValue {
		if !c.on(t) {
			continue
		}
		f.mu.Lock()
		delete(f.refuses, r.field(name))
		f.only[r.field(name)] = fmt.Sprint(plain(r.values[name][1]))
		f.mu.Unlock()
	}
	return f
}

func (f *fakeRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	path := strings.TrimPrefix(r.URL.Path, "/rest")
	if path == "/system/resource" {
		reply(http.StatusOK, MikrotikItem{"version": "7.25.3 (stable)", "board-name": "CHR"})
		return
	}
	sent := MikrotikItem{}
	if r.Method != http.MethodGet && r.Method != http.MethodDelete {
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": err.Error()})
			return
		}
	}
	if f.broken != nil && f.broken(r.Method, path, sent) {
		reply(http.StatusOK, []MikrotikItem{})
		return
	}
	for field, v := range sent {
		if only := f.only[field]; v == "" && only != "" {
			sent[field] = only
		}
		if message := f.refuses[field]; v == "" && message != "" {
			reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": message})
			return
		}
	}
	menu, id := path, ""
	if i := strings.LastIndex(path, "/"); strings.HasPrefix(path[i+1:], "*") {
		menu, id = path[:i], path[i+1:]
	}

	switch r.Method {
	case http.MethodGet:
		if f.settings[menu] && f.menus[menu][0][".id"] == "" {
			reply(http.StatusOK, f.menus[menu][0])
			return
		}
		res := []MikrotikItem{}
	items:
		for _, item := range f.menus[menu] {
			for k, v := range r.URL.Query() {
				if item[k] != v[0] {
					continue items
				}
			}
			res = append(res, item)
		}
		reply(http.StatusOK, res)
	case http.MethodPut:
		if f.settings[menu] {
			break
		}
		f.last++
		item := MikrotikItem{".id": fmt.Sprintf("*%X", f.last)}
		item.set(sent)
		f.menus[menu] = append(f.menus[menu], item)
		reply(http.StatusCreated, item)
		return
	case http.MethodPatch:
		for _, item := range f.menus[menu] {
			if item[".id"] == id {
				item.set(sent)
				reply(http.StatusOK, item)
				return
			}
		}
	case http.MethodPost:
		if menu, ok := strings.CutSuffix(menu, "/set"); ok && f.settings[menu] {
			f.menus[menu][0].set(sent)
			reply(http.StatusOK, []MikrotikItem{})
			return
		}
		switch path {
		case "/certificate/sign": // The provider waits for the fingerprint.
			for _, item := range f.menus["/certificate"] {
				if item[".id"] == sent["number"] {
					item["fingerprint"] = "f" + item[".id"][1:]
				}
			}
			reply(http.StatusOK, []MikrotikItem{})
			return
		case "/certificate/remove":
			f.menus["/certificate"] = slices.DeleteFunc(f.menus["/certificate"],
				func(item MikrotikItem) bool { return item[".id"] == sent["numbers"] })
			reply(http.StatusOK, []MikrotikItem{})
			return
		}
	case http.MethodDelete:
		for i, item := range f.menus[menu] {
			if item[".id"] == id && !f.settings[menu] {
				f.menus[menu] = append(f.menus[menu][:i:i], f.menus[menu][i+1:]...)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
	}
	if r.Method != http.MethodGet {
		reply(http.StatusNotFound, map[string]any{"error": 404, "message": "Not Found", "detail": "no such command or item"})
	}
}

// set changes an item as the set of RouterOS does: !name unsets an argument.
func (i MikrotikItem) set(sent MikrotikItem) {
	for k, v := range sent {
		if name, unset := strings.CutPrefix(k, "!"); unset {
			delete(i, name)
		} else if k != ".id" {
			i[k] = v
		}
	}
}

// brokenLifecycles are tests that have to fail: a router, or a provider, with a
// bug in one step, or data that is not true.
var brokenLifecycles = map[string]struct {
	lifecycle lifecycle
	own       lifecycleOwn
	broken    func(method, path string, item MikrotikItem) (ignore bool)
	want      string
}{
	"created without a value": {
		lifecycle: lifecycleWifiSteering,
		broken: func(method, _ string, item MikrotikItem) bool {
			if method == http.MethodPut {
				delete(item, "rrm")
			}
			return false
		},
		want: `Step 1/4.*RouterOS reports rrm = "" .*want "true": set to it`,
	},
	"changed without a value": {
		lifecycle: lifecycleWifiSteering,
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["neighbor-group"] == "lifecycle-a" {
				delete(item, "neighbor-group")
			}
			return false
		},
		want: `Step 2/4.*RouterOS reports neighbor-group = "lifecycle-b,lifecycle-a" .*want "lifecycle-a": set to it`,
	},
	"left out and overwritten": {
		lifecycle: lifecycleWifiSteering,
		broken: func(method, _ string, item MikrotikItem) bool {
			if _, ok := item["comment"]; method == http.MethodPatch && ok && item["comment"] == "" {
				item["disabled"] = "true"
			}
			return false
		},
		want: `Step 4/4.*RouterOS reports disabled = "true" .*want "false": left out: the router keeps it`,
	},
	"left out and not cleared": {
		lifecycle: lifecycleWifiSteering,
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["comment"] == "" {
				delete(item, "comment")
			}
			return false
		},
		want: `Step 4/4.*RouterOS reports comment = "lifecycle changed" .*want no value`,
	},
	"refused, and RouterOS takes it": {
		lifecycle: lifecycleWifiSteering,
		own:       lifecycleOwn{refused: why{"not true": {"comment"}}},
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["comment"] == "" {
				delete(item, "comment")
			}
			return false
		},
		want: `Step 4/5, expected an error`,
	},
	"refused for another argument": {
		lifecycle: lifecycleWifiSteering,
		own:       lifecycleOwn{refused: why{"the second is not true": {"comment", "neighbor_group"}}},
		broken: func(_, _ string, item MikrotikItem) bool {
			if v, ok := item["neighbor-group"]; ok && v == "" {
				delete(item, "neighbor-group")
				item["comment"] = ""
			}
			return false
		},
		want: `Step 5/6, expected an error with pattern, no match`,
	},
	"not sent, and not reported by RouterOS": {
		lifecycle: lifecycleSystemRouterboardUsb,
		own:       lifecycleOwn{notReported: why{"as in its test": {"type", "usb_mode"}}},
		broken: func(_, _ string, item MikrotikItem) bool {
			delete(item, "usb-mode")
			return false
		},
		want: `RouterOS reports usb-mode = "" .*set to it`,
	},
	"fixed, cleared, and kept": {
		lifecycle: lifecycleIpUpnp,
		own: lifecycleOwn{
			values:  map[string]ownValue{"show_dummy_rule": {pair{true, true}, "part of this"}},
			fixed:   why{"part of this": {"show_dummy_rule"}},
			cleared: why{planShowsIt: {"allow_disable_external_interface", "show_dummy_rule"}},
			preset:  why{staysOnPlan: {"allow_disable_external_interface"}},
		},
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["show-dummy-rule"] == "no" {
				delete(item, "show-dummy-rule")
			}
			return false
		},
		want: `RouterOS reports show-dummy-rule = "yes" .*want no value`,
	},
	"preset, and not on the plan any more": { // The router clears it with the first apply, as a fixed provider might.
		lifecycle: lifecycleIpUpnp,
		own:       ownIpUpnp,
		broken: func(_, _ string, item MikrotikItem) bool {
			if _, set := item["show-dummy-rule"]; !set {
				item["show-dummy-rule"] = "no"
			}
			return false
		},
		want: `Step 1/2.*RouterOS reports show-dummy-rule = "no" .*set by hand`,
	},
	"preset, and only one on the plan": {
		lifecycle: lifecycleIpUpnp,
		own:       ownIpUpnp,
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["show-dummy-rule"] == "yes" {
				item["show-dummy-rule"] = ""
			}
			return false
		},
		want: `Step 1/2.*the plan after the apply removes \[allow_disable_external_interface\], want`,
	},
	"preset, and not cleared": {
		lifecycle: lifecycleIpUpnp,
		own:       ownIpUpnp,
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["show-dummy-rule"] == "no" {
				delete(item, "show-dummy-rule")
			}
			return false
		},
		want: `Step 2/2.*RouterOS reports show-dummy-rule = "yes" .*want no value`,
	},
	"only one value, and refused": {
		lifecycle: lifecycleWifiSteering,
		own: lifecycleOwn{
			refused:   why{"part of this": {"comment", "neighbor_group"}},
			onlyValue: ownOnlyComment(true).onlyValue,
		},
		broken: func(_, _ string, item MikrotikItem) bool {
			if v, ok := item["comment"]; ok && v == "" {
				item["neighbor-group"] = "" // RouterOS refuses the request.
			}
			return false
		},
		want: `Step 4/6 error: .*invalid value for argument neighbor-group`,
	},
	"more than one value, and taken": {
		lifecycle: lifecycleWifiSteering,
		own:       ownOnlyComment(false),
		broken: func(_, _ string, item MikrotikItem) bool {
			if v, ok := item["comment"]; ok && v == "" {
				item["comment"] = "lifecycle changed"
			}
			return false
		},
		want: `Step 4/5, expected an error`,
	},
	"only one value, and cleared": {
		lifecycle: lifecycleWifiSteering,
		own:       ownOnlyComment(true),
		broken: func(_, _ string, item MikrotikItem) bool {
			if v, ok := item["comment"]; ok && v == "" {
				delete(item, "comment")
				item["!comment"] = ""
			}
			return false
		},
		want: `Step 4/5.*RouterOS reports comment = "" .*the only possible value`,
	},
	"not removed": {
		lifecycle: lifecycleWifiSteering,
		broken:    func(method, _ string, _ MikrotikItem) bool { return method == http.MethodDelete },
		want:      `is still on the router after the destroy`,
	},
	"not replaced": {
		lifecycle: lifecycleWifiSteering,
		own: lifecycleOwn{beforeImport: []ownStep{{
			why: "the provider changes it in place", values: map[string]any{"rrm": true}, replaced: true,
		}}},
		want: `Step 3/6.*expected Replace, got action\(s\): \[update\]`,
	},
	"own check": {
		lifecycle: lifecycleWifiSteering,
		own: lifecycleOwn{beforeImport: []ownStep{{
			why:   "a check that fails",
			check: testCheckRouterItemAttr("routeros_wifi_steering.test", "/interface/wifi/steering", "rrm", "own"),
		}}},
		want: `Step 3/6.*RouterOS reports rrm = "no", want "own"`,
	},
	"settings not put back": {
		lifecycle: lifecycleRadiusIncoming,
		own: lifecycleOwn{
			untested: why{"not part of this": {"vrf"}},
			after:    []ownFunc{{why: "from now on the router ignores a set", run: func(*testing.T) { ignoreSet = true }}},
		},
		broken: func(method, _ string, _ MikrotikItem) bool { return method == http.MethodPost && ignoreSet },
		want:   `/radius/incoming is not as it was before the test: \[accept port\]`,
	},
}

var ignoreSet bool

// ownIpUpnp is what TestAccUPNPSettingsTest_basic has.
var ownIpUpnp = lifecycleOwn{
	cleared: why{planShowsIt: {"allow_disable_external_interface", "show_dummy_rule"}},
	preset:  why{staysOnPlan: {"allow_disable_external_interface", "show_dummy_rule"}},
}

// ownOnlyComment is for a router where the comment has one possible value, or more.
func ownOnlyComment(one bool) lifecycleOwn {
	return lifecycleOwn{
		refused:   why{"part of this": {"comment"}},
		onlyValue: map[string]ownCondition{"comment": {why: "part of this", on: func(*testing.T) bool { return one }}},
	}
}

// The plan with a removal that is expected has an update of the resource, and
// nothing for the others.
func TestLifecycleRemovals(t *testing.T) {
	const (
		own    = `{"address": "routeros_a.test", "change": {"actions": [%s], "before": {"comment": "a", "name": "n"}, "after": {"comment": %s, "name": "n"}}}`
		other  = `{"address": "routeros_b.test", "change": {"actions": [%s], "before": {"name": "n"}, "after": {"name": "n"}}}`
		update = `"update"`
		noOp   = `"no-op"`
	)
	for name, tt := range map[string]struct {
		own, comment, other string
		want                string // in the error; "" for none
	}{
		"an update":                    {update, "null", noOp, ""},
		"and a data source":            {update, "null", `"read"`, ""},
		"replaced":                     {`"delete", "create"`, "null", noOp, `[delete create] for routeros_a.test`},
		"replaced, created first":      {`"create", "delete"`, "null", noOp, `[create delete] for routeros_a.test`},
		"nothing to do":                {noOp, `"a"`, noOp, `[no-op] for routeros_a.test`},
		"destroyed":                    {`"delete"`, "null", noOp, `[delete] for routeros_a.test`},
		"another value":                {update, `"b"`, noOp, `routeros_a.test.comment (changed)`},
		"another resource is updated":  {update, "null", update, `[update] for routeros_b.test`},
		"another resource is replaced": {update, "null", `"delete", "create"`, `[delete create] for routeros_b.test`},
		"another resource is created":  {update, "null", `"create"`, `[create] for routeros_b.test`},
	} {
		plan := fmt.Sprintf(`{"format_version": "1.2", "resource_changes": [`+own+`, `+other+`]}`, tt.own, tt.comment, tt.other)
		var req plancheck.CheckPlanRequest
		if err := json.Unmarshal([]byte(plan), &req.Plan); err != nil {
			t.Fatal(err)
		}
		var resp plancheck.CheckPlanResponse
		removals{"routeros_a.test", []string{"comment"}}.CheckPlan(t.Context(), req, &resp)
		if (resp.Error == nil) != (tt.want == "") || resp.Error != nil && !strings.Contains(resp.Error.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", name, resp.Error, tt.want)
		}
	}
}

// The standard test fails when a step goes wrong. Each case runs in a process
// of its own, because a test cannot expect another one to fail.
func TestLifecycleFails(t *testing.T) {
	if name := os.Getenv(envFakeProcess); name != "" {
		b := brokenLifecycles[name]
		r, err := newLifecycleRun(t, b.lifecycle, b.own)
		if err != nil {
			t.Fatal(err)
		}
		r.offline = true
		testFakeRouter(t, r).broken = b.broken
		r.run(t)
		return
	}
	if os.Getenv("TF_ACC") != "" || testing.Short() {
		t.Skip("runs Terraform against a fake router")
	}
	for name, b := range brokenLifecycles {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, err := testFakeProcess(t, name)
			if err == nil {
				t.Fatalf("the test passed:\n%s", out)
			}
			if !regexp.MustCompile(`(?s)` + b.want).MatchString(out) {
				t.Errorf("the test failed, and does not say %q:\n%s", b.want, out)
			}
		})
	}
}

// Data that leaves something out without a reason is refused.
func TestLifecycleData(t *testing.T) {
	steering := func(change func(l *lifecycle)) lifecycle {
		l := lifecycleWifiSteering
		l.values = map[string]pair{}
		for k, v := range lifecycleWifiSteering.values {
			l.values[k] = v
		}
		change(&l)
		return l
	}
	same := func(*lifecycle) {}
	noop := func(*testing.T) {}
	for name, tt := range map[string]struct {
		lifecycle lifecycle
		own       lifecycleOwn
		want      string // "" is no error
	}{
		"complete":     {steering(same), lifecycleOwn{}, ""},
		"no resource":  {lifecycle{resource: "routeros_x"}, lifecycleOwn{}, `no resource "routeros_x"`},
		"another path": {steering(func(l *lifecycle) { l.path = "/x" }), lifecycleOwn{}, `path is "/x"`},
		"no values":    {steering(func(l *lifecycle) { delete(l.values, "rrm") }), lifecycleOwn{}, "rrm has no values"},
		"untested":     {steering(func(l *lifecycle) { delete(l.values, "rrm") }), lifecycleOwn{untested: why{"x": {"rrm"}}}, ""},
		"untested without a reason": {steering(func(l *lifecycle) { delete(l.values, "rrm") }),
			lifecycleOwn{untested: why{" ": {"rrm"}}}, "untested: no reason for rrm"},
		"untested with values": {steering(same), lifecycleOwn{untested: why{"x": {"rrm"}}}, "rrm has values and is untested"},
		"same value twice":     {steering(func(l *lifecycle) { l.values["rrm"] = pair{true, true} }), lifecycleOwn{}, "rrm has the same value twice"},
		"fixed": {steering(same), lifecycleOwn{fixed: why{"x": {"rrm"}},
			values: map[string]ownValue{"rrm": {pair{true, true}, "x"}}}, ""},
		"fixed with two values":   {steering(same), lifecycleOwn{fixed: why{"x": {"rrm"}}}, "rrm is fixed and has two values"},
		"own value, no reason":    {steering(same), lifecycleOwn{values: map[string]ownValue{"rrm": {pair: pair{false, true}}}}, "values: no reason for rrm"},
		"another type":            {steering(func(l *lifecycle) { l.values["rrm"] = pair{"yes", false} }), lifecycleOwn{}, "rrm is a TypeBool"},
		"unknown argument":        {steering(func(l *lifecycle) { l.values["x"] = pair{"a", "b"} }), lifecycleOwn{}, "values: no argument x"},
		"replaced, not in schema": {steering(same), lifecycleOwn{replaced: why{"x": {"rrm"}}}, "rrm: ForceNew is false"},
		"ForceNew, not replaced":  {lifecycleIpPool, lifecycleOwn{untested: why{"x": {"next_pool"}}}, "name: ForceNew is true"},
		"cleared anyway":          {steering(same), lifecycleOwn{cleared: why{"x": {"comment"}}}, "cleared: comment needs no entry"},
		"refused and kept":        {steering(same), lifecycleOwn{refused: why{"x": {"disabled"}}}, "refused: disabled cannot be"},
		"required anyway":         {steering(same), lifecycleOwn{required: why{"x": {"name"}}}, "required: name needs no entry"},
		"cleared, and not said": {lifecycleIpUpnp, lifecycleOwn{cleared: why{"x": {"allow_disable_external_interface"}}},
			"show_dummy_rule goes away when it is left out"},
		"fixed, cleared, and not said": {lifecycleIpUpnp, lifecycleOwn{
			values: map[string]ownValue{"show_dummy_rule": {pair{true, true}, "x"}}, fixed: why{"x": {"show_dummy_rule"}},
			cleared: why{"x": {"allow_disable_external_interface"}}}, "show_dummy_rule goes away when it is left out"},
		"refusedAs, and not refused": {steering(same), lifecycleOwn{refusedAs: map[string]string{"rrm": "x"}}, "refusedAs: rrm is not in refused"},
		"refusedAs, and only spaces": {steering(same), lifecycleOwn{refused: why{"x": {"comment"}},
			refusedAs: map[string]string{"comment": " "}}, "refusedAs: comment is not in refused, or has no message"},
		"onlyValue, and not refused": {steering(same), lifecycleOwn{onlyValue: map[string]ownCondition{
			"rrm": {"x", func(*testing.T) bool { return true }}}}, "onlyValue: rrm is not in refused"},
		"onlyValue without a reason": {steering(same), lifecycleOwn{refused: why{"x": {"comment"}}, onlyValue: map[string]ownCondition{
			"comment": {on: func(*testing.T) bool { return true }}}}, "onlyValue: comment is not in refused, or has no reason"},
		"preset":               {lifecycleIpUpnp, ownIpUpnp, ""},
		"preset, and not said": {lifecycleIpUpnp, lifecycleOwn{cleared: ownIpUpnp.cleared}, "show_dummy_rule: the plan shows the removal of a value that the router has already"},
		"preset with a default": {lifecycleRadiusIncoming, lifecycleOwn{untested: why{"x": {"vrf"}}, preset: why{"x": {"port"}}},
			"preset: port needs no entry"},
		"preset, not of settings": {steering(same), lifecycleOwn{preset: why{"x": {"comment"}}}, "preset: comment needs no entry"},
		"left out, and nothing else to change": {lifecycleIpUpnp, lifecycleOwn{
			values: map[string]ownValue{"allow_disable_external_interface": {pair{true, true}, "x"}, "enabled": {pair{true, true}, "x"},
				"show_dummy_rule": {pair{true, true}, "x"}},
			fixed: why{"x": {"allow_disable_external_interface", "enabled", "show_dummy_rule"}}, cleared: ownIpUpnp.cleared},
			"cleared: no update leaves out allow_disable_external_interface, show_dummy_rule"},
		"cleared and kept":        {steering(same), lifecycleOwn{cleared: why{"x": {"disabled"}}}, "cleared: disabled needs no entry"},
		"skip without a reason":   {steering(same), lifecycleOwn{skip: map[lifecycleStep]string{stepImport: ""}}, `skip: no reason for "import"`},
		"skip of update alone":    {steering(same), lifecycleOwn{skip: map[lifecycleStep]string{stepUpdate: "x"}}, `skip: "left out" needs`},
		"skip of nothing":         {steering(same), lifecycleOwn{skip: map[lifecycleStep]string{"x": "y"}}, `skip: no step "x"`},
		"config without a reason": {steering(same), lifecycleOwn{config: ownConfig{hcl: "x"}}, "config: no reason"},
		"before without a reason": {steering(same), lifecycleOwn{before: []ownFunc{{run: noop}}}, "before and after: entry 1"},
		"after without a reason":  {steering(same), lifecycleOwn{after: []ownFunc{{run: noop}}}, "before and after: entry 1"},
		"step without a reason":   {steering(same), lifecycleOwn{beforeImport: []ownStep{{}}}, "beforeImport: no reason for step 1"},
		"a field of a block": {lifecycleRoutingBgpVpn, lifecycleOwn{untested: why{"x": {"instance", "vrf", "export.filter_chain", "import.filter_chain"}}},
			"export.filter_select has no values"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := newLifecycleRun(t, tt.lifecycle, tt.own)
			switch {
			case tt.want == "" && err != nil:
				t.Error(err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

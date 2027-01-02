package routeros

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3/proto"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// fakeRouter is the REST service of a router that takes every argument of every
// menu, keeps it and reports it as it was sent. It has none of the rules of
// RouterOS: what it accepts, a router may refuse.
type fakeRouter struct {
	version  string
	mu       sync.Mutex
	settings map[string]bool           // the menus with set and no add
	keys     map[string]string         // what says which item it is, by such a menu: set does not take it
	menus    map[string][]MikrotikItem // the items by path
	last     int
	refuses  map[string]string // the error for an argument with an empty value, or for an argument=value
	hides    map[string]string // the arguments with a value that RouterOS does not report; * is any
	// empties are the arguments with a value that RouterOS reports as empty, by menu.
	empties map[string]map[string]string
	// broken, when set, changes a request before the router acts on it. It
	// makes a router, or a provider, with a bug.
	broken func(method, path string, item MikrotikItem) (ignore bool)
	// down answers each request about a menu with an error.
	down bool
	// keeps, when set, returns the error for the removal of an item that RouterOS does not remove.
	keeps func(menu string, item MikrotikItem) string
	// moved, when set, is called after each item that a move has moved, with the menu as it is then.
	moved func(menu string, items []MikrotikItem)
	// heldVrfs are the names that no VRF can have any more.
	heldVrfs map[string]bool
}

// refusesVrf does with a write in /ip/vrf what RouterOS does (TestAccIpVrfOldName). It keeps the name of a VRF that one
// write renames and turns off, and refuses it for one that is on. before is nil for a new VRF.
func (f *fakeRouter) refusesVrf(before, sent MikrotikItem) (message string) {
	after := MikrotikItem{}
	maps.Copy(after, before)
	maps.Copy(after, sent)
	wasOn, on := before != nil && !BoolFromMikrotikJSON(before[KeyDisabled]), !BoolFromMikrotikJSON(after[KeyDisabled])
	renamed := before == nil || before[KeyName] != after[KeyName]
	if on && (renamed || !wasOn) && f.heldVrfs[after[KeyName]] {
		return "failure: vrf name already exists"
	}
	if wasOn && !on && renamed {
		if f.heldVrfs == nil {
			f.heldVrfs = map[string]bool{}
		}
		f.heldVrfs[before[KeyName]] = true
	}
	return ""
}

// fakeVersion is the release that the fake router has.
const fakeVersion = "7.25.3"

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
		"TF_CLI_ARGS", "TF_CLI_CONFIG_FILE", "TF_ACC_TERRAFORM_PATH", "TF_ACC_TERRAFORM_VERSION",
		"TF_ACC_PROVIDER_HOST", envOlderTerraform} {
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
	// Terraform and this process live for moments: they need not tidy up often.
	cmd.Env = append(os.Environ(), envFakeProcess+"="+cmp.Or(name, "-"), "GOGC="+cmp.Or(os.Getenv("GOGC"), "400"))
	b, err := cmd.CombinedOutput()
	out := string(b)
	top := strings.Split(t.Name(), "/")[0] + " "
	if os.Getenv(envOlderTerraform) != "" && strings.Contains(out, "--- SKIP: "+top) { // newWriteOnlyRun
		return out, err
	}
	if err == nil && !strings.Contains(out, "--- PASS: "+top) {
		err = errors.New("the process did not run the test")
	}
	return out, err
}

// testInOwnProcess tells whether to run the test here: in a process of its own, or
// with TF_ACC or -short as any other. Otherwise it starts that process, next to
// those of other tests. For a test that takes long and changes what belongs to the
// whole process.
func testInOwnProcess(t *testing.T) bool {
	t.Helper()
	if os.Getenv(envFakeProcess) != "" || os.Getenv("TF_ACC") != "" || testing.Short() {
		return true
	}
	t.Parallel()
	if out, err := testFakeProcess(t, ""); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	return false
}

// testFakeRouter starts a router for the test r and points the provider at it.
func testFakeRouter(t *testing.T, r *lifecycleRun) *fakeRouter {
	t.Helper()
	f := &fakeRouter{version: fakeVersion, settings: map[string]bool{}, keys: map[string]string{}, menus: map[string][]MikrotikItem{}, refuses: map[string]string{}}
	if r.by != "" {
		f.keys[r.path] = r.field(r.by)
	}
	if r.settings {
		item := MikrotikItem{}
		f.settings[r.path] = true
		if v, ok := r.values[r.key()]; ok {
			item = MikrotikItem{".id": "*A", r.field(r.key()): fmt.Sprint(plain(v[0]))}
			f.menus[r.path] = []MikrotikItem{{".id": "*9", r.field(r.key()): "of-the-router"}}
		}
		f.menus[r.path] = append(f.menus[r.path], item)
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
	return f
}

// drift changes the items of a menu that have these values, as somebody else would.
func (f *fakeRouter) drift(menu string, have map[string]expected, to MikrotikItem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, item := range f.menus[menu] {
		same := true
		for field, e := range have {
			same = same && e.matches(item, field)
		}
		if same {
			item.set(to)
		}
	}
}

func (f *fakeRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		time.Sleep(50 * time.Millisecond) // A change of another item at the same time comes first.
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	path := strings.TrimPrefix(r.URL.Path, "/rest")
	if path == "/system/resource" {
		reply(http.StatusOK, MikrotikItem{"version": f.version + " (stable)", "board-name": "CHR"})
		return
	}
	if menu, ok := strings.CutSuffix(path, "/print"); ok && r.Method == http.MethodPost {
		reply(http.StatusOK, f.print(menu, r.Body))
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
	if f.down {
		reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": "interrupted"})
		return
	}
	for field, v := range sent {
		if message := f.refuses[strings.TrimSuffix(field+"="+v, "=")]; message != "" {
			reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": message})
			return
		}
	}
	menu, id := path, ""
	if i := strings.LastIndex(path, "/"); strings.HasPrefix(path[i+1:], "*") {
		menu, id = path[:i], path[i+1:]
	}
	if name, ok := sent[KeyName]; ok && r.Method != http.MethodPost && slices.ContainsFunc(f.menus[menu], func(i MikrotikItem) bool {
		return i[KeyName] == name && i[".id"] != id
	}) {
		reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": "failure: must use unique name"})
		return
	}

	if menu == "/ip/vrf" && (r.Method == http.MethodPut || r.Method == http.MethodPatch) {
		var before MikrotikItem
		if i := slices.IndexFunc(f.menus[menu], func(i MikrotikItem) bool { return i[".id"] == id }); i >= 0 {
			before = f.menus[menu][i]
		}
		if message := f.refusesVrf(before, sent); message != "" {
			reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": message})
			return
		}
	}

	switch r.Method {
	case http.MethodGet:
		reported := func(item MikrotikItem) MikrotikItem {
			item = maps.Clone(item)
			maps.DeleteFunc(item, func(k, v string) bool { hidden, ok := f.hides[k]; return ok && (v == hidden || hidden == "*") })
			for k, v := range f.empties[menu] {
				if item[k] == v {
					item[k] = ""
				}
			}
			return item
		}
		if f.settings[menu] && f.menus[menu][0][".id"] == "" {
			reply(http.StatusOK, reported(f.menus[menu][0]))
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
			res = append(res, reported(item))
		}
		reply(http.StatusOK, res)
	case http.MethodPut:
		if f.settings[menu] {
			break
		}
		f.last++
		item := MikrotikItem{".id": fmt.Sprintf("*%X", f.last)}
		if menu == "/app" { // It takes the environment, and drops it.
			delete(sent, "environment")
		}
		at := len(f.menus[menu])
		if before, ok := sent["place-before"]; ok {
			delete(sent, "place-before")
			at = slices.IndexFunc(f.menus[menu], func(i MikrotikItem) bool { return i[".id"] == before })
			if at < 0 {
				reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": "no such item (4)"})
				return
			}
		}
		item.set(sent)
		f.menus[menu] = slices.Insert(f.menus[menu], at, item)
		reply(http.StatusCreated, item)
		return
	case http.MethodPatch:
		if _, ok := sent["place-before"]; ok {
			reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": "unknown parameter place-before"})
			return
		}
		if _, ok := sent["key-size"]; ok && menu == "/ip/ipsec/key/rsa" { // Only generate-key takes it.
			reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": "unknown parameter key-size"})
			return
		}
		for _, item := range f.menus[menu] {
			if item[".id"] == id {
				if yaml, ok := sent["yaml"]; ok && menu == "/app" && yaml != item["yaml"] { // The environment goes, also one in the same write.
					delete(sent, "environment")
					item["environment"] = ""
				}
				item.set(sent)
				reply(http.StatusOK, item)
				return
			}
		}
	case http.MethodPost:
		if menu, ok := strings.CutSuffix(menu, "/move"); ok {
			if message := f.move(menu, sent); message != "" {
				reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": message})
				return
			}
			reply(http.StatusOK, []MikrotikItem{})
			return
		}
		if menu, ok := strings.CutSuffix(menu, "/set"); ok {
			if _, ok := sent[f.keys[menu]]; ok {
				reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": "unknown parameter " + f.keys[menu]})
				return
			}
			for _, item := range f.menus[menu] {
				if item[".id"] == sent[".id"] || f.settings[menu] && item[".id"] == "" {
					if item["allowed-number"] != "" && menu == "/tool/sms" { // Every write clears the numbers that it does not have.
						item["allowed-number"] = ""
					}
					for index, parts := range webserverNeedsIndex { // One that is written as on turns the start page on.
						if menu == webserverPath && slices.ContainsFunc(parts, func(part string) bool { return BoolFromMikrotikJSON(sent[SnakeToKebab(part)]) }) {
							sent[SnakeToKebab(index)] = "yes"
						}
					}
					item.set(sent)
					reply(http.StatusOK, []MikrotikItem{})
					return
				}
			}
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
		case "/ip/ipsec/key/rsa/generate-key":
			sent[".id"] = fmt.Sprintf("*F%d", len(f.menus["/ip/ipsec/key/rsa"]))
			f.menus["/ip/ipsec/key/rsa"] = append(f.menus["/ip/ipsec/key/rsa"], sent)
			reply(http.StatusOK, []MikrotikItem{})
			return
		case "/system/script/run":
			for _, item := range f.menus["/system/script"] {
				if item[".id"] != sent[".id"] {
					continue
				}
				count, _ := strconv.Atoi(item["run-count"])
				item["run-count"] = strconv.Itoa(count + 1) // One that fails counts, too.
				if wait, ok := strings.CutPrefix(item["source"], ":delay "); ok {
					took, _ := time.ParseDuration(wait)
					time.Sleep(took)
				}
				if message, failed := strings.CutPrefix(item["source"], ":error "); failed {
					reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": message})
					return
				}
				reply(http.StatusOK, []MikrotikItem{})
				return
			}
		case "/tool/sniffer/start", "/tool/sniffer/stop":
			reply(http.StatusOK, []MikrotikItem{})
			return
		case "/certificate/remove", "/file/remove":
			menu := strings.TrimSuffix(path, "/remove")
			which := cmp.Or(sent[".id"], sent["numbers"])
			left := slices.DeleteFunc(slices.Clone(f.menus[menu]),
				func(item MikrotikItem) bool { return item[".id"] == which || item[KeyName] == which })
			if len(left) == len(f.menus[menu]) {
				break // No such item.
			}
			f.menus[menu] = left
			reply(http.StatusOK, []MikrotikItem{})
			return
		}
	case http.MethodDelete:
		for i, item := range f.menus[menu] {
			if item[".id"] == id && !f.settings[menu] {
				if f.keeps != nil && f.keeps(menu, item) != "" {
					reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request", "detail": f.keeps(menu, item)})
					return
				}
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

// move does what RouterOS does (TestAccMoveItemsOfRouterOS): one item after another, until one that it cannot move. A
// destination that does not exist is the end of the menu.
func (f *fakeRouter) move(menu string, sent MikrotikItem) (message string) {
	place := func(id string) int {
		return slices.IndexFunc(f.menus[menu], func(i MikrotikItem) bool { return i[".id"] == id })
	}
	for _, id := range strings.Split(sent["numbers"], ",") {
		from, to := place(id), place(sent["destination"])
		switch {
		case from < 0:
			return "no such item (4)"
		case from == to:
			return "failure: can not move object before itself"
		case f.menus[menu][from][KeyDynamic] == "true" || to >= 0 && f.menus[menu][to][KeyDynamic] == "true":
			return "failure: cannot move builtin"
		}
		item := f.menus[menu][from]
		f.menus[menu] = slices.Delete(slices.Clone(f.menus[menu]), from, from+1)
		if to = place(sent["destination"]); to < 0 {
			to = len(f.menus[menu])
		}
		f.menus[menu] = slices.Insert(f.menus[menu], to, item)
		if f.moved != nil {
			f.moved(menu, f.menus[menu])
		}
	}
	return ""
}

// testFakeAPI serves the fake router over the API, too, and points the provider
// at that: a command is the request of REST that does the same.
func testFakeAPI(t *testing.T, f *fakeRouter) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go f.serveAPI(conn)
		}
	}()
	t.Setenv("ROS_HOSTURL", "api://"+l.Addr().String())
}

func (f *fakeRouter) serveAPI(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	in, out := bufio.NewReader(conn), proto.NewWriter(conn)
	send := func(words ...string) {
		out.BeginSentence()
		for _, word := range words {
			out.WriteWord(word)
		}
		_ = out.EndSentence()
	}
	for {
		words, err := readAPISentence(in)
		if err != nil {
			return
		}
		if len(words) == 0 || words[0] == "/login" {
			send("!done")
			continue
		}
		item, query, ordered := MikrotikItem{}, url.Values{}, []string(nil)
		for _, word := range words[1:] {
			if word[0] == '?' {
				ordered = append(ordered, word[1:])
			}
			k, v, _ := strings.Cut(strings.TrimPrefix(word[1:], "="), "=") // ?name=value, or ?=name=value
			if word[0] == '?' {
				query.Set(k, v)
			} else {
				item[k] = v
			}
		}
		i := strings.LastIndex(words[0], "/")
		menu, command := words[0][:i], words[0][i+1:]
		id := cmp.Or(item[".id"], item["numbers"])
		method, path := http.MethodPost, words[0]
		switch {
		case command == "print":
			method, path = http.MethodGet, menu+"?"+query.Encode()
		case command == "add":
			method, path = http.MethodPut, menu
		case command == "set" && id != "":
			method, path = http.MethodPatch, menu+"/"+id
		case command == "remove" && menu != "/certificate":
			method, path = http.MethodDelete, menu+"/"+id
		}
		body, _ := json.Marshal(item)
		if item[".proplist"] != "" { // As the client sends it over REST.
			method, path = http.MethodPost, words[0]
			body, _ = json.Marshal(map[string]any{".proplist": item[".proplist"], ".query": ordered})
		}
		w := httptest.NewRecorder()
		f.ServeHTTP(w, httptest.NewRequest(method, "/rest"+path, bytes.NewReader(body)))
		if w.Code >= http.StatusBadRequest {
			var failed struct{ Detail string }
			_ = json.Unmarshal(w.Body.Bytes(), &failed)
			send("!trap", "=message="+failed.Detail)
			send("!done")
			continue
		}
		if method == http.MethodPut {
			_ = json.Unmarshal(w.Body.Bytes(), &item)
			send("!done", "=ret="+item[".id"])
			continue
		}
		if command == "print" {
			var items []MikrotikItem
			if json.Unmarshal(w.Body.Bytes(), &items) != nil {
				items = []MikrotikItem{{}} // settings
				_ = json.Unmarshal(w.Body.Bytes(), &items[0])
			}
			for _, item := range items {
				words := []string{"!re"}
				for k, v := range item {
					words = append(words, "="+k+"="+v)
				}
				send(words...)
			}
		}
		send("!done")
	}
}

// print answers a print with .query and .proplist.
func (f *fakeRouter) print(menu string, body io.Reader) []MikrotikItem {
	var args struct {
		Query    []string `json:".query"`
		Proplist string   `json:".proplist"`
	}
	if err := json.NewDecoder(body).Decode(&args); err != nil {
		panic(err)
	}
	res := []MikrotikItem{}
	for _, item := range f.menus[menu] {
		item = maps.Clone(item)
		for k, v := range item { // It was sent yes, and RouterOS reports true.
			item[k] = yesNoAs(v)
		}
		if !queryFinds(item, args.Query) {
			continue
		}
		maps.DeleteFunc(item, func(k, _ string) bool {
			return args.Proplist != "" && !slices.Contains(strings.Split(args.Proplist, ","), k)
		})
		res = append(res, item)
	}
	return res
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
	before    func()
	provider  func(p *schema.Provider) // changes the provider
	broken    func(method, path string, item MikrotikItem) (ignore bool)
	byCommand bool // the change behind the back of Terraform is the one for RouterOS
	want      string
}{
	"a request without an answer": {
		lifecycle: lifecycleWifiSteering,
		before:    func() { lifecycleTimeout, hangPause = 5*time.Second, 100*time.Millisecond },
		broken: func(method, _ string, _ MikrotikItem) bool {
			if method == http.MethodPut {
				if created++; created == 2 {
					time.Sleep(7 * time.Second) // and then it adds the item
				}
			}
			return false
		},
		want: `RouterOS has not answered PUT /interface/wifi/steering within 5s: the test ended there.*it answers again after.*` +
			`removed \*\w+ of /interface/wifi/steering, which has all that the test sent`,
	},
	"a data source without a field": {
		lifecycle: lifecycleIpPool,
		own:       lifecycleOwn{replaced: why{"as in its own test": {"name"}}},
		before: func() {
			generatedDataSources["routeros_ip_pools"] = func() *schema.Resource {
				d := DatasourceIpPools()
				delete(d.Schema["pools"].Elem.(*schema.Resource).Schema, "ranges")
				return d
			}
		},
		want: `data source routeros_ip_pools: RouterOS reports ranges, which the data source neither has nor leaves out`,
	},
	"created without a value": {
		lifecycle: lifecycleWifiSteering,
		broken: func(method, _ string, item MikrotikItem) bool {
			if method == http.MethodPut {
				delete(item, "rrm")
			}
			return false
		},
		want: `Step 1/6.*RouterOS reports rrm = "" .*want "true": set to it`,
	},
	"changed without a value": {
		lifecycle: lifecycleWifiSteering,
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["neighbor-group"] == "lifecycle-a" {
				delete(item, "neighbor-group")
			}
			return false
		},
		want: `Step 2/6.*RouterOS reports neighbor-group = "lifecycle-b,lifecycle-a" .*want "lifecycle-a": set to it`,
	},
	"changed by hand, and not put back": {
		lifecycle: lifecycleWifiSteering,
		broken: func(method, _ string, _ MikrotikItem) bool {
			if method == http.MethodPatch {
				patches++
			}
			return method == http.MethodPatch && patches == 2
		},
		want: `Step 3/6.*RouterOS reports rrm = "true" .*want "false": set to it`,
	},
	"changed by hand on RouterOS, and not put back": {
		lifecycle: lifecycleWifiSteering,
		byCommand: true,
		broken: func(method, _ string, _ MikrotikItem) bool {
			if method == http.MethodPatch {
				patches++
			}
			return method == http.MethodPatch && patches == 2
		},
		want: `Step 3/6 error: .*steering.test: RouterOS reports comment = "lifecycle" .*want "lifecycle changed": set to it`,
	},
	"two items mixed up": {
		lifecycle: lifecycleWifiSteering,
		broken: func(method, _ string, item MikrotikItem) bool {
			if method == http.MethodPut && item["name"] == "lifecycle" {
				created++
				if created == 3 { // after the one of the minimal step, and the one of the test
					item["rrm"] = "no"
				}
			}
			return false
		},
		want: `Step 3/6.*wifi_steering.other: RouterOS reports rrm = "no" .*want "true": set to it`,
	},
	"another spelling is a change": {
		lifecycle: lifecycleWifiSteering,
		own:       lifecycleOwn{spelled: map[string]ownSpelling{"comment": {"Lifecycle changed", "a test"}}},
		want:      `Step 3/7.*plan was not empty`,
	},
	"a value of a newer release": {
		lifecycle: lifecycleWifiSteering,
		own: lifecycleOwn{from: []ownFrom{{release: "7.26", why: "a test",
			values: map[string]pair{"comment": {"new", "newer"}}}}},
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["comment"] == "newer" {
				item["comment"] = "refused"
			}
			return false
		},
		want: `Step 2/6.*RouterOS reports comment = "refused" .*want "newer": set to it`,
	},
	"left out and overwritten": {
		lifecycle: lifecycleWifiSteering,
		broken: func(method, _ string, item MikrotikItem) bool {
			if _, ok := item["comment"]; method == http.MethodPatch && ok && item["comment"] == "" {
				item["disabled"] = "true"
			}
			return false
		},
		want: `Step 6/6.*RouterOS reports disabled = "true" .*want "false": left out, and set to what a new item has`,
	},
	"left out and not cleared": {
		lifecycle: lifecycleWifiSteering,
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["comment"] == "" {
				delete(item, "comment")
			}
			return false
		},
		want: `Step 6/6.*RouterOS reports comment = "lifecycle changed" .*want no value`,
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
	"set by hand, and cleared": {
		lifecycle: lifecycleIpUpnp,
		broken: func(_, _ string, item MikrotikItem) bool {
			if _, set := item["show-dummy-rule"]; !set {
				item["show-dummy-rule"] = "no"
			}
			return false
		},
		want: `Step 1/1.*RouterOS reports show-dummy-rule = "no" .*set by hand`,
	},
	"cannot be cleared, and is": { // By a provider without the rule.
		lifecycle: lifecycleSystemLed,
		own: lifecycleOwn{
			untested: why{"not part of this": {"color", "modem_signal_threshold"}},
			required: why{"as in its test": {"type"}},
			values:   map[string]ownValue{"leds": {pair{[]string{"led1"}, []string{"led2"}}, "part of this"}},
		},
		before: func() {
			delete(neverCleared, "/system/leds")
			clearingWays["/system/leds"] = map[string][]string{"empty": {"leds"}}
		},
		broken: func(_, _ string, item MikrotikItem) bool {
			if item["leds"] == "" {
				delete(item, "leds")
			}
			return false
		},
		want: `RouterOS reports leds = ".+" .*want no value`,
	},
	"not in order": {
		lifecycle: orderedItems(),
		own:       lifecycleOwn{untested: untestedBut("routeros_wifi_access_list", "action", "comment")},
		broken: func(method, _ string, item MikrotikItem) bool {
			if method == http.MethodPut {
				delete(item, "place-before")
			}
			return false
		},
		want: `routeros_wifi_access_list.test is at 1 on the router, not before routeros_wifi_access_list.other at 0`,
	},
	"a VRF is renamed and turned off in one write": {
		lifecycle: lifecycleIpVrf,
		own: lifecycleOwn{config: ownConfig{why: "Bridges that the values name.", hcl: `
resource "routeros_interface_bridge" "a" {
  name = "lifecycle-a"
}
resource "routeros_interface_bridge" "b" {
  name = "lifecycle-b"
}
`}},
		provider: func(p *schema.Provider) {
			vrf := p.ResourcesMap["routeros_ip_vrf"]
			vrf.UpdateContext = DefaultUpdate(vrf.Schema)
		},
		want: `Step 3/6 error.*vrf name already exists`,
	},
	"imported another item": {
		lifecycle: lifecycleWifiSteering,
		provider:  importsLast("routeros_wifi_steering", "/interface/wifi/steering"),
		want:      `the import has another item: \*\w+, and the one of the test is \*\w+`,
	},
	// The steps before the import have no second item.
	"imported another item, after steps of its own": {
		lifecycle: lifecycleWifiSteering,
		own: lifecycleOwn{beforeImport: []ownStep{{
			why: "a step without the second item", values: map[string]any{"rrm": true},
		}}},
		provider: importsLast("routeros_wifi_steering", "/interface/wifi/steering"),
		want:     `the import has another item: \*\w+, and the one of the test is \*\w+`,
	},
	// engine_id, which only RouterOS sets, is the start of its name.
	"imported another value": {
		lifecycle: snmpEngine(),
		own:       lifecycleOwn{untested: untestedBut("routeros_snmp", "engine_id_suffix")},
		provider:  importsOther("routeros_snmp", "engine_id_suffix"),
		want:      `the import has another value: engine_id_suffix was \w+, and is changed-1`,
	},
	"imported another value of any other": {
		lifecycle: lifecycleWifiSteering,
		provider:  importsOther("routeros_wifi_steering", "comment"),
		want:      `ImportStateVerify attributes not equivalent.*"comment"`,
	},
	"imported another item, in an order": {
		lifecycle: orderedItems(),
		own:       lifecycleOwn{untested: untestedBut("routeros_wifi_access_list", "action", "comment")},
		provider:  importsLast("routeros_wifi_access_list", "/interface/wifi/access-list"),
		want:      `the import has another item: \*\w+, and the one of the test is \*\w+`,
	},
	"sent more than the configuration has": {
		lifecycle: lifecycleWifiSteering,
		provider: func(p *schema.Provider) {
			res := p.ResourcesMap["routeros_wifi_steering"]
			create := res.CreateContext
			res.CreateContext = func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
				if diags := create(ctx, d, m); diags.HasError() {
					return diags
				}
				url := &URL{Path: "/interface/wifi/steering/" + d.Id()}
				return diag.FromErr(m.(Client).SendRequest(crudUpdate, url, MikrotikItem{"wnm": "yes", "more": "x"}, nil))
			}
		},
		want: `the provider sent more = "x", which the configuration does not have`,
	},
	"changed another item": {
		lifecycle: lifecycleWifiSteering,
		provider: func(p *schema.Provider) {
			res := p.ResourcesMap["routeros_wifi_steering"]
			update := res.UpdateContext
			res.UpdateContext = func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
				id, err := lastItem("/interface/wifi/steering", m)
				if err != nil {
					return diag.FromErr(err)
				}
				own := d.Id()
				defer d.SetId(own)
				d.SetId(id)
				return update(ctx, d, m)
			}
		},
		want: `Step 3/`,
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
		want: `Step 4/8.*expected Replace, got action\(s\): \[update\]`,
	},
	"own check": {
		lifecycle: lifecycleWifiSteering,
		own: lifecycleOwn{beforeImport: []ownStep{{
			why:   "a check that fails",
			check: testCheckRouterItemAttr("routeros_wifi_steering.test", "/interface/wifi/steering", "rrm", "own"),
		}}},
		want: `Step 4/8.*RouterOS reports rrm = "no", want "own"`,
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

// importsLast makes the import take the last item of the menu, whatever it is asked for.
func importsLast(name, path string) func(*schema.Provider) {
	return func(p *schema.Provider) {
		p.ResourcesMap[name].Importer = &schema.ResourceImporter{
			StateContext: func(_ context.Context, d *schema.ResourceData, m any) ([]*schema.ResourceData, error) {
				id, err := lastItem(path, m)
				d.SetId(id)
				return []*schema.ResourceData{d}, err
			},
		}
	}
}

// importsOther makes an import have another value of an attribute than the router.
func importsOther(name, attribute string) func(*schema.Provider) {
	return func(p *schema.Provider) {
		res, imports := p.ResourcesMap[name], 0
		importer, read := res.Importer.StateContext, res.ReadContext
		importing := false
		res.Importer = &schema.ResourceImporter{
			StateContext: func(ctx context.Context, d *schema.ResourceData, m any) ([]*schema.ResourceData, error) {
				importing = true
				return importer(ctx, d, m)
			},
		}
		res.ReadContext = func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
			diags := read(ctx, d, m)
			if importing {
				importing = false
				imports++
				diags = append(diags, diag.FromErr(d.Set(attribute, fmt.Sprintf("changed-%d", imports)))...)
			}
			return diags
		}
	}
}

// snmpEngine is a test with an attribute that only RouterOS sets, engine_id. A function, as it
// is not the test of that resource.
func snmpEngine() lifecycle {
	return lifecycle{resource: "routeros_snmp", path: "/snmp", settings: true,
		values: map[string]pair{"engine_id_suffix": {"aa", "bb"}}}
}

// RouterOS changes on its own what only it sets, between the last step and the import.
func TestLifecycleImportReadOnly(t *testing.T) {
	if os.Getenv("TF_ACC") != "" {
		t.Skip("for the fake router")
	}
	if os.Getenv(envFakeProcess) != "" {
		testBreakProvider = importsOther("routeros_snmp", "engine_id")
	}
	testLifecycle(t, snmpEngine(), lifecycleOwn{untested: untestedBut("routeros_snmp", "engine_id_suffix")})
}

// Of every resource the import compares each attribute that a configuration can have.
func TestImportComparesArguments(t *testing.T) {
	for name, res := range Provider().ResourcesMap {
		readOnly := readOnlyNames(res.Schema, "")
		for attribute := range res.Schema {
			if settable(res.Schema, attribute) == slices.Contains(readOnly, attribute) && !reMetadataFields.MatchString(attribute) {
				t.Errorf("%s: %s: either a configuration can have it, or only RouterOS sets it", name, attribute)
			}
			before, after := map[string]string{attribute: "a"}, map[string]string{attribute: "b"}
			left := slices.ContainsFunc(readOnly, func(n string) bool { return strings.HasPrefix(attribute, n) })
			if settable(res.Schema, attribute) && left && importDifferences(before, after, readOnly) == nil {
				t.Errorf("%s: the import does not compare %s", name, attribute)
			}
		}
	}
	// In a block, and a list.
	if got := readOnlyNames(Provider().ResourcesMap["routeros_routing_bgp_connection"].Schema, ""); !slices.Contains(got, "local.0.default_address") {
		t.Errorf("not in %v: local.0.default_address", got)
	}
	before := map[string]string{"prefix": "a", "prefix_hint": "a", "prefix_lists.#": "0", "other": "a"}
	after := map[string]string{"prefix": "b", "prefix_hint": "b", "other": "b"}
	if err := importDifferences(before, after, []string{"prefix"}); err == nil || err.Error() != "the import has another value: prefix_hint was a, and is b" {
		t.Errorf("got %v", err)
	}
}

// lastItem is the ID of the item that was added last.
func lastItem(path string, m any) (string, error) {
	items, err := ReadItems(nil, path, m.(Client))
	if err != nil || len(*items) == 0 {
		return "", err
	}
	return (*items)[len(*items)-1][".id"], nil
}

// orderedItems is as small as the test of an ordered menu can be. A function, as it
// is not the test of that resource.
func orderedItems() lifecycle {
	return lifecycle{
		resource: "routeros_wifi_access_list",
		path:     "/interface/wifi/access-list",
		values:   map[string]pair{"action": {"accept", "reject"}, "comment": {"lifecycle", "lifecycle changed"}},
	}
}

// The state has no argument that the test never writes, and an import has what the router has.
func TestLifecycleImportsUntested(t *testing.T) {
	r, err := newLifecycleRun(t, lifecycleIpServiceWebserver, lifecycleOwn{untested: why{"x": {"rest_secure", "rest_plain"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range r.importSteps(t, nil) {
		for _, name := range []string{"rest_plain", "rest_secure"} {
			if !slices.Contains(step.ImportStateVerifyIgnore, name) {
				t.Errorf("the import compares %s", name)
			}
		}
		if slices.Contains(step.ImportStateVerifyIgnore, "acme_plain") {
			t.Error("the import does not compare acme_plain")
		}
	}
}

// untestedBut leaves out all the other arguments of a resource.
func untestedBut(resource string, names ...string) why {
	var others []string
	s := Provider().ResourcesMap[resource].Schema
	for name := range s {
		if settable(s, name) && name != KeyPlaceBefore && !slices.Contains(names, name) {
			others = append(others, name)
		}
	}
	return why{"not part of this": others}
}

// place_before needs no entry in the data.
func TestLifecycleOrder(t *testing.T) {
	testLifecycle(t, orderedItems(), lifecycleOwn{untested: untestedBut("routeros_wifi_access_list", "action", "comment")})
}

// What only some menus have, against the fake router alone: with TF_ACC the tests of
// these resources try it.
func TestLifecycleVariants(t *testing.T) {
	if os.Getenv("TF_ACC") != "" {
		t.Skip("for the fake router")
	}
	text := pair{"lifecycle", "lifecycle-changed"}
	for name, tt := range map[string]struct {
		resource, path string
		settings       bool
		values         map[string]pair
		own            lifecycleOwn
	}{
		"settings with a name": {"routeros_system_identity", "/system/identity", true, map[string]pair{"name": text}, lifecycleOwn{}},
		"one of two arguments": {"routeros_ip_dns_adlist", "/ip/dns/adlist", false,
			map[string]pair{"url": {"https://example.com/a", "https://example.com/b"}}, lifecycleOwn{}},
		// The second item has the name that the first one gets back.
		"a second item without a change by hand": {"routeros_wifi_steering", "/interface/wifi/steering", false,
			map[string]pair{"name": text, "comment": text}, lifecycleOwn{skip: map[lifecycleStep]string{stepDrift: "a test"}}},
		// The provider sends local.port and remote.port, which no configuration has.
		"defaults in a block": {"routeros_routing_bgp_connection", "/routing/bgp/connection", false, map[string]pair{
			"name": text, "as": {"65001", "65002"}, "instance": {"one", "two"},
			"local":  {map[string]any{"role": "ebgp"}, map[string]any{"role": "ibgp"}},
			"remote": {map[string]any{"address": "192.0.2.1"}, map[string]any{"address": "192.0.2.2"}},
		}, lifecycleOwn{required: why{"from RouterOS 7.20 on": {"instance"}}, untested: why{"not part of this": {"local.address", "local.port", "local.ttl",
			"remote.port", "remote.as", "remote.allowed_as", "remote.ttl"}}}},
		"another spelling, and a newer release": {"routeros_capsman_configuration", "/caps-man/configuration", false,
			map[string]pair{"name": text, "comment": text, "disconnect_timeout": {"1s", "1m30s"}}, lifecycleOwn{
				replaced: why{"a test": {"name"}},
				spelled:  map[string]ownSpelling{"disconnect_timeout": {"90s", "RouterOS writes it in minutes"}},
				from:     []ownFrom{{release: "7.26", why: "a test", values: map[string]pair{"comment": {"new", "newer"}}}}}},
	} {
		t.Run(name, func(t *testing.T) {
			others := untestedBut(tt.resource, slices.Collect(maps.Keys(tt.values))...)
			for why, names := range tt.own.untested {
				others[why] = append(others[why], names...)
			}
			tt.own.untested = others
			testLifecycle(t, lifecycle{resource: tt.resource, path: tt.path, settings: tt.settings, values: tt.values}, tt.own)
		})
	}
}

var (
	ignoreSet bool
	patches   int
	created   int
)

// The standard test fails when a step goes wrong. Each case runs in a process
// of its own, because a test cannot expect another one to fail.
func TestLifecycleFails(t *testing.T) {
	if name := os.Getenv(envFakeProcess); name != "" {
		b := brokenLifecycles[name]
		if b.before != nil {
			b.before()
		}
		testBreakProvider = b.provider
		r, err := newLifecycleRun(t, b.lifecycle, b.own)
		if err != nil {
			t.Fatal(err)
		}
		r.offline = true
		for _, version := range r.fakeVersions() {
			r.fake = testFakeRouter(t, r)
			r.fake.version, r.fake.broken = version, b.broken
			if b.byCommand {
				r.fake = nil
			}
			r.run(t)
		}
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

// What the router has to report for a list, for a reference in it, and for a block.
func TestLifecycleExpect(t *testing.T) {
	for _, tt := range []struct {
		resource string
		values   map[string]any
		want     map[string]string
	}{
		{"routeros_capsman_configuration", map[string]any{"channel": map[string]any{"config": ref{"x", "a"}, "frequency": "2412"}},
			map[string]string{"channel": "a", "channel.frequency": "2412"}},
		{"routeros_wifi_steering", map[string]any{"neighbor_group": ref{"[x, y]", "a,b"}}, map[string]string{"neighbor-group": "b,a"}},
	} {
		res := testAccProvider.ResourcesMap[tt.resource]
		r := &lifecycleRun{schema: res.Schema, field: routerOSField(res)}
		want := r.expectSet(tt.values)
		if len(want) != len(tt.want) {
			t.Errorf("%s: %v", tt.resource, want)
		}
		for field, value := range tt.want {
			if !want[field].matches(MikrotikItem{field: value}, field) {
				t.Errorf("%s: %s = %s does not match %v", tt.resource, field, value, want[field])
			}
		}
	}
}

// The fake router has to report an argument that RouterOS does not show, or nothing would tell
// that the provider sends it. What the provider never sends, no router has.
func TestLifecycleExpectNotReported(t *testing.T) {
	res := testAccProvider.ResourcesMap["routeros_system_script"]
	r := &lifecycleRun{schema: res.Schema, field: routerOSField(res), notReported: map[string]bool{"launch_trigger": true, "source": true}}
	for offline, want := range map[bool][]string{true: {"name", "source"}, false: {"name"}} {
		r.offline = offline
		got := slices.Sorted(maps.Keys(r.expectSet(map[string]any{"launch_trigger": "x", "name": "x", "source": "x"})))
		if !slices.Equal(got, want) {
			t.Errorf("offline %v: want %v, got %v", offline, want, got)
		}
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
	policyGroup := lifecycleIpIpsecPolicyGroup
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
		"by, with two values":     {steering(func(l *lifecycle) { l.settings, l.by = true, "name" }), lifecycleOwn{}, "by: name says which item"},
		"by, not a settings menu": {steering(func(l *lifecycle) { l.by, l.values["name"] = "name", pair{"a", "a"} }), lifecycleOwn{fixed: why{"x": {"name"}}}, "by: name says which item"},
		"own value, no reason":    {steering(same), lifecycleOwn{values: map[string]ownValue{"rrm": {pair: pair{false, true}}}}, "values: no reason for rrm"},
		"another type":            {steering(func(l *lifecycle) { l.values["rrm"] = pair{"yes", false} }), lifecycleOwn{}, "rrm is a TypeBool"},
		"unknown argument":        {steering(func(l *lifecycle) { l.values["x"] = pair{"a", "b"} }), lifecycleOwn{}, "values: no argument x"},
		"replaced, not in schema": {steering(same), lifecycleOwn{replaced: why{"x": {"rrm"}}}, "rrm: ForceNew is false"},
		"ForceNew, not replaced":  {lifecycleIpPool, lifecycleOwn{untested: why{"x": {"next_pool"}}}, "name: ForceNew is true"},
		"not reported":            {policyGroup, lifecycleOwn{untested: why{"x": {"interface"}}, notReported: why{"x": {"comment"}}}, ""},
		"not reported, no reason": {policyGroup, lifecycleOwn{untested: why{"x": {"interface"}}}, "comment: RouterOS takes it and does not report it"},
		"required anyway":         {steering(same), lifecycleOwn{required: why{"x": {"name"}}}, "required: name needs no entry"},
		"left out, and nothing else to change": {lifecycleIpUpnp, lifecycleOwn{
			values: map[string]ownValue{"allow_disable_external_interface": {pair{true, true}, "x"}, "enabled": {pair{true, true}, "x"}},
			fixed:  why{"x": {"allow_disable_external_interface", "enabled"}}, replaced: why{"x": {"show_dummy_rule"}}},
			"show_dummy_rule: ForceNew is false"},
		"skip without a reason":     {steering(same), lifecycleOwn{skip: map[lifecycleStep]string{stepImport: ""}}, `skip: no reason for "import"`},
		"skip of update alone":      {steering(same), lifecycleOwn{skip: map[lifecycleStep]string{stepUpdate: "x"}}, `skip: "left out" needs`},
		"skip of nothing":           {steering(same), lifecycleOwn{skip: map[lifecycleStep]string{"x": "y"}}, `skip: no step "x"`},
		"config without a reason":   {steering(same), lifecycleOwn{config: ownConfig{hcl: "x"}}, "config: no reason"},
		"before without a reason":   {steering(same), lifecycleOwn{before: []ownFunc{{run: noop}}}, "before and after: entry 1"},
		"after without a reason":    {steering(same), lifecycleOwn{after: []ownFunc{{run: noop}}}, "before and after: entry 1"},
		"step without a reason":     {steering(same), lifecycleOwn{beforeImport: []ownStep{{}}}, "beforeImport: no reason for step 1"},
		"from a release, no reason": {steering(same), lifecycleOwn{from: []ownFrom{{release: "7.26", values: map[string]pair{"rrm": {false, true}}}}}, "from: entry 1 has no reason"},
		"from no release":           {steering(same), lifecycleOwn{from: []ownFrom{{release: "new", why: "x", values: map[string]pair{"rrm": {false, true}}}}}, `from: "new" is no release`},
		"from releases in the wrong order": {steering(same), lifecycleOwn{from: []ownFrom{{release: "7.26", why: "x", values: map[string]pair{"rrm": {false, true}}},
			{release: "7.25", why: "x", values: map[string]pair{"rrm": {false, true}}}}}, `from: "7.25" is no release, or not after`},
		"from a release, one value": {steering(same), lifecycleOwn{from: []ownFrom{{release: "7.26", why: "x", values: map[string]pair{"rrm": {true, true}}}}}, "from: 7.26: rrm has two values"},
		"spelled without a reason":  {steering(same), lifecycleOwn{spelled: map[string]ownSpelling{"name": {as: "x"}}}, "spelled: no reason for name"},
		"default without a reason":  {steering(same), lifecycleOwn{defaults: map[string]ownSpelling{"rrm": {as: true}}}, "defaults: no reason for rrm"},
		"default after an unset":    {steering(same), lifecycleOwn{defaults: map[string]ownSpelling{"rrm": {true, "x"}}}, ""},
		"default as in the values":  {steering(same), lifecycleOwn{defaults: map[string]ownSpelling{"rrm": {false, "x"}}}, "defaults: rrm is the second value"},
		"default, and no unset":     {steering(same), lifecycleOwn{defaults: map[string]ownSpelling{"comment": {"x", "x"}}}, "defaults: a removal of comment is no unset"},
		"spelled as in the values":  {steering(same), lifecycleOwn{spelled: map[string]ownSpelling{"name": {"lifecycle-changed", "x"}}}, "spelled: name is written as"},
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

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// testRun is what one call of resource.Test got: the configurations of its steps.
type testRun struct {
	Test  string
	Steps []testStep
}

type testStep struct {
	Config string
	Fails  bool // The step expects an error: nothing says that its values reach a router.
	Import bool
}

// recorder is the file that is added to the tests, with what they call instead
// of resource.Test: it writes the configurations down and returns.
const recorder = `package routeros

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func recordTest(t *testing.T, c resource.TestCase) {
	type step struct {
		Config string
		Fails  bool
		Import bool
	}
	run := struct {
		Test  string
		Steps []step
	}{Test: t.Name()}
	for _, s := range c.Steps {
		run.Steps = append(run.Steps, step{s.Config, s.ExpectError != nil, s.ImportState})
	}
	b, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(os.Getenv("TEST_VALUES_FILE"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
}
`

// needRouter are tests that stop here without the answers of a real router
// before they write anything.
const needRouter = "^(TestAccUnsetCompletions|TestAccReadItems_specialCharacters)$"

// withoutTerraform are the tests that go through a table of fields with the
// client of the provider alone. What they write is no configuration, and they
// wait for values that never come here, so that they run apart, and once.
const withoutTerraform = "^TestAcc(UpdateKeepsOtherFields|RefusedValues|UnsettableFields|UnsettableFieldsDepending|" +
	"UpdateWithoutCompanions|ClearNeededFields|ClearFields)$"

var reTestCall = regexp.MustCompile(`\bresource\.(Test|ParallelTest|UnitTest)\b`)

// replaced are the helpers of the tests that ask the router
// for something. Here every test runs, once, whatever it needs.
var replaced = map[string]string{
	`var testNames = []string{"API", "REST"}`: `var testNames = []string{"REST"}`,

	"func testSetTransportEnv(t *testing.T, testName string) {":                        "return",
	"func testRequireRouterFile(t *testing.T, name string) {":                          "return",
	"func testAccPreCheck(t *testing.T) {":                                             "return",
	"func testRequireArch(t *testing.T, arch string) {":                                "return",
	"func testRequireDeviceMode(t *testing.T, feature string) {":                       "return",
	"func testRequireHardware(t *testing.T, feature string) {":                         "return",
	"func testRequireTestRouter(t *testing.T) {":                                       "return",
	"func testHasHardware(feature string) bool {":                                      "return true",
	"func testCheckTestRouter() error {":                                               "return nil",
	"func testRestoreItem(t *testing.T, path string, find []string, keys ...string) {": "return",
}

// capture runs the acceptance tests of the provider without Terraform and
// without a router, and returns the configurations that they would apply. It
// builds them with an overlay (go help build): no file of the repository
// changes. version is the RouterOS that the tests see.
func capture(root, version, run, skip string) ([]testRun, []write, error) {
	dir, err := os.MkdirTemp("", "test-values-")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	files, err := filepath.Glob(filepath.Join(root, "routeros", "*_test.go"))
	if err != nil || len(files) == 0 {
		return nil, nil, fmt.Errorf("no tests in %s: %v", root, err)
	}
	overlay := map[string]string{}
	put := func(file, src string) error {
		overlay[file] = filepath.Join(dir, filepath.Base(file))
		return os.WriteFile(overlay[file], []byte(src), 0o600)
	}
	found := map[string]int{}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, err
		}
		src := reTestCall.ReplaceAllString(string(b), "recordTest")
		for old, with := range replaced {
			if !strings.Contains(src, old) {
				continue
			}
			found[old]++
			if strings.HasSuffix(old, "{") {
				with = old + "\n\tif true {\n\t\t" + with + "\n\t}"
			}
			src = strings.Replace(src, old, with, 1)
		}
		if err := put(file, src); err != nil {
			return nil, nil, err
		}
	}
	for old := range replaced {
		if found[old] != 1 {
			return nil, nil, fmt.Errorf("%d tests have %q", found[old], old)
		}
	}
	if err := put(filepath.Join(root, "routeros", "zz_record_test.go"), recorder); err != nil {
		return nil, nil, err
	}
	b, err := json.Marshal(map[string]any{"Replace": overlay})
	if err != nil {
		return nil, nil, err
	}
	overlayFile, out := filepath.Join(dir, "overlay.json"), filepath.Join(dir, "steps.jsonl")
	if err := os.WriteFile(overlayFile, b, 0o600); err != nil {
		return nil, nil, err
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	router := &emptyRouter{version: version}
	srv := &http.Server{Handler: router}
	go func() { _ = srv.Serve(l) }()
	defer func() { _ = srv.Close() }()

	cmd := exec.Command("go", "test", "-overlay="+overlayFile, "-vet=off", "-count=1", "-v", "-run="+run, "-skip="+skip, "./routeros")
	cmd.Dir = root
	for _, env := range os.Environ() {
		// Nothing of a real router: the tests see only the server above.
		if !strings.HasPrefix(env, "ROS_") && !strings.HasPrefix(env, "MIKROTIK_") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	cmd.Env = append(cmd.Env, "TF_ACC=1", "TEST_VALUES_FILE="+out, "ROS_HOSTURL=http://"+l.Addr().String(),
		"ROS_USERNAME=admin", "ROS_VERSION="+version, "ROS_TEST_API_PORT=1", "ROS_TEST_ALL_PAIRS=1",
		"ROS_TEST_CONTAINER_FILE=container.tar", "ROS_TEST_INTERNET=1")
	log, runErr := cmd.CombinedOutput()
	if _, err := os.Stat(out); errors.Is(err, fs.ErrNotExist) && len(router.writes) > 0 {
		return nil, router.writes, nil // No test with Terraform among them.
	}
	f, err := os.Open(out)
	if err != nil {
		return nil, nil, fmt.Errorf("the tests wrote nothing: %v\n%s", runErr, log)
	}
	defer func() { _ = f.Close() }()
	// A test that asks the router about something else may fail or skip here;
	// what it had applied until then is in the file.
	for _, m := range regexp.MustCompile(`(?m)^\s*--- (FAIL|SKIP): (\S+)`).FindAllStringSubmatch(string(log), -1) {
		fmt.Fprintf(os.Stderr, "%s: %s %s\n", version, m[1], m[2])
	}
	if file := os.Getenv("TEST_VALUES_LOG"); file != "" {
		_ = os.WriteFile(file, log, 0o600)
	}
	if strings.Contains(string(log), "panic: ") {
		return nil, nil, fmt.Errorf("a test panicked:\n%s", log)
	}

	var runs []testRun
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 64<<20)
	for lines.Scan() {
		var r testRun
		if err := json.Unmarshal(lines.Bytes(), &r); err != nil {
			return nil, nil, err
		}
		runs = append(runs, r)
	}
	return runs, router.writes, lines.Err()
}

// write is one argument that a test sent to the router without Terraform.
type write struct{ Path, Field, Value string }

// emptyRouter answers what the tests ask outside of Terraform: every menu has
// one item, and takes everything.
type emptyRouter struct {
	version string
	mu      sync.Mutex
	writes  []write
}

func (e *emptyRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	item := map[string]string{".id": "*1", "name": "ether1", "default-name": "ether1", "disabled": "false", "leds": "led1"}
	if r.Method != http.MethodGet && r.Method != http.MethodDelete {
		sent := map[string]string{}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		path := strings.TrimPrefix(r.URL.Path, "/rest")
		if i := strings.LastIndex(path, "/"); path[i+1:] == "set" || strings.HasPrefix(path[i+1:], "*") {
			path = path[:i]
		}
		e.mu.Lock()
		for k, v := range sent {
			e.writes = append(e.writes, write{path, k, v})
		}
		e.mu.Unlock()
	}
	switch {
	case r.URL.Path == "/rest/system/resource":
		_ = json.NewEncoder(w).Encode(map[string]string{"version": e.version + " (stable)", "board-name": "CHR", "architecture-name": "x86_64"})
	case r.URL.Path == "/rest/system/package":
		var packages []map[string]string
		for _, name := range []string{"calea", "container", "dude", "gps", "iot", "lora", "openflow", "routeros", "ups", "user-manager",
			"wifi-qcom", "wifi-qcom-ac", "wireless", "zerotier"} {
			packages = append(packages, map[string]string{".id": "*1", "name": name, "disabled": "false", "version": e.version})
		}
		_ = json.NewEncoder(w).Encode(packages)
	case r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode([]map[string]string{item})
	case r.Method == http.MethodPut:
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(item)
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	default:
		_ = json.NewEncoder(w).Encode([]map[string]string{})
	}
}

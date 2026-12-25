package routeros

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// fakeQueueTypes is /queue/type of a RouterOS with the rules of CAKE as measured
// on 7.25.3: a scheme sets the other values and wins over them, and none is not
// reported. The tests with it need Terraform and no router.
type fakeQueueTypes struct {
	mu    sync.Mutex
	items map[string]MikrotikItem
	last  int
	sent  []string // the updates
}

func (f *fakeQueueTypes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	path := strings.TrimPrefix(r.URL.Path, "/rest")
	if path == "/system/resource" {
		reply(http.StatusOK, MikrotikItem{"version": "7.25.3 (stable)"})
		return
	}
	id := strings.Trim(strings.TrimPrefix(path, "/queue/type"), "/")
	if !strings.HasPrefix(path, "/queue/type") {
		reply(http.StatusNotFound, map[string]any{"error": 404, "message": "Not Found"})
		return
	}
	if id == "" {
		id = r.URL.Query().Get(".id")
	}
	switch r.Method {
	case http.MethodGet:
		res := []MikrotikItem{}
		for _, item := range f.items {
			if name := r.URL.Query().Get("name"); (id == "" || item[".id"] == id) && (name == "" || item["name"] == name) {
				res = append(res, f.reported(item))
			}
		}
		reply(http.StatusOK, res)
	case http.MethodDelete:
		delete(f.items, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		sent := MikrotikItem{}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			reply(http.StatusBadRequest, map[string]any{"error": 400, "detail": err.Error()})
			return
		}
		for _, k := range []string{"cake-atm", "cake-rtt-scheme"} {
			if v, ok := sent[k]; ok && v == "" {
				reply(http.StatusBadRequest, map[string]any{"error": 400, "message": "Bad Request",
					"detail": "input does not match any value of " + k})
				return
			}
		}
		item, ok := f.items[id]
		if !ok {
			f.last++
			id = fmt.Sprintf("*%d", f.last)
			item = MikrotikItem{".id": id, "default": "false", "cake-rtt": "100ms", "cake-overhead": "0", "codel-target": "5ms",
				"fq-codel-target": "5ms", "fq-codel-ecn": "true", "pcq-rate": "0"}
		} else {
			f.sent = append(f.sent, fmt.Sprint(sent))
		}
		maps.Copy(item, sent)
		if v, ok := sent["cake-rtt"]; ok {
			item["cake-rtt"] = map[string]string{"0.05": "50ms", "100": "1m40s", "1500ms": "1s500ms", "1000us": "1ms"}[v]
			if item["cake-rtt"] == "" {
				item["cake-rtt"] = v // as RouterOS writes it
			}
		}
		if rtt := map[string]string{"lan": "1ms", "metro": "10ms"}[item["cake-rtt-scheme"]]; rtt != "" {
			item["cake-rtt"] = rtt
		}
		switch item["cake-overhead-scheme"] {
		case "pppoa-vcmux":
			item["cake-atm"], item["cake-overhead"], item["cake-mpu"] = "atm", "10", "0"
		case "docsis":
			item["cake-atm"], item["cake-overhead"], item["cake-mpu"] = "none", "18", "64"
		case "pppoe-ptm":
			item["cake-atm"], item["cake-overhead"], item["cake-mpu"] = "ptm", "30", "0"
		}
		f.items[id] = item
		reply(http.StatusOK, f.reported(item))
	}
}

func (f *fakeQueueTypes) reported(item MikrotikItem) MikrotikItem {
	res := MikrotikItem{}
	for k, v := range item {
		// The values of the other kinds are kept, and not reported.
		for _, kind := range []string{"cake", "codel", "fq-codel", "pcq"} {
			if strings.HasPrefix(k, kind+"-") && item["kind"] != kind {
				v = ""
			}
		}
		if v == "" || v == "none" || k == "cake-mpu" && v == "0" {
			continue
		}
		if b, ok := map[string]string{"yes": "true", "no": "false"}[v]; ok {
			v = b
		}
		res[k] = v
	}
	return res
}

func TestQueueTypeTerraform(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("needs terraform")
	}
	// The value is not known before the apply when it changes.
	unknown := func(attr, value string) string {
		return fmt.Sprintf("%s = terraform_data.v.output\n}\nresource \"terraform_data\" \"v\" {\n  input = %q", attr, value)
	}
	t.Run("steps on a router", func(t *testing.T) {
		fake := testFakeQueueTypes(t)
		defer func() { t.Log(strings.Join(fake.sent, "\n")) }()
		testUnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: queueTypeSchemeSteps()})
	})
	// RouterOS does not report cake-mpu when it is 0: a value removed outside Terraform is set again.
	t.Run("cake_mpu changed on the router", func(t *testing.T) {
		fake := testFakeQueueTypes(t)
		config := providerConfig + `
resource "routeros_queue_type" "test" {
  name     = "test"
  kind     = "cake"
  cake_mpu = 70
}`
		mpu := func(*terraform.State) error {
			for _, item := range fake.items {
				if item["cake-mpu"] != "70" {
					return fmt.Errorf("cake-mpu = %q on the router", item["cake-mpu"])
				}
			}
			return nil
		}
		testUnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{
			{Config: config, Check: mpu},
			{
				PreConfig: func() {
					for _, item := range fake.items {
						item["cake-mpu"] = "0"
					}
				},
				Config: config,
				Check:  mpu,
			},
		}})
	})
	for attr, steps := range queueTypeHiddenSchemeSteps(t) {
		t.Run("hidden scheme/"+attr, func(t *testing.T) {
			testFakeQueueTypes(t)
			testUnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: steps})
		})
	}
	for _, c := range []struct {
		name  string
		steps []string
	}{
		{"rtt none", []string{"cake_rtt = \"50ms\"\n cake_rtt_scheme = \"none\"", "cake_rtt = \"60ms\"\n cake_rtt_scheme = \"none\""}},
		{"atm none", []string{`cake_atm = "none"`, "cake_atm = \"none\"\n cake_nat = true"}},
		{"overhead scheme to atm none", []string{`cake_overhead_scheme = "docsis"`, `cake_atm = "none"`, `cake_overhead_scheme = "pppoa-vcmux"`, `cake_atm = "none"`}},
		{"atm none left out with another change", []string{`cake_atm = "none"`, `cake_nat = true`}},
		{"times", []string{`cake_rtt = "0.05"`, `cake_rtt = "50ms"`, `cake_rtt = "100"`, `cake_rtt = "1500ms"`, `cake_rtt = "1000us"`}},
		{"kind", []string{`cake_rtt_scheme = "lan"`, `kind = "codel"`, `cake_rtt = "50ms"`, `kind = "codel"`, `cake_nat = true`}},
		{"kind, overhead scheme", []string{`cake_overhead_scheme = "docsis"`, `kind = "codel"`, `cake_overhead = 5`, `cake_overhead_scheme = "docsis"`,
			`kind = "codel"`, `cake_nat = true`}},
		{"unknown rtt scheme", []string{unknown("cake_rtt_scheme", "lan"), unknown("cake_rtt_scheme", "metro"), unknown("cake_rtt_scheme", "none")}},
		{"unknown overhead scheme", []string{unknown("cake_overhead_scheme", "docsis"), unknown("cake_overhead_scheme", "pppoa-vcmux")}},
		{"first unknown scheme", []string{`cake_nat = true`, unknown("cake_overhead_scheme", "docsis")}},
		{"unknown kind", []string{unknown("kind", "cake"), unknown("kind", "codel"), unknown("kind", "cake")}},
		{"rtt scheme", []string{`cake_rtt_scheme = "lan"`, `cake_rtt_scheme = "metro"`, `cake_rtt = "50ms"`, `cake_rtt_scheme = "none"`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			testQueueTypeSteps(t, "", c.steps)
		})
	}
	// Each value in the name of another resource, whose plan has to hold in the apply.
	uses := func(attrs ...string) (others string) {
		for _, attr := range attrs {
			others += fmt.Sprintf(`
resource "routeros_queue_type" "%[1]s" {
  name = "%[1]s-${coalesce(routeros_queue_type.test.%[1]s, "x")}"
  kind = "pcq"
}
`, attr)
		}
		return others
	}
	values := []string{"cake_rtt", "cake_atm", "cake_mpu", "cake_overhead"}
	t.Run("used by others", func(t *testing.T) {
		testQueueTypeSteps(t, uses(append(values, "cake_rtt_scheme")...), []string{
			"cake_rtt_scheme = \"lan\"\n cake_overhead_scheme = \"pppoa-vcmux\"",
			"cake_rtt_scheme = \"metro\"\n cake_overhead_scheme = \"docsis\"",
			`cake_rtt = "50ms"`, `cake_atm = "none"`, `cake_nat = true`, `cake_overhead_scheme = "pppoa-vcmux"`,
			"cake_atm = \"none\"\n cake_rtt_scheme = \"none\"", `cake_wash = true`})
	})
	t.Run("used by others, another kind", func(t *testing.T) {
		testQueueTypeSteps(t, uses(values...), []string{"cake_rtt = \"50ms\"\n cake_overhead_scheme = \"pppoa-vcmux\"",
			`cake_overhead_scheme = "docsis"`, `kind = "codel"`, `cake_nat = true`})
	})
}

// testFakeQueueTypes starts the fake router and has the provider use it.
func testFakeQueueTypes(t *testing.T) *fakeQueueTypes {
	// The settings of a test router must not get to this one.
	for _, v := range os.Environ() {
		if name, _, _ := strings.Cut(v, "="); strings.HasPrefix(name, "ROS_") || strings.HasPrefix(name, "MIKROTIK_") {
			t.Setenv(name, "") // restored after the test
			os.Unsetenv(name)
		}
	}
	fake := &fakeQueueTypes{items: map[string]MikrotikItem{}}
	server := httptest.NewTLSServer(fake)
	t.Cleanup(server.Close)
	for name, v := range map[string]string{"HOSTURL": server.URL, "USERNAME": "u", "PASSWORD": "p", "INSECURE": "true"} {
		t.Setenv("ROS_"+name, v)
	}
	return fake
}

func testQueueTypeSteps(t *testing.T, other string, attrs []string) {
	testFakeQueueTypes(t)
	var steps []resource.TestStep
	for _, a := range attrs {
		if !strings.HasPrefix(a, "kind") {
			a = "kind = \"cake\"\n  " + a
		}
		steps = append(steps, resource.TestStep{Config: fmt.Sprintf(`%s
resource "routeros_queue_type" "test" {
  name = "test"
  %s
}
%s`, providerConfig, a, other)})
	}
	testUnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: steps})
}

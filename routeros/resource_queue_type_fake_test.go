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
)

// fakeQueueTypes is /queue/type of a RouterOS with the rules of CAKE as measured
// on 7.25.3: a scheme sets the other values and wins over them, and none is not
// reported. The tests with it need Terraform and no router.
type fakeQueueTypes struct {
	mu    sync.Mutex
	items map[string]MikrotikItem
	last  int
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
			item = MikrotikItem{".id": id, "default": "false", "cake-rtt": "100ms", "cake-overhead": "0"}
		}
		maps.Copy(item, sent)
		if rtt := map[string]string{"lan": "1ms", "metro": "10ms"}[item["cake-rtt-scheme"]]; rtt != "" {
			item["cake-rtt"] = rtt
		}
		switch item["cake-overhead-scheme"] {
		case "pppoa-vcmux":
			item["cake-atm"], item["cake-overhead"], item["cake-mpu"] = "atm", "10", "0"
		case "docsis":
			item["cake-atm"], item["cake-overhead"], item["cake-mpu"] = "none", "18", "64"
		}
		f.items[id] = item
		reply(http.StatusOK, f.reported(item))
	}
}

func (f *fakeQueueTypes) reported(item MikrotikItem) MikrotikItem {
	res := MikrotikItem{}
	for k, v := range item {
		if strings.HasPrefix(k, "cake-") && (item["kind"] != "cake" || v == "none" || v == "" || k == "cake-mpu" && v == "0") {
			continue
		}
		res[k] = v
	}
	return res
}

func TestQueueTypeTerraform(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("needs terraform")
	}
	for _, c := range []struct {
		name  string
		steps []string
	}{
		{"rtt none", []string{"cake_rtt = \"50ms\"\n cake_rtt_scheme = \"none\"", "cake_rtt = \"60ms\"\n cake_rtt_scheme = \"none\""}},
		{"atm none", []string{`cake_atm = "none"`, "cake_atm = \"none\"\n cake_nat = true"}},
		{"overhead scheme to atm none", []string{`cake_overhead_scheme = "docsis"`, `cake_atm = "none"`, `cake_overhead_scheme = "pppoa-vcmux"`, `cake_atm = "none"`}},
		{"rtt scheme", []string{`cake_rtt_scheme = "lan"`, `cake_rtt_scheme = "metro"`, `cake_rtt = "50ms"`, `cake_rtt_scheme = "none"`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			testQueueTypeSteps(t, "", c.steps)
		})
	}
	for _, attr := range []string{"cake_rtt", "cake_atm", "cake_rtt_scheme"} {
		t.Run("dependent/"+attr, func(t *testing.T) {
			testQueueTypeSteps(t, fmt.Sprintf(`
resource "routeros_queue_type" "other" {
  name = "other-${coalesce(routeros_queue_type.test.%s, "x")}"
  kind = "pcq"
}`, attr), []string{"cake_rtt_scheme = \"lan\"\n cake_overhead_scheme = \"pppoa-vcmux\"", "cake_rtt_scheme = \"metro\"\n cake_overhead_scheme = \"docsis\"",
				`cake_rtt = "50ms"`, `cake_atm = "none"`, `cake_overhead_scheme = "pppoa-vcmux"`, "cake_atm = \"none\"\n cake_rtt_scheme = \"none\""})
		})
	}
}

func testQueueTypeSteps(t *testing.T, other string, attrs []string) {
	// The settings of a test router must not get to this one.
	for _, v := range os.Environ() {
		if name, _, _ := strings.Cut(v, "="); strings.HasPrefix(name, "ROS_") || strings.HasPrefix(name, "MIKROTIK_") {
			t.Setenv(name, "") // restored after the test
			os.Unsetenv(name)
		}
	}
	server := httptest.NewTLSServer(&fakeQueueTypes{items: map[string]MikrotikItem{}})
	t.Cleanup(server.Close)
	var steps []resource.TestStep
	for _, a := range attrs {
		steps = append(steps, resource.TestStep{Config: fmt.Sprintf(`
provider "routeros" {
  hosturl  = "%s"
  username = "u"
  password = "p"
  insecure = true
}
resource "routeros_queue_type" "test" {
  name = "test"
  kind = "cake"
  %s
}
%s`, server.URL, a, other)})
	}
	resource.UnitTest(t, resource.TestCase{ProviderFactories: testAccProviderFactories, Steps: steps})
}

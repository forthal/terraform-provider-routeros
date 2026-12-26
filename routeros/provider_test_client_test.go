package routeros

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The checks work before a step has configured testAccProvider, as in the first test of a
// run whose first step has a released provider. Without a router they fail, and with them
// only that test.
func TestChecksWithoutProvider(t *testing.T) {
	defer func(p any) { testAccProvider.SetMeta(p) }(testAccProvider.Meta())
	testAccProvider.SetMeta(nil)

	const address, path = "routeros_ip_pool.test", "/ip/pool"
	pool := func(id string) *terraform.State {
		return &terraform.State{Modules: []*terraform.ModuleState{{Path: []string{"root"}, Resources: map[string]*terraform.ResourceState{
			address: {Type: "routeros_ip_pool", Primary: &terraform.InstanceState{ID: id}},
		}}}}
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycle{path: path}})
	f.menus[path] = []MikrotikItem{{".id": "*1", "name": "a"}}
	exists := testCheckResourceExists(address, path, nil)
	destroyed := testCheckResourceDestroy(path, "routeros_ip_pool")
	check := func(t *testing.T) {
		t.Helper()
		for _, tt := range []struct {
			name, id string
			check    resource.TestCheckFunc
			want     string
		}{
			{"there", "*1", exists, ""},
			{"gone", "*2", exists, "resource not found"},
			{"still there", "*1", destroyed, "has been found"},
			{"destroyed", "*2", destroyed, ""},
		} {
			if err := tt.check(pool(tt.id)); err == nil && tt.want != "" || err != nil && (tt.want == "" || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
			}
		}
	}
	t.Run("REST", check)
	t.Run("API", func(t *testing.T) {
		testFakeAPI(t, f)
		check(t)
	})
	t.Run("no router", func(t *testing.T) {
		gone := httptest.NewServer(http.NotFoundHandler())
		gone.Close()
		t.Setenv("ROS_HOSTURL", gone.URL)
		for name, c := range map[string]resource.TestCheckFunc{"exists": exists, "destroyed": destroyed} {
			if err := c(pool("*1")); err == nil || !strings.Contains(err.Error(), "connecting to the router of the test") {
				t.Errorf("%s: %v, want an error about the connection", name, err)
			}
		}
	})
}

// Every test gets its client from testProviderClient: the one of the provider is nil
// until a step has used it, and a panic takes the results of the other tests away.
func TestChecksUseProviderClient(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if file != "provider_test.go" && file != "provider_test_client_test.go" && strings.Contains(string(src), "testAccProvider.Meta()") {
			t.Errorf("%s: testAccProvider.Meta() is nil before the first step: use testProviderClient", file)
		}
	}
}

package routeros

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// routeros_version takes a version as RouterOS prints it, also of a testing
// release; one that cannot be read is an error, which used to end the provider.
func TestNewClient_routerosVersion(t *testing.T) {
	// NewClient sets the global RouterOSVersion, which acceptance tests
	// running at the same time read.
	if os.Getenv("TF_ACC") != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	setTestRouterOSVersion(t, "")
	for _, tt := range []struct{ version, want string }{
		{"7.26", "7.26"},
		{"7.25.3", "7.25.3"},
		{"7.26rc2", "7.26"},
		{"7.26beta1", "7.26"},
		{"7.25.3 (stable)", "7.25.3"},
		{"7", "7"},
		{"0.0", ""},
		{"7,26", ""},
		{"v7.26", ""},
		{"stable", ""},
	} {
		// With routeros_version set, NewClient does not connect to the router.
		d := schema.TestResourceDataRaw(t, Provider().Schema, map[string]interface{}{
			"hosturl":          "https://127.0.0.1:1",
			"username":         "admin",
			"password":         "",
			"insecure":         true,
			"routeros_version": tt.version,
		})
		_, diags := NewClient(context.Background(), d)
		if tt.want == "" {
			if !diags.HasError() || !strings.Contains(diags[0].Summary, tt.version) {
				t.Errorf("%q: got %v, want an error that names it", tt.version, diags)
			}
			continue
		}
		if diags.HasError() {
			t.Errorf("%q: %v", tt.version, diags)
		}
		if RouterOSVersion != tt.want || !routerOSVersionSet {
			t.Errorf("%q: RouterOSVersion = %q, set %v, want %q", tt.version, RouterOSVersion, routerOSVersionSet, tt.want)
		}
		// Serialization reads the version: it must not end the process. 7 is
		// 7.0, which had the older name.
		want := "available-from"
		if tt.want == "7" {
			want = ""
		}
		if got := AttributeDrift(RouterOSVersion, "/ip/service")["address"]; got != want {
			t.Errorf("%q: address is sent as %q, want %q", tt.version, got, want)
		}
	}
	if got := AttributeDrift("7.26rc2", "/ip/service"); len(got) != 0 {
		t.Errorf("a version that is not numeric: %v", got)
	}
}

package routeros

import (
	"context"
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// The REST client uses the proxy environment variables (HTTP_PROXY,
// HTTPS_PROXY, NO_PROXY) only when proxy_from_environment asks for them.
func TestRestClientProxyFromEnvironment(t *testing.T) {
	// NewClient sets the global RouterOSVersion, which acceptance tests
	// running at the same time read.
	if os.Getenv("TF_ACC") != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)

	cases := []struct {
		name      string
		attribute interface{} // nil leaves proxy_from_environment out
		env       string      // ROS_PROXY_FROM_ENVIRONMENT
		want      bool
	}{
		{"default", nil, "", false},
		{"false", false, "", false},
		{"true", true, "", true},
		{"env", nil, "true", true},
		{"attribute over env", false, "true", false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ROS_PROXY_FROM_ENVIRONMENT", c.env)

			// With routeros_version set, NewClient does not connect to the router.
			raw := map[string]interface{}{
				"hosturl":          "https://127.0.0.1:1",
				"username":         "admin",
				"password":         "",
				"insecure":         true,
				"routeros_version": "7.25.3",
			}
			if c.attribute != nil {
				raw["proxy_from_environment"] = c.attribute
			}
			d := schema.TestResourceDataRaw(t, Provider().Schema, raw)

			cl, diags := NewClient(context.Background(), d)
			if diags.HasError() {
				t.Fatalf("NewClient: %v", diags)
			}
			rest, ok := cl.(*RestClient)
			if !ok {
				t.Fatalf("NewClient returned %T, want *RestClient", cl)
			}
			tr, ok := rest.Client.Transport.(*http.Transport)
			if !ok {
				t.Fatalf("REST transport is %T, want *http.Transport", rest.Client.Transport)
			}

			got := tr.Proxy != nil
			if got && reflect.ValueOf(tr.Proxy).Pointer() != reflect.ValueOf(http.ProxyFromEnvironment).Pointer() {
				t.Fatal("REST transport uses a proxy function other than http.ProxyFromEnvironment")
			}
			if got != c.want {
				t.Fatalf("REST transport uses the environment proxy: %v, want %v", got, c.want)
			}
		})
	}
}

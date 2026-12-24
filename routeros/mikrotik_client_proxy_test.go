package routeros

import (
	"context"
	"net/http"
	"os"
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
			t.Setenv("ROS_BULK_READ_REFRESH", "") // it puts another client around the one below
			setProxyEnv(t, "http://proxy.example:3128")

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

			got := testRestProxy(t, tr, "https://router.example/rest/system/resource")
			want := ""
			if c.want {
				want = "http://proxy.example:3128"
			}
			if got != want {
				t.Fatalf("proxy %q, want %q", got, want)
			}
			// Loopback addresses never go through the proxy.
			if got := testRestProxy(t, tr, "https://127.0.0.1/rest/system/resource"); got != "" {
				t.Fatalf("proxy %q for a loopback address", got)
			}
		})
	}
}

// setProxyEnv points the proxy variables, in both cases, at proxy.
func setProxyEnv(t *testing.T, proxy string) {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		t.Setenv(k, proxy)
	}
	for _, k := range []string{"NO_PROXY", "no_proxy", "REQUEST_METHOD"} {
		t.Setenv(k, "")
	}
}

// testRestProxy returns the proxy the transport uses for rawURL, or "".
func testRestProxy(t *testing.T, tr *http.Transport, rawURL string) string {
	if tr.Proxy == nil {
		return ""
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	u, err := tr.Proxy(req)
	if err != nil {
		t.Fatal(err)
	}
	if u == nil {
		return ""
	}
	return u.String()
}

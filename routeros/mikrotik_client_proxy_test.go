package routeros

import (
	"context"
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// The REST client builds its own transport for the TLS settings; it has to
// keep the proxy settings of http.DefaultTransport (HTTP_PROXY, HTTPS_PROXY,
// NO_PROXY).
func TestRestClientProxyFromEnvironment(t *testing.T) {
	// NewClient sets the global RouterOSVersion, which acceptance tests
	// running at the same time read.
	if os.Getenv("TF_ACC") != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)

	// With routeros_version set, NewClient does not connect to the router.
	d := schema.TestResourceDataRaw(t, Provider().Schema, map[string]interface{}{
		"hosturl":          "https://127.0.0.1:1",
		"username":         "admin",
		"password":         "",
		"insecure":         true,
		"routeros_version": "7.25.3",
	})

	c, diags := NewClient(context.Background(), d)
	if diags.HasError() {
		t.Fatalf("NewClient: %v", diags)
	}
	rest, ok := c.(*RestClient)
	if !ok {
		t.Fatalf("NewClient returned %T, want *RestClient", c)
	}
	tr, ok := rest.Client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("REST transport is %T, want *http.Transport", rest.Client.Transport)
	}
	if tr.Proxy == nil ||
		reflect.ValueOf(tr.Proxy).Pointer() != reflect.ValueOf(http.ProxyFromEnvironment).Pointer() {
		t.Fatal("REST transport does not use http.ProxyFromEnvironment")
	}
}

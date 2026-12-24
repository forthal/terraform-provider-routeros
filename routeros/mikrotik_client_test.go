package routeros

import (
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// testNewClient configures the provider with the attributes, without the settings of the environment that change the client.
func testNewClient(t *testing.T, attrs map[string]interface{}) (Client, diag.Diagnostics) {
	t.Helper()
	// NewClient sets the global RouterOSVersion, which acceptance tests running at the same time read.
	if os.Getenv("TF_ACC") != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	setTestRouterOSVersion(t, "")
	testNoTLSEnv(t)
	raw := map[string]interface{}{"username": "admin", "password": "secret"}
	for k, v := range attrs {
		raw[k] = v
	}
	c, diags := NewClient(context.Background(), schema.TestResourceDataRaw(t, Provider().Schema, raw))
	client, _ := c.(Client)
	return client, diags
}

func testNoTLSEnv(t *testing.T) {
	for _, name := range []string{"ROS_INSECURE", "MIKROTIK_INSECURE", "ROS_CA_CERTIFICATE", "MIKROTIK_CA_CERTIFICATE",
		"ROS_TLS_FINGERPRINT", "ROS_VERSION", "ROS_BULK_READ_REFRESH"} {
		t.Setenv(name, "")
	}
}

// A redirect is an error, and nothing is sent to where it leads: a write became a GET, which "worked", and the login
// went to another port of the host.
func TestRestRedirectIsAnError(t *testing.T) {
	var reached atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		_, _ = io.WriteString(w, `[{".id":"*1","name":"old"}]`)
	}))
	defer target.Close()

	for _, code := range []int{301, 302, 303, 307, 308} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+r.URL.Path, code)
		}))
		c, diags := testNewClient(t, map[string]interface{}{"hosturl": srv.URL, "routeros_version": "7.25.3"})
		if diags.HasError() {
			t.Fatal(diags)
		}
		for method, name := range restMethodName {
			item := MikrotikItem{"name": "new"}
			if method == crudRead {
				item = nil
			}
			err := c.SendRequest(method, &URL{Path: "/interface/vlan/*1"}, item, nil)
			if err == nil || !strings.Contains(err.Error(), target.URL+"/rest/interface/vlan/*1") ||
				!strings.Contains(err.Error(), "set hosturl") || !strings.Contains(err.Error(), name) {
				t.Errorf("%d for %s: error %v", code, name, err)
			}
		}
		srv.Close()
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("%d requests went where a redirect led", n)
	}
}

// The error says which hosturl to use, but advises none that sends the login without TLS or that cannot be told.
func TestRestRedirectAdvice(t *testing.T) {
	for location, want := range map[string]string{
		"https://router.example/rest/ip/pool":                `hosturl = "https://router.example"`,
		"https://router.example:8443/lab/rest/ip/pool":       `hosturl = "https://router.example:8443/lab"`,
		"https://user:p4ss@router.example/rest/ip/pool?k=p4": `hosturl = "https://router.example"`,
		"http://router.example/rest/ip/pool":                 "",
		"https://router.example/login":                       "",
		"":                                                   "",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if location != "" {
				w.Header().Set("Location", location)
			}
			w.WriteHeader(http.StatusFound)
		}))
		c, diags := testNewClient(t, map[string]interface{}{"hosturl": srv.URL, "routeros_version": "7.25.3"})
		if diags.HasError() {
			t.Fatal(diags)
		}
		err := c.SendRequest(crudCreate, &URL{Path: "/ip/pool"}, MikrotikItem{"name": "a"}, nil)
		srv.Close()
		if err == nil {
			t.Errorf("%q: no error", location)
			continue
		}
		if !strings.Contains(err.Error(), want) || want == "" && strings.Contains(err.Error(), "hosturl =") {
			t.Errorf("%q: error %v, want the advice %q", location, err, want)
		}
		if strings.Contains(err.Error(), "p4") {
			t.Errorf("%q: the error has a secret: %v", location, err)
		}
	}
}

// net/http shows a target it cannot parse as it is.
func TestRestRedirectInvalidTarget(t *testing.T) {
	for _, location := range []string{"https://admin:p4ss@router.example:port/rest/ip/pool", "https://admin:p4%ss@router.example/",
		"https://admin:p4ss@[router/?k=p4ss", "https://admin:p4ss@router.example/\x01"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusMovedPermanently)
		}))
		_, diags := testNewClient(t, map[string]interface{}{"hosturl": srv.URL})
		srv.Close()
		text := fmt.Sprint(diags)
		if !diags.HasError() || !strings.Contains(text, "a redirect to an address that is not valid: set hosturl") {
			t.Errorf("%q: diagnostics %v", location, diags)
		}
		if strings.Contains(text, "p4") || strings.Contains(text, "router.example") {
			t.Errorf("%q: the error has the target: %v", location, diags)
		}
	}
}

// 300 and 304 are errors, too, but do not lead to another address.
func TestRestNoRedirect(t *testing.T) {
	for _, code := range []int{http.StatusMultipleChoices, http.StatusNotModified} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		_, diags := testNewClient(t, map[string]interface{}{"hosturl": srv.URL})
		srv.Close()
		if !diags.HasError() || !strings.Contains(diags[0].Summary, fmt.Sprintf("%d (%s)", code, http.StatusText(code))) ||
			!strings.Contains(diags[0].Summary, "set hosturl") || strings.Contains(diags[0].Summary, "redirect") {
			t.Errorf("%d: diagnostics %v", code, diags)
		}
	}
}

// A redirect of the first request, the one for the version, is an error of the provider.
func TestNewClientRedirect(t *testing.T) {
	srv := httptest.NewServer(http.RedirectHandler("https://router.example/rest/system/resource", http.StatusMovedPermanently))
	defer srv.Close()
	_, diags := testNewClient(t, map[string]interface{}{"hosturl": srv.URL})
	if !diags.HasError() || !strings.Contains(diags[0].Summary, `hosturl = "https://router.example"`) {
		t.Errorf("diagnostics %v", diags)
	}
}

func TestCACertificateFile(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"version":"7.25.3 (stable)"}`)
	}))
	defer srv.Close()
	file := func(name, content string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	der := srv.Certificate().Raw
	good := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	for name, tt := range map[string]struct {
		content string
		ok      bool
	}{
		"good.pem":  {good, true},
		"chain.pem": {good + good, true},
		"empty.pem": {"", false},
		"text.pem":  {"not a certificate", false},
		"key.pem":   {string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("key")})), false},
		"ca.der":    {string(der), false},
	} {
		path := file(name, tt.content)
		// With routeros_version nothing connects, so only the check of the file can fail.
		_, diags := testNewClient(t, map[string]interface{}{"hosturl": srv.URL, "ca_certificate": path, "routeros_version": "7.25.3"})
		if tt.ok && diags.HasError() || !tt.ok && (!diags.HasError() || !strings.Contains(diags[0].Summary, path)) {
			t.Errorf("%s: diagnostics %v, want ok %v", name, diags, tt.ok)
		}
	}
	if _, diags := testNewClient(t, map[string]interface{}{"hosturl": srv.URL, "ca_certificate": file("ca.pem", good)}); diags.HasError() {
		t.Errorf("connecting with the CA file: %v", diags)
	}
}

// A hosturl with another scheme is an error with the ones there are. It ended the provider with a panic.
func TestHostURLUnknownScheme(t *testing.T) {
	for _, hosturl := range []string{"ftp://router", "ssh://router:22", "httpss://router", "rest://router/rest",
		"ftp://admin:p4ss@router", "p4ss://admin@router"} {
		c, diags := testNewClient(t, map[string]interface{}{"hosturl": hosturl, "routeros_version": "7.25.3"})
		if c != nil || !diags.HasError() {
			t.Errorf("%s: no error", hosturl)
			continue
		}
		text := diags[0].Summary + diags[0].Detail
		for _, scheme := range []string{"https://", "http://", "apis://", "api://"} {
			if !strings.Contains(diags[0].Summary, " "+scheme) {
				t.Errorf("%s: the error does not have %s: %s", hosturl, scheme, text)
			}
		}
		if strings.Contains(hosturl, "@") {
			if strings.Contains(text, "p4ss") || strings.Contains(text, "admin") {
				t.Errorf("the error has the login: %s", text)
			}
		} else if !strings.Contains(text, "'"+hosturl+"'") {
			t.Errorf("%s: the error does not have the address: %s", hosturl, text)
		}
	}
	for _, hosturl := range []string{"router", "HTTPS://router", "http://router"} {
		if _, diags := testNewClient(t, map[string]interface{}{"hosturl": hosturl, "routeros_version": "7.25.3"}); diags.HasError() {
			t.Errorf("%s: %v", hosturl, diags)
		}
	}
}

package routeros

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3/proto"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// tlsRouter answers the request for the version over REST and over the API, both with TLS and the same certificate.
type tlsRouter struct {
	rest     *httptest.Server
	apis     string       // host:port
	requests atomic.Int32 // what got through TLS, a login of the API included
}

// testTLSRouter starts one with the certificate, or with the one of httptest.
func testTLSRouter(t *testing.T, cert ...tls.Certificate) *tlsRouter {
	r := &tlsRouter{}
	r.rest = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.requests.Add(1)
		_, _ = io.WriteString(w, `{"version":"7.25.3 (stable)"}`)
	}))
	r.rest.Config.ErrorLog = log.New(io.Discard, "", 0) // of the refused handshakes
	r.rest.TLS = &tls.Config{Certificates: cert}
	r.rest.StartTLS()
	t.Cleanup(r.rest.Close)

	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: r.rest.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	r.apis = l.Addr().String()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go r.serveAPI(conn)
		}
	}()
	return r
}

func (r *tlsRouter) serveAPI(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	in, out := proto.NewReader(conn), proto.NewWriter(conn)
	for {
		sentence, err := in.ReadSentence()
		if err != nil {
			return
		}
		r.requests.Add(1)
		if sentence.Word == "/system/resource/print" {
			out.BeginSentence()
			out.WriteWord("!re")
			out.WriteWord("=version=7.25.3 (stable)")
			if out.EndSentence() != nil {
				return
			}
		}
		out.BeginSentence()
		out.WriteWord("!done")
		if out.EndSentence() != nil {
			return
		}
	}
}

func testFingerprint(der []byte) string { return fmt.Sprintf("%x", sha256.Sum256(der)) }

// withColons writes a fingerprint as openssl does.
func withColons(fingerprint string) string {
	return strings.TrimSuffix(regexp.MustCompile(`..`).ReplaceAllString(strings.ToUpper(fingerprint), "$0:"), ":")
}

// With tls_fingerprint the provider talks only to the server with that certificate, although nothing vouches for it.
func TestTLSFingerprint(t *testing.T) {
	r := testTLSRouter(t)
	good := testFingerprint(r.rest.Certificate().Raw)
	wrong := testFingerprint([]byte("another certificate"))
	for _, hosturl := range []string{r.rest.URL, "apis://" + r.apis} {
		for _, fingerprint := range []string{good, strings.ToUpper(good), withColons(good)} {
			if _, diags := testNewClient(t, map[string]interface{}{"hosturl": hosturl, "tls_fingerprint": fingerprint}); diags.HasError() {
				t.Errorf("%s with %s: %v", hosturl, fingerprint, diags)
			}
		}

		before := r.requests.Load()
		_, diags := testNewClient(t, map[string]interface{}{"hosturl": hosturl, "tls_fingerprint": wrong})
		if !diags.HasError() || !strings.Contains(diags[0].Summary, good) || !strings.Contains(diags[0].Summary, wrong) {
			t.Errorf("%s with the wrong fingerprint: %v", hosturl, diags)
		}
		// Without it the certificate is unknown, as before.
		if _, diags := testNewClient(t, map[string]interface{}{"hosturl": hosturl}); !diags.HasError() {
			t.Errorf("%s without tls_fingerprint: connected", hosturl)
		}
		if n := r.requests.Load() - before; n != 0 {
			t.Errorf("%s: %d requests, with the login, went to a server with another certificate", hosturl, n)
		}
	}
}

// The certificate of the server is the first one it sends, the one it has the key of. Anybody can send the certificate
// of the router after it.
func TestTLSFingerprintInTheChain(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	foreign, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	router := testTLSRouter(t).rest.Certificate().Raw
	r := testTLSRouter(t, tls.Certificate{Certificate: [][]byte{foreign, router}, PrivateKey: key})
	for _, hosturl := range []string{r.rest.URL, "apis://" + r.apis} {
		_, diags := testNewClient(t, map[string]interface{}{"hosturl": hosturl, "tls_fingerprint": testFingerprint(router)})
		if !diags.HasError() || !strings.Contains(diags[0].Summary, testFingerprint(foreign)) {
			t.Errorf("%s: diagnostics %v", hosturl, diags)
		}
	}
	if n := r.requests.Load(); n != 0 {
		t.Errorf("%d requests, with the login, went to a server with another certificate", n)
	}
}

// A tls_fingerprint that is not known in the plan yet, or "", does not turn the check off, not even where
// ROS_TLS_FINGERPRINT is set.
func TestTLSFingerprintUnknownOrEmpty(t *testing.T) {
	r := testTLSRouter(t)
	plain := httptest.NewServer(r.rest.Config.Handler)
	defer plain.Close()
	host := strings.TrimPrefix(plain.URL, "http://")
	const notYet, empty = "tls_fingerprint is not known yet", `tls_fingerprint is ""`

	configure := func(fingerprint cty.Value, attrs map[string]cty.Value) diag.Diagnostics {
		setTestRouterOSVersion(t, "")
		p := Provider()
		block := schema.InternalMap(p.Schema).CoreConfigSchema()
		values := map[string]cty.Value{}
		for name, ty := range block.ImpliedType().AttributeTypes() {
			values[name] = cty.NullVal(ty)
		}
		values["username"], values["password"] = cty.StringVal("admin"), cty.StringVal("secret")
		values["tls_fingerprint"] = fingerprint
		for k, v := range attrs {
			values[k] = v
		}
		// As the SDK does for a request of Terraform.
		config := terraform.NewResourceConfigShimmed(cty.ObjectVal(values), block)
		config.CtyValue = cty.ObjectVal(values)
		return p.Configure(context.Background(), config)
	}
	unknown := cty.UnknownVal(cty.String)
	url := func(s string) map[string]cty.Value { return map[string]cty.Value{"hosturl": cty.StringVal(s)} }

	for _, env := range []string{"", testFingerprint(r.rest.Certificate().Raw)} {
		testNoTLSEnv(t)
		t.Setenv("ROS_TLS_FINGERPRINT", env)
		for name, tt := range map[string]struct {
			fingerprint cty.Value
			attrs       map[string]cty.Value
			want        string // in the error; "" for none
		}{
			"unknown, https":    {unknown, url(r.rest.URL), notYet},
			"unknown, apis":     {unknown, url("apis://" + r.apis), notYet},
			"unknown, http":     {unknown, url(plain.URL), "use https://"},
			"unknown, api":      {unknown, url("api://" + host), "use apis://"},
			"unknown, insecure": {unknown, map[string]cty.Value{"hosturl": cty.StringVal(r.rest.URL), "insecure": cty.True}, "mutually exclusive"},
			"empty, https":      {cty.StringVal(""), url(r.rest.URL), empty},
			"empty, http":       {cty.StringVal(""), url(plain.URL), empty},
			// The router is created in the same run: the plan needs no connection.
			"unknown, no connection": {unknown, map[string]cty.Value{"hosturl": unknown, "routeros_version": cty.StringVal("7.25.3")}, ""},
		} {
			diags := configure(tt.fingerprint, tt.attrs)
			if diags.HasError() != (tt.want != "") || !strings.Contains(fmt.Sprint(diags), tt.want) {
				t.Errorf("%s, with ROS_TLS_FINGERPRINT %q: diagnostics %v, want %q", name, env, diags, tt.want)
			}
		}
	}
	if n := r.requests.Load(); n != 0 {
		t.Errorf("%d requests, with the login, went to the server", n)
	}

	// null is the same as no attribute: the one of the environment counts.
	if diags := configure(cty.NullVal(cty.String), url(r.rest.URL)); diags.HasError() {
		t.Errorf("null: %v", diags)
	}
	t.Setenv("ROS_TLS_FINGERPRINT", "")
	if diags := configure(cty.NullVal(cty.String), url(plain.URL)); diags.HasError() {
		t.Errorf("null without the environment: %v", diags)
	}
}

func TestTLSFingerprintSettings(t *testing.T) {
	good := testFingerprint([]byte("a certificate"))
	for name, tt := range map[string]struct {
		attrs map[string]interface{}
		want  string // in the error; "" for none
	}{
		"https":          {map[string]interface{}{"hosturl": "https://127.0.0.1:1"}, ""},
		"no scheme":      {map[string]interface{}{"hosturl": "127.0.0.1:1"}, ""},
		"insecure":       {map[string]interface{}{"insecure": true}, "mutually exclusive"},
		"ca_certificate": {map[string]interface{}{"ca_certificate": "ca.pem"}, "mutually exclusive"},
		"http":           {map[string]interface{}{"hosturl": "http://127.0.0.1:1"}, "use https://"},
		"api":            {map[string]interface{}{"hosturl": "api://127.0.0.1:1"}, "use apis://"},
		"too short":      {map[string]interface{}{"tls_fingerprint": good[2:]}, "not a SHA-256 fingerprint"},
		"SHA-1":          {map[string]interface{}{"tls_fingerprint": good[:40]}, "not a SHA-256 fingerprint"},
		"no hex":         {map[string]interface{}{"tls_fingerprint": "xy" + good[2:]}, "not a SHA-256 fingerprint"},
		"a colon astray": {map[string]interface{}{"tls_fingerprint": good[:1] + ":" + good[1:]}, "not a SHA-256 fingerprint"},
	} {
		attrs := map[string]interface{}{"hosturl": "https://127.0.0.1:1", "tls_fingerprint": good, "routeros_version": "7.25.3"}
		for k, v := range tt.attrs {
			attrs[k] = v
		}
		_, diags := testNewClient(t, attrs)
		if tt.want == "" && diags.HasError() ||
			tt.want != "" && (!diags.HasError() || !strings.Contains(diags[0].Summary, tt.want)) {
			t.Errorf("%s: diagnostics %v, want %q", name, diags, tt.want)
		}
	}

	// Both from the environment.
	testNoTLSEnv(t)
	t.Setenv("ROS_TLS_FINGERPRINT", good)
	t.Setenv("ROS_INSECURE", "true")
	d := schema.TestResourceDataRaw(t, Provider().Schema, map[string]interface{}{
		"hosturl": "https://127.0.0.1:1", "username": "admin", "routeros_version": "7.25.3"})
	if _, diags := NewClient(context.Background(), d); !diags.HasError() {
		t.Error("ROS_TLS_FINGERPRINT and ROS_INSECURE together")
	}
}

// The fingerprint is compared for a resumed session, too, for which the server sends no certificate.
func TestTLSFingerprintResumedSession(t *testing.T) {
	r := testTLSRouter(t)
	cache := tls.NewLRUClientSessionCache(1)
	connect := func(fingerprint string) (resumed bool, err error) {
		conf := &tls.Config{ClientSessionCache: cache, ServerName: "router", MaxVersion: tls.VersionTLS12}
		if err := pinCertificate(conf, fingerprint); err != nil {
			t.Fatal(err)
		}
		verify := conf.VerifyConnection
		conf.VerifyConnection = func(state tls.ConnectionState) error {
			resumed = state.DidResume
			return verify(state)
		}
		conn, err := tls.Dial("tcp", r.apis, conf)
		if err == nil {
			_ = conn.Close()
		}
		return resumed, err
	}
	good := testFingerprint(r.rest.Certificate().Raw)
	if _, err := connect(good); err != nil {
		t.Fatal(err)
	}
	if resumed, err := connect(good); err != nil || !resumed {
		t.Fatalf("the second connection: resumed %v, error %v", resumed, err)
	}
	if resumed, err := connect(testFingerprint([]byte("another certificate"))); err == nil || !resumed {
		t.Errorf("a resumed session with the wrong fingerprint: resumed %v, error %v", resumed, err)
	}
}

// The fingerprint RouterOS shows for the certificate of a service is the one tls_fingerprint takes.
func TestAccProviderTLSFingerprint(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	testAccPreCheck(t)
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			service := map[string]string{"REST": "www-ssl", "API": "api-ssl"}[name]
			fingerprint := testServiceFingerprint(t, c, service)
			closeClient()

			testNoTLSEnv(t)
			config := func(fingerprint string) string {
				return fmt.Sprintf(`
provider "routeros" {
  tls_fingerprint = %q
}

data "routeros_system_resource" "test" {}
`, fingerprint)
			}
			resource.Test(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					// Not the last step: the destroy at the end uses the configuration of that one.
					{
						Config:      config(testFingerprint([]byte("another certificate"))),
						ExpectError: regexp.MustCompile(`tls_fingerprint`),
					},
					{
						Config: config(fingerprint),
						Check:  resource.TestCheckResourceAttrSet("data.routeros_system_resource.test", "version"),
					},
					{
						Config: config(withColons(fingerprint)),
						Check:  resource.TestCheckResourceAttrSet("data.routeros_system_resource.test", "version"),
					},
				},
			})
		})
	}
}

// testServiceFingerprint returns the fingerprint RouterOS shows for the certificate of an /ip/service.
func testServiceFingerprint(t *testing.T, c Client, service string) string {
	services, err := PrintItems("/ip/service", []string{"name=" + service}, nil, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range services {
		if s["certificate"] == "" || s["certificate"] == "none" {
			continue
		}
		certs, err := ReadItemsFiltered([]string{"name=" + s["certificate"]}, "/certificate", c)
		if err != nil {
			t.Fatal(err)
		}
		if len(*certs) == 1 {
			return (*certs)[0]["fingerprint"]
		}
	}
	t.Fatalf("no certificate of the service %s: %v", service, services)
	return ""
}

package routeros

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"maps"
	"math/big"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	testSystemCertificatesImportAddress = "routeros_system_certificate.external"

	// The passphrase of the key is 11111111. The tabs test routeros_x509.
	testImportCertificate = `	-----BEGIN CERTIFICATE-----
	MIIBlTCCATugAwIBAgIINLsws71B5zIwCgYIKoZIzj0EAwIwHzEdMBsGA1UEAwwU
	RXh0ZXJuYWwgQ2VydGlmaWNhdGUwHhcNMjQwNTE3MjEyOTUzWhcNMjUwNTE3MjEy
	OTUzWjAfMR0wGwYDVQQDDBRFeHRlcm5hbCBDZXJ0aWZpY2F0ZTBZMBMGByqGSM49
	AgEGCCqGSM49AwEHA0IABKE1g0Qj4ujIold9tklu2z4BUu/K7xDFF5YmedtOfJyM
	1/80APNboqn71y4m4XNE1JNtQuR2bSZPHVrzODkR16ujYTBfMA8GA1UdEwEB/wQF
	MAMBAf8wDgYDVR0PAQH/BAQDAgG2MB0GA1UdJQQWMBQGCCsGAQUFBwMBBggrBgEF
	BQcDAjAdBgNVHQ4EFgQUNXd5bvluIV9YAhGc5yMHc6OzXpMwCgYIKoZIzj0EAwID
	SAAwRQIhAODte/qS6CE30cvnQpxP/ObWBPIPZnHtkFHIIC1AOSXwAiBGCGQE+aJY
	W72Rw0Y1ckvlt6sU0urkzGuj5wxVF/gSYA==
	-----END CERTIFICATE-----`
	testImportKey = `-----BEGIN ENCRYPTED PRIVATE KEY-----
MIHeMEkGCSqGSIb3DQEFDTA8MBsGCSqGSIb3DQEFDDAOBAiy/wEW6/MglgICCAAw
HQYJYIZIAWUDBAEqBBD6v8dLA2FjPn62Xz57pcu9BIGQhclivPw1eC2b14ea58Tw
nzDdbYN6/yUiMqapW2xZaT7ZFnbEai4n9/utgtEDnfKHlZvZj2kRhvYoWrvTkt/W
1mkd5d/runsn+B5GO+CMHFHh4t41WMpZysmg+iP8FiiehOQEsWyEZFaedxfYYtSL
Sk+abxJ+NMQoh+S5d73niu1CO8uqQjOd8BoSOurURsOh
-----END ENCRYPTED PRIVATE KEY-----`
)

func TestAccSystemCertificatesTest_import(t *testing.T) {
	// ROS 7.12.x does not return IDs for created files.

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			var externalCrt MikrotikItem

			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/certificate", "routeros_system_certificate"),
				Steps: []resource.TestStep{
					{
						Config: testAccSystemCertificatesImportConfig(),
						// RouterOS deletes imported files, so the routeros_file
						// resources are planned for creation again.
						ExpectNonEmptyPlan: true,
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testSystemCertificatesImportAddress),
							// external_crt
							testCheckResourceExists("routeros_system_certificate.external", "/certificate", &externalCrt),
							testCheckMikrotikItemAttr("routeros_system_certificate.external", &externalCrt, "name", "external.crt"),
							resource.TestCheckResourceAttr("routeros_system_certificate.external", "name", "external.crt"),
							resource.TestCheckResourceAttr("routeros_system_certificate.external", "common_name", "External Certificate"),
							resource.TestCheckResourceAttr("routeros_system_certificate.external", "private_key", "true"),
						),
					},
				},
			})

		})
	}
}

func testAccSystemCertificatesImportConfig() string {
	return providerConfig + `
data "routeros_x509" "cert" {
	data = <<EOT
` + testImportCertificate + `
EOT
}

resource "routeros_file" "key" {
	name     = "external.key"
	contents = <<EOT
` + testImportKey + `
EOT
}  

resource "routeros_file" "cert" {
	name     = "external.crt"
	contents = data.routeros_x509.cert.pem
}  

resource "routeros_system_certificate" "external" {
	name        = "external.crt"
	common_name = data.routeros_x509.cert.common_name
	import {
		cert_file_name  = routeros_file.cert.name
		key_file_name   = routeros_file.key.name
		passphrase      = "11111111"
	}
	depends_on = [routeros_file.key, routeros_file.cert]
}
`
}

// testImportedCertificatePEM is testImportCertificate as a file has it.
var testImportedCertificatePEM = strings.ReplaceAll(testImportCertificate, "\t", "")

// An import from cert_file_content and key_file_content sets trust_store and
// trusted in the same apply, so the plan after it is empty, and leaves no
// temporary file.
func TestAccSystemCertificatesTest_importContent(t *testing.T) {
	for _, name := range testNames {
		for _, tt := range []struct{ setting, attr, value, changed, changedValue string }{
			{`trust_store = ["www"]`, "trust-store", "www", `trust_store = ["fetch"]`, "fetch"},
			{`trusted = false`, "trusted", "false", `trusted = true`, "true"},
		} {
			t.Run(name+"/"+tt.attr, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy("/certificate", "routeros_system_certificate"),
					Steps: []resource.TestStep{
						{
							Config: testAccSystemCertificatesImportContentConfig(tt.setting),
							Check: resource.ComposeTestCheckFunc(
								resource.TestCheckResourceAttr("routeros_system_certificate.content", "private_key", "true"),
								testCheckRouterItemValues("routeros_system_certificate.content", "/certificate", tt.attr, tt.value),
								testCheckNoTemporaryFile,
							),
						},
						{
							Config: testAccSystemCertificatesImportContentConfig(tt.changed),
							Check: testCheckRouterItemValues("routeros_system_certificate.content", "/certificate", tt.attr,
								tt.changedValue),
						},
					},
				})
			})
		}
	}
}

// A failed import leaves no temporary file either: the one with the private
// key stayed on the router. The certificate stays with the trust settings of
// the configuration, and its id is in the state.
func TestAccSystemCertificatesTest_importFails(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	for _, name := range testNames {
		for _, tt := range []struct {
			name, cert string
			imported   bool // the certificate is
		}{
			{"certificate", "not a certificate", false},
			// The passphrase of the key is wrong. RouterOS may take such a file and import nothing from it.
			{"key", testImportedCertificatePEM, true},
		} {
			t.Run(name+"/"+tt.name, func(t *testing.T) {
				testAccPreCheck(t)
				testSetTransportEnv(t, name)
				c, closeClient, err := testRouterClient()
				if err != nil {
					t.Fatal(err)
				}
				defer closeClient()
				defer testRemoveCertificate(t, c, "web")

				d, diags := testCertImport(t, c, map[string]interface{}{
					"cert_file_content": tt.cert, "key_file_content": testImportKey, "passphrase": "wrong",
				})
				t.Logf("the import returned %v", diags)
				if !diags.HasError() {
					t.Error("the import did not fail")
				}
				if text := fmt.Sprint(diags); strings.Contains(text, "PRIVATE KEY") {
					t.Error("the error has the private key")
				}
				if (d.Id() != "") != tt.imported {
					t.Errorf("id %q in the state", d.Id())
				}
				if d.Id() != "" {
					certs, err := ReadItems(&ItemId{Id, d.Id()}, "/certificate", c)
					if err != nil {
						t.Error(err)
					} else if len(*certs) != 1 || BoolFromMikrotikJSON((*certs)[0]["trusted"]) {
						t.Errorf("certificates %v, want one with trusted = false", *certs)
					}
				}
				if err := checkNoTemporaryFile(c); err != nil {
					t.Error(err)
				}
			})
		}
	}
}

// An import does not take over a certificate that has the name already.
func TestAccSystemCertificatesTest_importNameTaken(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			defer closeClient()
			defer testRemoveCertificate(t, c, "web")

			block := map[string]interface{}{"cert_file_content": testImportedCertificatePEM}
			first, diags := testCertImport(t, c, block)
			if diags.HasError() {
				t.Fatal(diags)
			}
			second, diags := testCertImport(t, c, block)
			if !diags.HasError() || second.Id() != "" {
				t.Errorf("id %q, diagnostics %v, want an error", second.Id(), diags)
			}
			certs, err := certificates(c)
			if err != nil {
				t.Fatal(err)
			}
			if certs[first.Id()].name != "web" {
				t.Errorf("the first certificate %s is gone: %v", first.Id(), certs)
			}
		})
	}
}

type testCertificate struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// newTestCertificate returns a new certificate with its key. Without an issuer it is self-signed.
func newTestCertificate(name string, authority bool, issuer *testCertificate) *testCertificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		panic(err)
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(24 * time.Hour),
		BasicConstraintsValid: true, IsCA: authority}
	if authority {
		template.KeyUsage = x509.KeyUsageCertSign | x509.KeyUsageCRLSign
	}
	parent, signer := template, key
	if issuer != nil {
		parent, signer = issuer.cert, issuer.key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, key.Public(), signer)
	if err != nil {
		panic(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		panic(err)
	}
	return &testCertificate{cert, key}
}

func (c *testCertificate) pem() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.cert.Raw}))
}

func (c *testCertificate) keyPEM() string {
	der, err := x509.MarshalPKCS8PrivateKey(c.key)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// testCertificatePEM returns a new self-signed certificate and its key.
func testCertificatePEM(name string) (cert, key string) {
	c := newTestCertificate(name, false, nil)
	return c.pem(), c.keyPEM()
}

// What RouterOS takes without an error, although it does not do what the block says.
func TestAccSystemCertificatesTest_importSilent(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			defer closeClient()
			defer testRemoveCertificate(t, c, "web")
			defer testRemoveCertificate(t, c, "web-other")
			first, _ := testCertificatePEM("first")
			second, secondKey := testCertificatePEM("second")
			before, err := certificates(c)
			if err != nil {
				t.Fatal(err)
			}
			unchanged := func(what string, d *schema.ResourceData, want string, diags diag.Diagnostics) {
				t.Helper()
				if !diags.HasError() || d.Id() != "" || !strings.Contains(diags[0].Summary, want) {
					t.Errorf("%s: id %q, diagnostics %v", what, d.Id(), diags)
				}
				if after, err := certificates(c); err != nil || !maps.Equal(before, after) {
					t.Errorf("%s: certificates %v (%v), want %v", what, after, err, before)
				}
			}

			d, diags := testCertImport(t, c, map[string]interface{}{"cert_file_content": first + second})
			unchanged("two certificates in a file", d, "has 2 certificates that are not on the router", diags)

			testImportFile(t, c, "web-other", first)
			if before, err = certificates(c); err != nil {
				t.Fatal(err)
			}
			d, diags = testCertImport(t, c, map[string]interface{}{"cert_file_content": first})
			unchanged("a certificate the router has", d, `already has this certificate, with the name "web-other"`, diags)

			d, diags = testCertImport(t, c, map[string]interface{}{"cert_file_content": testImportedCertificatePEM, "key_file_content": secondKey})
			if !diags.HasError() || d.Id() == "" || !strings.Contains(diags[0].Summary, "has no private key") {
				t.Errorf("the key of another certificate: id %q, diagnostics %v", d.Id(), diags)
			}
			if err := checkNoTemporaryFile(c); err != nil {
				t.Error(err)
			}
		})
	}
}

// Of a chain whose own certificate the router has, RouterOS would import the issuer, and give the key to the certificate
// that was there. The provider refuses it, and nothing changes on the router.
func TestAccSystemCertificatesTest_importChainKnown(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	root := newTestCertificate("root.example", true, nil)
	intermediate := newTestCertificate("intermediate.example", true, root)
	leaf := newTestCertificate("web.example", false, intermediate)
	for _, name := range testNames {
		for _, tt := range []struct {
			name, cert, key string
			issuer          bool // the router has the intermediate one, too
		}{
			{"with the key", leaf.pem() + intermediate.pem(), leaf.keyPEM(), false},
			{"without a key", leaf.pem() + intermediate.pem(), "", false},
			{"issuers first", root.pem() + intermediate.pem() + leaf.pem(), leaf.keyPEM(), true},
		} {
			t.Run(name+"/"+tt.name, func(t *testing.T) {
				testAccPreCheck(t)
				testSetTransportEnv(t, name)
				c, closeClient, err := testRouterClient()
				if err != nil {
					t.Fatal(err)
				}
				defer closeClient()
				defer testRemoveCertificate(t, c, "web")
				defer testRemoveCertificate(t, c, "web-other")
				defer testRemoveCertificate(t, c, "web-issuer")
				testImportFile(t, c, "web-other", leaf.pem())
				if tt.issuer {
					testImportFile(t, c, "web-issuer", intermediate.pem())
				}
				list := func() []string {
					certs, err := PrintItems("/certificate", nil, MikrotikItem{".proplist": ".id,name,fingerprint,private-key,trusted,trust-store"}, c)
					if err != nil {
						t.Fatal(err)
					}
					var lines []string
					for _, cert := range certs {
						lines = append(lines, fmt.Sprint(cert))
					}
					slices.Sort(lines)
					return lines
				}
				before := list()
				d, diags := testCertImport(t, c, map[string]interface{}{"cert_file_content": tt.cert, "key_file_content": tt.key})
				if len(diags) != 1 || d.Id() != "" || !strings.Contains(diags[0].Summary, `already has this certificate, with the name "web-other"`) {
					t.Errorf("id %q, diagnostics %v", d.Id(), diags)
				}
				if after := list(); !slices.Equal(before, after) {
					t.Errorf("certificates %q, want %q", after, before)
				}
				if err := checkNoTemporaryFile(c); err != nil {
					t.Error(err)
				}
			})
		}
	}
}

// The fingerprints and the number of certificates that RouterOS took from a file tell which certificates are of the file.
func TestAccSystemCertificatesTest_importOwn(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	for _, name := range testNames {
		testAccPreCheck(t)
		issuer := newTestCertificate("other.example", true, nil)
		leaf := newTestCertificate("web.example", false, issuer)
		cert, key, other, otherKey := leaf.pem(), leaf.keyPEM(), issuer.pem(), issuer.keyPEM()
		for _, tt := range []struct {
			name      string
			cert, key string
			files     bool     // the files are on the router already
			has       string   // a certificate that the router has, with the name web-other
			want      string   // in the error; "" for an import that works
			inState   bool     // the first certificate of web is
			web       []string // the certificates with the name web after the import
		}{
			{"files", cert, key, true, "", "", true, []string{cert}},
			{"key with its certificate", cert, key + cert, false, "", "", true, []string{cert}},
			{"key with its certificate, files", cert, cert + key, true, "", "", true, []string{cert}},
			{"key with another certificate", cert, key + other, false, "", "key_file_content also has a certificate", false, nil},
			{"key with another certificate, files", cert, key + other, true, "", "more new certificates", true, []string{cert, other}},
			{"key with a certificate that the router has", cert, key + other, false, other, "", true, []string{cert}},
			{"chain with an issuer that the router has", cert + other, key, false, other, "", true, []string{cert}},
			{"chain, files", cert + other, key, true, "", "not certain", false, []string{cert, other}},
			{"certificate and key in one file", cert + key, "", false, "", "", true, []string{cert}},
			{"indented key", cert, "\t" + strings.ReplaceAll(key, "\n", "\n\t"), false, "", "has no private key", true, []string{cert}},
			{"certificate and an indented key in one file", cert + "\t" + strings.ReplaceAll(key, "\n", "\n\t"), "", false, "", "has no private key", true, []string{cert}},
			{"chain with an indented certificate", indentPEM(cert) + other, key, false, "", "certificates in the text: 2", false, nil},
			{"chain with an indented issuer", cert + indentPEM(other), key, false, "", "certificates in the text: 2", false, nil},
			{"chain with a certificate without its first line", withoutFirstLine(cert) + other, key, false, "", "certificates in the text: 2", false, nil},
			{"chain with a trusted certificate", pemHeader(cert, "TRUSTED CERTIFICATE") + other, key, false, "", "certificates in the text: 2", false, nil},
			// Why the two before are errors: RouterOS takes the issuer, and says nothing.
			{"chain with a certificate without its first line, files", withoutFirstLine(cert) + other, key, true, "", "has no private key", true, []string{other}},
			{"chain with a trusted certificate, files", pemHeader(cert, "TRUSTED CERTIFICATE") + other, key, true, "", "has no private key", true, []string{other}},
			{"chain with an X509 certificate, files", pemHeader(cert, "X509 CERTIFICATE") + other, key, true, "", "has no private key", true, []string{other}},
			{"certificate and the key of another in one file", cert + otherKey, "", false, "", "has no private key", true, []string{cert}},
		} {
			t.Run(name+"/"+tt.name, func(t *testing.T) {
				testSetTransportEnv(t, name)
				c, closeClient, err := testRouterClient()
				if err != nil {
					t.Fatal(err)
				}
				defer closeClient()
				defer testRemoveCertificate(t, c, "web")
				defer testRemoveCertificate(t, c, "web-other")
				if tt.has != "" {
					testImportFile(t, c, "web-other", tt.has)
				}

				block := map[string]interface{}{"cert_file_content": tt.cert, "key_file_content": tt.key}
				if tt.files {
					block = map[string]interface{}{"cert_file_name": "web-test.crt", "key_file_name": "web-test.key"}
					for file, content := range map[string]string{"web-test.crt": tt.cert, "web-test.key": tt.key} {
						defer func() {
							if err := fileRemoveTemporary(t.Context(), file, false, c); err != nil {
								t.Error(err)
							}
						}()
						if _, diags := fileCreate(t.Context(), file, content, c); diags.HasError() {
							t.Fatal(diags)
						}
					}
				}
				d, diags := testCertImport(t, c, block)
				if diags.HasError() != (tt.want != "") || !strings.Contains(fmt.Sprint(diags), tt.want) {
					t.Errorf("diagnostics %v, want %q", diags, tt.want)
				}

				certs, err := certificates(c)
				if err != nil {
					t.Fatal(err)
				}
				var web, want []string
				for _, cert := range certs {
					if cert.name == "web" {
						web = append(web, cert.fingerprint)
					}
				}
				for _, text := range tt.web {
					fingerprints, _ := readPEM(text)
					want = append(want, fingerprints...)
				}
				slices.Sort(web)
				slices.Sort(want)
				if !slices.Equal(web, want) {
					t.Errorf("fingerprints of the certificates %q, want %q", web, want)
				}
				if tt.inState {
					if fingerprints, _ := readPEM(tt.web[0]); certs[d.Id()].fingerprint != fingerprints[0] {
						t.Errorf("the state has %q, not the certificate that is expected: %v", d.Id(), certs)
					}
				} else if d.Id() != "" {
					t.Errorf("id %q in the state", d.Id())
				}
				if tt.want == "" && d.Get("private_key") != true {
					t.Error("the certificate has no private key")
				}
				if err := checkNoTemporaryFile(c); err != nil {
					t.Error(err)
				}
			})
		}
	}
}

// testImportFile imports a certificate without the provider's checks.
func testImportFile(t *testing.T, c Client, name, content string) {
	t.Helper()
	file := name + ".pem"
	if _, diags := fileCreate(t.Context(), file, content, c); diags.HasError() {
		t.Fatal(diags)
	}
	importURL := &URL{Path: "/certificate"}
	if c.GetTransport() == TransportREST {
		importURL.Path += "/import"
	}
	if err := c.SendRequest(crudImport, importURL, MikrotikItem{"name": name, "file-name": file, "passphrase": ""}, nil); err != nil {
		t.Fatal(err)
	}
}

// A login without the policy sensitive sees that the certificate got its key.
func TestAccSystemCertificatesTest_importWithoutSensitive(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			t.Cleanup(func() { testRemoveCertificate(t, c, "web") })
			low := testUserWithoutSensitive(t, c, testPolicyWithoutSensitive)
			cert, key := testCertificatePEM("web.example")
			d, diags := testCertImport(t, low, map[string]interface{}{"cert_file_content": cert, "key_file_content": key})
			if len(diags) > 0 || d.Id() == "" || d.Get("private_key") != true {
				t.Errorf("id %q, private_key %v, diagnostics %v", d.Id(), d.Get("private_key"), diags)
			}
			if err := checkNoTemporaryFile(c); err != nil {
				t.Error(err)
			}
		})
	}
}

func testRemoveCertificate(t *testing.T, c Client, name string) {
	certs, err := ReadItemsFiltered([]string{"name=" + name}, "/certificate", c)
	if err != nil {
		t.Error(err)
		return
	}
	for _, cert := range *certs {
		if err := DeleteItem(&ItemId{Id, cert.GetID(Id)}, "/certificate", c); err != nil {
			t.Error(err)
		}
	}
}

var reTemporaryFile = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)

// checkNoTemporaryFile looks for files with a UUID as the name, the ones the
// provider writes for an import.
func checkNoTemporaryFile(c Client) error {
	files, err := PrintItems("/file", nil, MikrotikItem{".proplist": ".id,name"}, c)
	if err != nil {
		return err
	}
	for _, f := range files {
		if reTemporaryFile.MatchString(f["name"]) {
			return fmt.Errorf("the file %s is still on the router", f["name"])
		}
	}
	return nil
}

func testCheckNoTemporaryFile(*terraform.State) error {
	c, err := testProviderClient()
	if err != nil {
		return err
	}
	return checkNoTemporaryFile(c)
}

func testAccSystemCertificatesImportContentConfig(setting string) string {
	return fmt.Sprintf(`%s
resource "routeros_system_certificate" "content" {
  name        = "content.crt"
  common_name = "External Certificate"
  %s
  import {
    cert_file_content = <<EOT
%s
EOT
    key_file_content  = <<EOT
%s
EOT
    passphrase        = "11111111"
  }
}
`, providerConfig, setting, testImportedCertificatePEM, testImportKey)
}

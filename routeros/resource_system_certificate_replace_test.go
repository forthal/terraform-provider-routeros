package routeros

import (
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The replacement of a certificate that a CA of the router issued: it is revoked and renamed, the new one gets its name,
// and the CRL goes on listing it. A setting that uses it moves to the new certificate with the next apply, or with the
// same one if the name changes, too.
func TestAccSystemCertificateReplaceRevoked(t *testing.T) {
	const (
		ca     = "routeros_system_certificate.ca"
		web    = "routeros_system_certificate.web"
		client = "routeros_interface_ovpn_client.client"
	)
	config := func(crlHost, name, commonName string, createFirst bool) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_system_certificate" "ca" {
  name        = "test-replace-ca"
  common_name = "test-replace-ca"
  key_size    = "prime256v1"
  key_usage   = ["key-cert-sign", "crl-sign"]
  sign {
    ca_crl_host = %q
  }
}

resource "routeros_system_certificate" "web" {
  name        = %q
  common_name = %q
  key_size    = "prime256v1"
  key_usage   = ["digital-signature", "tls-client"]
  sign {
    ca = routeros_system_certificate.ca.name
  }
  lifecycle {
    create_before_destroy = %t
  }
}

resource "routeros_interface_ovpn_client" "client" {
  name        = "test-replace-client"
  connect_to  = "192.0.2.1"
  user        = "test"
  disabled    = true
  certificate = routeros_system_certificate.web.name
}
`, crlHost, name, commonName, createFirst)
	}

	for _, transport := range testNames {
		// RouterOS makes a CRL for either CA, and only refuses to remove a certificate of the first one.
		for title, crlHost := range map[string]string{"CRL host": "127.0.0.1", "no CRL host": ""} {
			t.Run(title+"/"+transport, func(t *testing.T) {
				var revoked []MikrotikItem // the certificates that were replaced, as they were before
				remember := func(s *terraform.State) error {
					var cert MikrotikItem
					if err := testCheckResourceExists(web, "/certificate", &cert)(s); err != nil {
						return err
					}
					if cert["serial-number"] == "" {
						return fmt.Errorf("no serial number: %v", cert)
					}
					revoked = append(revoked, cert)
					return nil
				}
				renamed := func(cert MikrotikItem) string { return cert["name"] + "-revoked-" + cert["serial-number"] }
				replaced := func(s *terraform.State) error {
					c, err := testProviderClient()
					if err != nil {
						return err
					}
					for _, old := range revoked {
						now, err := ReadItems(&ItemId{Id, old[".id"]}, "/certificate", c)
						if err != nil {
							return err
						}
						if len(*now) != 1 || (*now)[0]["name"] != renamed(old) || !BoolFromMikrotikJSON((*now)[0]["revoked"]) {
							return fmt.Errorf("the certificate that was replaced is %v, want it revoked, with the name %s", *now, renamed(old))
						}
					}
					var cert MikrotikItem
					if err := testCheckResourceExists(web, "/certificate", &cert)(s); err != nil {
						return err
					}
					if cert["fingerprint"] == "" || BoolFromMikrotikJSON(cert["revoked"]) {
						return fmt.Errorf("the new certificate is not a good one: %v", cert)
					}
					return testCheckCRL(t, s.RootModule().Resources[ca].Primary.ID, revoked)
				}
				uses := func(name func() string) resource.TestCheckFunc {
					return func(s *terraform.State) error {
						return testCheckRouterItemAttr(client, "/interface/ovpn-client", "certificate", name())(s)
					}
				}
				is := func(name string) func() string { return func() string { return name } }

				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, transport)
					},
					ProtoV5ProviderFactories: testAccProviderFactories,
					CheckDestroy:             testCheckResourceDestroy("/certificate", "routeros_system_certificate"),
					Steps: []resource.TestStep{
						{
							Config: config(crlHost, "test-replace-web", "a.example", false),
							Check:  resource.ComposeTestCheckFunc(uses(is("test-replace-web")), remember),
						},
						{
							Config: config(crlHost, "test-replace-web", "b.example", false),
							Check: resource.ComposeTestCheckFunc(replaced,
								// The setting goes with the certificate that it had, as the warning says.
								uses(func() string { return renamed(revoked[0]) })),
							ExpectNonEmptyPlan: true,
						},
						{
							Config: config(crlHost, "test-replace-web", "b.example", false),
							Check:  resource.ComposeTestCheckFunc(replaced, uses(is("test-replace-web")), remember),
						},
						{
							// With another name one apply is enough.
							Config: config(crlHost, "test-replace-web-2", "c.example", true),
							Check:  resource.ComposeTestCheckFunc(replaced, uses(is("test-replace-web-2"))),
						},
						{
							// A release before the rename left a revoked certificate under its name.
							PreConfig: func() {
								c, close, err := testRouterClient()
								if err != nil {
									t.Fatal(err)
								}
								defer close()
								if _, err := UpdateItem(&ItemId{Id, revoked[0][".id"]}, "/certificate", MikrotikItem{"name": "test-replace-web"}, c); err != nil {
									t.Fatal(err)
								}
							},
							Config:      config(crlHost, "test-replace-web", "d.example", true),
							ExpectError: regexp.MustCompile(`the\s+router\s+has\s+a\s+revoked\s+certificate\s+with\s+the\s+name\s+"test-replace-web"`),
						},
					},
				})
			})
		}
	}
}

// The replacement of an intermediate CA under the same name, as in the guide on certificate rotation: the certificate that
// it issued is replaced, too, and has the new CA.
func TestAccSystemCertificateReplaceCA(t *testing.T) {
	config := func(commonName string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_system_certificate" "root" {
  name        = "test-chain-root"
  common_name = "test-chain-root"
  key_size    = "prime256v1"
  key_usage   = ["key-cert-sign", "crl-sign"]
  sign {}
}

resource "routeros_system_certificate" "ca" {
  name        = "test-chain-ca"
  common_name = %q
  key_size    = "prime256v1"
  key_usage   = ["key-cert-sign", "crl-sign"]
  sign {
    ca = routeros_system_certificate.root.name
  }
}

resource "routeros_system_certificate" "leaf" {
  name        = "test-chain-leaf"
  common_name = "leaf.example"
  key_size    = "prime256v1"
  key_usage   = ["tls-server"]
  sign {
    ca = routeros_system_certificate.ca.name
  }
  lifecycle {
    replace_triggered_by = [routeros_system_certificate.ca.id]
  }
}
`, commonName)
	}
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			// All certificates of the test by name, with the CA, and " revoked".
			var before map[string]string
			check := func(replaced bool) resource.TestCheckFunc {
				return func(*terraform.State) error {
					c, err := testProviderClient()
					if err != nil {
						return err
					}
					certs, err := ReadItems(nil, "/certificate", c)
					if err != nil {
						return err
					}
					got, serials := map[string]string{}, map[string]string{}
					for _, cert := range *certs {
						if strings.HasPrefix(cert["name"], "test-chain-") {
							got[cert["name"]] = cert["ca"]
							if BoolFromMikrotikJSON(cert["revoked"]) {
								got[cert["name"]] += " revoked"
							}
							serials[cert["name"]] = cert["serial-number"]
						}
					}
					want := map[string]string{"test-chain-root": "", "test-chain-ca": "test-chain-root", "test-chain-leaf": "test-chain-ca"}
					if replaced {
						ca := "test-chain-ca-revoked-" + before["test-chain-ca"]
						want[ca] = "test-chain-root revoked"
						want["test-chain-leaf-revoked-"+before["test-chain-leaf"]] = ca + " revoked"
					}
					before = serials
					if !maps.Equal(got, want) {
						return fmt.Errorf("certificates %v, want %v", got, want)
					}
					return nil
				}
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, transport)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/certificate", "routeros_system_certificate"),
				Steps: []resource.TestStep{
					{Config: config("a.example"), Check: check(false)},
					{Config: config("b.example"), Check: check(true)},
				},
			})
		})
	}
}

// testCheckCRL reads the CRL of a CA from the web server of the router, which only a router of testenv has on, and checks
// that it lists the certificates. RouterOS names the file by the number of the CA in its id.
func testCheckCRL(t *testing.T, ca string, certs []MikrotikItem) error {
	port := os.Getenv("ROS_TEST_HTTP_PORT")
	if port == "" {
		t.Log("the CRL is not checked: it needs the web server of the router (ROS_TEST_HTTP_PORT)")
		return nil
	}
	number, err := strconv.ParseUint(strings.TrimPrefix(ca, "*"), 16, 64)
	if err != nil {
		return err
	}
	host := reHost.FindStringSubmatch(os.Getenv("ROS_HOSTURL"))[1]
	url := fmt.Sprintf("http://%s/crl/%d.crl", testHostPort(host, "ROS_TEST_HTTP_PORT", ""), number)
	read := func() error {
		res, err := (&http.Client{Timeout: 10 * time.Second}).Get(url)
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			return errors.New(res.Status)
		}
		crl, err := x509.ParseRevocationList(body)
		if err != nil {
			return err
		}
		var serials []string
		for _, entry := range crl.RevokedCertificateEntries {
			serials = append(serials, testCRLSerial(entry.SerialNumber))
		}
		for _, cert := range certs {
			if serial := strings.TrimLeft(strings.ToUpper(cert["serial-number"]), "0"); !slices.Contains(serials, serial) {
				return fmt.Errorf("it lists %v, not %s", serials, serial)
			}
		}
		return nil
	}
	for start := time.Now(); ; time.Sleep(500 * time.Millisecond) {
		if err = read(); err == nil || time.Since(start) > 10*time.Second {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("the CRL %s: %w", url, err)
	}
	return nil
}

// testCRLSerial is a number of a CRL as the certificate has it. RouterOS leaves out the
// zeros before it, also the one that DER wants before a byte from 80 on: such a number
// reads as a negative one, with the same bytes. One that begins with FF80 to FFFF, about
// one in 500, does not get here: Go refuses the CRL ("not minimally-encoded"), and the
// test fails with that.
func testCRLSerial(n *big.Int) string {
	if n.Sign() < 0 {
		bytes := new(big.Int).Not(n).BitLen()/8 + 1
		n = new(big.Int).Add(n, new(big.Int).Lsh(big.NewInt(1), uint(bytes)*8))
	}
	return strings.ToUpper(n.Text(16))
}

func TestCRLSerial(t *testing.T) {
	for der, want := range map[string]string{
		"0207C90AA13C973120":   "C90AA13C973120", // RouterOS 7.26rc4
		"020800C90AA13C973120": "C90AA13C973120", // as DER wants it
		"02077F0AA13C973120":   "7F0AA13C973120",
		"020180":               "80",
		"0202FF7F":             "FF7F",
		"02020100":             "100",
	} {
		b, err := hex.DecodeString(der)
		if err != nil {
			t.Fatal(err)
		}
		n := new(big.Int)
		if _, err := asn1.Unmarshal(b, &n); err != nil {
			t.Fatalf("%s: %v", der, err)
		}
		if got := testCRLSerial(n); got != want {
			t.Errorf("%s (%s): want %s, got %s", der, n.Text(16), want, got)
		}
	}
}

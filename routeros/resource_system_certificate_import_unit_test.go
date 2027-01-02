package routeros

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	tfstate "github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testCertContent is issued by testOtherContent, and that one by testRootContent. The key is not the one of a
// certificate: the router in these tests does not look into it.
var (
	testRoot         = newTestCertificate("root.example", true, nil)
	testIntermediate = newTestCertificate("intermediate.example", true, testRoot)
	testLeaf         = newTestCertificate("web.example", false, testIntermediate)

	testCertContent  = testLeaf.pem()
	testOtherContent = testIntermediate.pem()
	testRootContent  = testRoot.pem()
	testKeyContent   = testPEM("PRIVATE KEY", "the private key")
)

// hasKeyBlock returns whether RouterOS finds a private key in the text: it finds no indented one.
func hasKeyBlock(text string) bool {
	for block, rest := pem.Decode([]byte(text)); block != nil; block, rest = pem.Decode(rest) {
		if strings.HasSuffix(block.Type, "PRIVATE KEY") {
			return true
		}
	}
	return false
}

// indentPEM is the text in a heredoc that keeps the indentation.
func indentPEM(text string) string {
	return "  " + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n  ") + "\n"
}

func withoutFirstLine(text string) string {
	_, rest, _ := strings.Cut(text, "\n")
	return rest
}

// pemHeader returns the certificate with another header.
func pemHeader(text, header string) string {
	return strings.ReplaceAll(text, " CERTIFICATE-", " "+header+"-")
}

func testPEM(blockType, data string) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: []byte(data)}))
}

var testTransports = map[string]TransportType{"REST": TransportREST, "API": TransportAPI}

// certImportTestClient is a router that imports certificates from files. It
// removes a file it has imported and keeps one it could not import.
type certImportTestClient struct {
	transport TransportType
	files     map[string]string       // contents by name
	certs     map[string]MikrotikItem // by id
	lastID    int

	failImport string // contents whose import fails
	loseReply  string // contents that are imported, but the reply gets lost
	failCreate string // contents whose creation fails once the file is written
	late       bool   // such a file shows up in the second print only
	noFileID   bool   // the reply to the creation of a file has no id
	keepFiles  bool   // an imported file stays
	allFiles   bool   // a print of /file has every file, whatever the query

	failFileLists int   // how many prints of /file fail
	failRemoves   int   // how many removals of a file fail
	failCertLists int   // how many prints of /certificate fail after an import
	failCertList  error // how they fail

	lateCerts bool   // the certificates of an import whose reply gets lost show up in the second print only
	meanwhile func() // what another client does during the import of a certificate

	noCert     bool // the import of a certificate adds none
	noCount    bool // the reply to an import does not say how many certificates it took
	ignoreKey  bool // the import of the key works and does nothing
	smartCard  bool // the key is on a smart card
	failUpdate bool // the settings of a certificate cannot be changed

	hidden    map[string]bool
	unseen    []string // ids that the next print of /certificate leaves out
	written   []string
	fileReads []MikrotikItem // the arguments of the prints of /file
	log       []string
}

func newCertImportTestClient(transport TransportType) *certImportTestClient {
	return &certImportTestClient{transport: transport, files: map[string]string{}, certs: map[string]MikrotikItem{},
		hidden: map[string]bool{}}
}

func (c *certImportTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *certImportTestClient) GetTransport() TransportType  { return c.transport }
func (c *certImportTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	isPrint := method == crudRead || method == crudPost && strings.HasSuffix(url.Path, "/print")
	if strings.HasPrefix(url.Path, "/file") {
		return c.fileRequest(method, isPrint, url, item, result)
	}
	switch {
	case isPrint:
		if len(c.log) > 0 && c.failCertLists > 0 {
			c.failCertLists--
			return c.failCertList
		}
		unseen := c.unseen
		c.unseen = nil
		for id, cert := range c.certs {
			if slices.Contains(unseen, id) {
				continue
			}
			if len(url.Query) == 0 || url.Query[0] == "?.id="+id {
				r := result.(*[]MikrotikItem)
				*r = append(*r, copyItem(cert))
			}
		}
		return nil
	case method == crudImport:
		contents, ok := c.files[item["file-name"]]
		if !ok {
			return errors.New("no such file")
		}
		c.log = append(c.log, "import "+contents)
		if c.meanwhile != nil {
			c.meanwhile()
			c.meanwhile = nil
		}
		if contents == c.failImport {
			return errors.New("unable to import")
		}
		// As RouterOS 7.25.3 does: every certificate that it does not have gets the name, and the key goes to
		// the certificate it belongs to, here the one of testCertContent.
		imported := 0
		fingerprints, _ := readPEM(contents)
		for _, f := range fingerprints {
			if !c.noCert && !slices.ContainsFunc(slices.Collect(maps.Values(c.certs)), func(cert MikrotikItem) bool {
				return cert["fingerprint"] == f
			}) {
				c.addCert(item["name"], f)
				imported++
				if c.lateCerts && contents == c.loseReply {
					c.unseen = append(c.unseen, fmt.Sprintf("*%d", c.lastID))
				}
			}
		}
		own, _ := readPEM(testCertContent)
		for _, cert := range c.certs {
			if hasKeyBlock(contents) && !c.ignoreKey && cert["fingerprint"] == own[0] {
				cert[map[bool]string{false: "private-key", true: "smart-card-key"}[c.smartCard]] = "true"
			}
		}
		if !c.keepFiles {
			delete(c.files, item["file-name"])
		}
		if contents == c.loseReply {
			return io.ErrUnexpectedEOF
		}
		if result != nil && !c.noCount {
			(*result.(*MikrotikItem))["certificates-imported"] = strconv.Itoa(imported)
		}
		return nil
	case method == crudUpdate:
		id := item[".id"]
		if c.transport == TransportREST {
			id = strings.TrimPrefix(url.Path, "/certificate/")
		}
		cert, ok := c.certs[id]
		if !ok {
			return errors.New("no such item")
		}
		if c.failUpdate {
			return errors.New("cannot change the certificate")
		}
		var set []string
		for k, v := range item {
			if k == ".id" {
				continue
			}
			if k != "trusted" && k != "trust-store" {
				return fmt.Errorf("cannot change %s of an imported certificate", k)
			}
			if k == "trusted" {
				v = map[string]string{"yes": "true", "no": "false", "true": "true", "false": "false"}[v]
			}
			cert[k] = v
			set = append(set, k+"="+v)
		}
		slices.Sort(set)
		c.log = append(c.log, "set "+strings.Join(set, " "))
		return nil
	case method == crudRemove || method == crudDelete:
		id := item["numbers"]
		if method == crudDelete && c.transport == TransportREST {
			id = strings.TrimPrefix(url.Path, "/certificate/")
		} else if method == crudDelete {
			id = strings.TrimPrefix(url.Query[0], "=.id=")
		}
		c.log = append(c.log, "remove "+id)
		delete(c.certs, id)
		return nil
	}
	return fmt.Errorf("unexpected request %v %s", method, url.Path)
}

func (c *certImportTestClient) addCert(name, fingerprint string) {
	c.lastID++
	id := fmt.Sprintf("*%d", c.lastID)
	c.certs[id] = MikrotikItem{".id": id, "name": name, "common-name": "web.example", "days-valid": "365",
		"key-usage": "tls-server", "trusted": "true", "trust-store": "all", "fingerprint": fingerprint}
}

func (c *certImportTestClient) fileRequest(method crudMethod, isPrint bool, url *URL, item MikrotikItem, result interface{}) error {
	switch {
	case method == crudCreate:
		c.files[item["name"]] = item["contents"]
		c.written = append(c.written, item["contents"])
		if item["contents"] == c.failCreate {
			c.hidden[item["name"]] = c.late
			return errors.New("connection reset by peer")
		}
		if !c.noFileID {
			(*result.(*MikrotikItem))[".id"] = "*" + item["name"]
		}
		return nil
	case method == crudRemove:
		id := item[".id"]
		if c.transport == TransportAPI {
			id = strings.TrimPrefix(url.Query[0], "=.id=")
		}
		name := strings.TrimPrefix(id, "*")
		if _, ok := c.files[name]; !ok {
			return errors.New("no such item")
		}
		if c.failRemoves > 0 {
			c.failRemoves--
			return errors.New("not enough permissions")
		}
		delete(c.files, name)
		return nil
	case isPrint:
		query := url.Query
		if c.transport == TransportREST {
			if err := json.Unmarshal([]byte(item[restQueryKey]), &query); err != nil {
				return err
			}
		}
		c.fileReads = append(c.fileReads, item)
		if c.failFileLists > 0 {
			c.failFileLists--
			return errors.New("the router is busy")
		}
		for name := range c.files {
			asked := strings.TrimPrefix(query[0], "?") == "name="+name
			if asked && c.hidden[name] {
				c.hidden[name] = false
			} else if asked || c.allFiles {
				r := result.(*[]MikrotikItem)
				*r = append(*r, MikrotikItem{".id": "*" + name, "name": name})
			}
		}
		return nil
	}
	return fmt.Errorf("unexpected request %v %s", method, url.Path)
}

// testCertImport creates the certificate "web" from the import block with
// trusted = false, as an apply does.
func testCertImport(t *testing.T, c Client, block map[string]interface{}) (*schema.ResourceData, diag.Diagnostics) {
	t.Helper()
	return testCertImportContext(t, context.Background(), c, block)
}

func testCertImportContext(t *testing.T, ctx context.Context, c Client, block map[string]interface{}) (*schema.ResourceData, diag.Diagnostics) {
	t.Helper()
	r := ResourceSystemCertificate()
	d := r.Data(&terraform.InstanceState{RawConfig: rawConfigFor(r, map[string]cty.Value{
		"name": cty.StringVal("web"), "common_name": cty.StringVal("web.example"),
		"trusted": cty.False,
	})})
	for name, v := range map[string]interface{}{
		"name": "web", "common_name": "web.example", "trusted": false, "import": []interface{}{block},
	} {
		if err := d.Set(name, v); err != nil {
			t.Fatal(err)
		}
	}
	return d, r.CreateContext(ctx, d, c)
}

// setCertImportTimes makes a request that keeps failing fail soon. With settle,
// what a failed request left is looked for again; the second look comes after
// half a second.
func setCertImportTimes(t *testing.T, settle bool) {
	timeout, settling := fileLookupTimeout, settleTime
	t.Cleanup(func() { fileLookupTimeout, settleTime = timeout, settling })
	fileLookupTimeout, settleTime = 800*time.Millisecond, 0
	if settle {
		settleTime = 300 * time.Millisecond
	}
}

// The temporary files of an import do not stay on the router, also when the
// import fails: the private key stayed there.
func TestCertificateImportRemovesItsFiles(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, false)

	for _, tt := range []struct {
		name    string
		prepare func(c *certImportTestClient)
		failed  bool // the import fails
		left    bool // files stay, and the user is told
		noKey   bool // the key never gets to the router
	}{
		{"RouterOS removes them", func(*certImportTestClient) {}, false, false, false},
		{"RouterOS keeps them", func(c *certImportTestClient) { c.keepFiles = true }, false, false, false},
		{"the import of the certificate fails", func(c *certImportTestClient) { c.failImport = testCertContent }, true, false, true},
		{"the import of the key fails", func(c *certImportTestClient) { c.failImport = testKeyContent }, true, false, false},
		{"the upload of the key fails once it is written", func(c *certImportTestClient) { c.failCreate = testKeyContent }, true, false, false},
		{"the reply has no id of the file", func(c *certImportTestClient) { c.noFileID = true }, false, false, false},
		{"a failed import and a file that stays", func(c *certImportTestClient) {
			c.failImport, c.failRemoves = testKeyContent, 100
		}, true, true, false},
		{"an import that worked and files that stay", func(c *certImportTestClient) {
			c.keepFiles, c.failRemoves = true, 100
		}, false, true, false},
		{"a list that fails once", func(c *certImportTestClient) {
			c.keepFiles, c.failFileLists = true, 1
		}, false, false, false},
		{"a removal that fails once", func(c *certImportTestClient) {
			c.keepFiles, c.failRemoves = true, 1
		}, false, false, false},
	} {
		for transportName, transport := range testTransports {
			t.Run(tt.name+"/"+transportName, func(t *testing.T) {
				c := newCertImportTestClient(transport)
				tt.prepare(c)
				d, diags := testCertImport(t, c, map[string]interface{}{
					"cert_file_content": testCertContent, "key_file_content": testKeyContent,
				})

				if diags.HasError() != tt.failed {
					t.Errorf("failed = %v, want %v: %v", diags.HasError(), tt.failed, diags)
				}
				if !tt.failed && d.Id() != "*1" {
					t.Errorf("id %q of the imported certificate", d.Id())
				}
				if tt.noKey == slices.Contains(c.written, testKeyContent) {
					t.Errorf("the router got %q", c.written)
				}
				if (len(c.files) > 0) != tt.left {
					t.Errorf("files on the router: %q", c.files)
				}
				text := fmt.Sprint(diags)
				for name := range c.files {
					i := slices.IndexFunc(diags, func(d diag.Diagnostic) bool { return strings.Contains(d.Summary, name) })
					if i < 0 {
						t.Errorf("nothing tells the user about the file %s: %v", name, diags)
					} else if (diags[i].Severity == diag.Error) != tt.failed {
						t.Errorf("severity %v of %v", diags[i].Severity, diags[i])
					}
				}
				if !tt.left && strings.Contains(text, "still be on the router") {
					t.Errorf("the files are gone, but %v", diags)
				}
				if strings.Contains(text, testKeyContent) || strings.Contains(text, testCertContent) {
					t.Errorf("the diagnostics have the contents of a file: %v", diags)
				}
				for _, args := range c.fileReads {
					if args[".proplist"] != ".id,name" {
						t.Errorf("a print of /file asks for the contents: %v", args)
					}
				}
			})
		}
	}
}

// The files the user names are not the provider's to remove.
func TestCertificateImportKeepsFilesOfTheUser(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	c := newCertImportTestClient(TransportREST)
	c.files = map[string]string{"web.crt": testCertContent, "web.key": testKeyContent}
	c.failImport = testKeyContent
	_, diags := testCertImport(t, c, map[string]interface{}{"cert_file_name": "web.crt", "key_file_name": "web.key"})
	if !diags.HasError() {
		t.Fatal("the import did not fail")
	}
	if _, ok := c.files["web.key"]; !ok {
		t.Errorf("the provider removed web.key: %q", c.files)
	}
}

func TestCertificateImportContentAndName(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	c := newCertImportTestClient(TransportREST)
	_, diags := testCertImport(t, c, map[string]interface{}{
		"cert_file_content": testCertContent, "key_file_content": testKeyContent, "key_file_name": "web.key",
	})
	if !diags.HasError() || !strings.Contains(diags[0].Summary, `"key_file_content": conflicts with key_file_name`) {
		t.Errorf("diagnostics %v", diags)
	}
	if len(c.written) > 0 {
		t.Errorf("the router got %q", c.written)
	}
}

// trust_store and trusted of an imported certificate are set by the apply that
// imports it. They stayed at the values of RouterOS, which trust it for
// everything, until the next apply.
func TestCertificateImportSetsTrust(t *testing.T) {
	if os.Getenv("TF_ACC") != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	setCertImportTimes(t, false)
	cert, key := "import "+testCertContent, "import "+testKeyContent
	for _, tt := range []struct {
		name, settings string
		want           []string
	}{
		{"both", "trust_store = [\"www\"]\n  trusted = false", []string{cert, "set trust-store=www trusted=false", key}},
		{"trusted", "trusted = true", []string{cert, "set trusted=true", key}},
		{"none", "", []string{cert, key}},
		// These come with the file, and RouterOS changes them for no certificate.
		{"attributes of the file", "trusted = false\n  key_usage = [\"tls-server\"]\n  days_valid = 365",
			[]string{cert, "set trusted=false", key}},
	} {
		for transportName, transport := range testTransports {
			t.Run(tt.name+"/"+transportName, func(t *testing.T) {
				c := newCertImportTestClient(transport)
				// The step also fails on a plan that is not empty after the apply.
				testRuleUnitTest(t, Provider(), c, resource.TestStep{Config: fmt.Sprintf(`
resource "routeros_system_certificate" "test" {
  name        = "web"
  common_name = "web.example"
  %s
  import {
    cert_file_content = %q
    key_file_content  = %q
  }
}`, tt.settings, testCertContent, testKeyContent), Check: func(*tfstate.State) error {
					if !slices.Equal(c.log, tt.want) {
						return fmt.Errorf("the router got %q, want %q", c.log, tt.want)
					}
					return nil
				}})
			})
		}
	}
}

// An interrupted Terraform cancels the context; the file is removed all the same.
func TestFileRemoveTemporaryWhenInterrupted(t *testing.T) {
	c := newCertImportTestClient(TransportREST)
	c.files["key"], c.files["other"] = testKeyContent, "stays"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := fileRemoveTemporary(ctx, "key", false, c); err != nil {
		t.Error(err)
	}
	if len(c.files) != 1 || c.files["other"] == "" {
		t.Errorf("files on the router: %q", c.files)
	}
}

// A file whose creation failed on the way back can show up a moment later. The
// removal takes the file with the exact name only.
func TestFileRemoveTemporaryLateFile(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, true)
	for transportName, transport := range testTransports {
		t.Run(transportName, func(t *testing.T) {
			c := newCertImportTestClient(transport)
			c.files["notes.txt"], c.allFiles = "of the user", true
			c.failCreate, c.late = testKeyContent, true
			_, diags := testCertImport(t, c, map[string]interface{}{
				"cert_file_content": testCertContent, "key_file_content": testKeyContent,
			})
			if !diags.HasError() {
				t.Error("the import did not fail")
			}
			if len(c.files) != 1 || c.files["notes.txt"] == "" {
				t.Errorf("files on the router: %q", c.files)
			}
		})
	}
}

// Once the certificate is on the router, its id is in the state whatever fails
// next: it stayed on the router, trusted for everything, and Terraform knew
// nothing about it. Without a certificate, the key does not get to the router.
func TestCertificateImportKeepsTheIdOnFailure(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, false)
	old := MikrotikItem{".id": "*A", "name": "old"}
	for _, tt := range []struct {
		name    string
		prepare func(c *certImportTestClient)
		id      string
		want    string // in the diagnostics; "" for an import that works
		key     bool   // the key gets to the router
	}{
		{"the upload of the key fails", func(c *certImportTestClient) { c.failCreate = testKeyContent }, "*1", "connection reset", true},
		{"the import of the key fails", func(c *certImportTestClient) { c.failImport = testKeyContent }, "*1", "unable to import", true},
		{"the reply to the key gets lost", func(c *certImportTestClient) { c.loseReply = testKeyContent }, "*1", "unexpected EOF", true},
		{"the reply to the certificate gets lost", func(c *certImportTestClient) { c.loseReply = testCertContent }, "*1", "unexpected EOF", false},
		{"the settings fail", func(c *certImportTestClient) { c.failUpdate = true }, "*1", "cannot change the certificate", false},
		{"the key is ignored", func(c *certImportTestClient) { c.ignoreKey = true }, "*1", `"web" has no private key`, true},
		{"the key is on a smart card", func(c *certImportTestClient) { c.smartCard = true }, "*1", "", true},
		{"another certificate", func(c *certImportTestClient) { c.certs["*A"] = copyItem(old) }, "*1", "", true},
		{"the lookup fails once", func(c *certImportTestClient) { c.failCertLists, c.failCertList = 1, io.EOF }, "*1", "", true},
		{"the lookup is refused", func(c *certImportTestClient) {
			c.failCertLists, c.failCertList = 1, errors.New("not enough permissions")
		}, "", "may be on the router outside the state: not enough permissions", false},
		{"the import of the certificate fails", func(c *certImportTestClient) { c.failImport = testCertContent }, "", "unable to import", false},
		{"no certificate", func(c *certImportTestClient) { c.noCert = true }, "", `imported no certificate for the name "web"`, false},
	} {
		for transportName, transport := range testTransports {
			t.Run(tt.name+"/"+transportName, func(t *testing.T) {
				c := newCertImportTestClient(transport)
				tt.prepare(c)
				d, diags := testCertImport(t, c, map[string]interface{}{
					"cert_file_content": testCertContent, "key_file_content": testKeyContent,
				})
				if d.Id() != tt.id {
					t.Errorf("id %q, want %q", d.Id(), tt.id)
				}
				if diags.HasError() != (tt.want != "") || !strings.Contains(fmt.Sprint(diags), tt.want) {
					t.Errorf("%v, want %q", diags, tt.want)
				}
				if tt.key != slices.Contains(c.written, testKeyContent) {
					t.Errorf("the router got %q", c.written)
				}
				if len(c.files) > 0 {
					t.Errorf("files on the router: %q", c.files)
				}
			})
		}
	}
}

// RouterOS can finish an import after its reply got lost, so the certificate is
// looked for again.
func TestCertificateImportLateCertificate(t *testing.T) {
	setCertImportTimes(t, true)
	c := newCertImportTestClient(TransportREST)
	looks := 0
	ids, err := newCertificates(context.Background(), "web", "", nil, true, lateCertTestClient{c, &looks})
	if !slices.Equal(ids, []string{"*1"}) || err != nil {
		t.Errorf("ids %q, error %v", ids, err)
	}
}

// The same for a whole import, and for the certificates in the file of a key.
func TestCertificateImportLateAfterLostReply(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, true)
	keyFile := testKeyContent + testOtherContent
	for lost, want := range map[string]string{testCertContent: "unexpected EOF", keyFile: "more new certificates"} {
		c := newCertImportTestClient(TransportREST)
		c.files["web.key"] = keyFile
		c.loseReply, c.lateCerts = lost, true
		d, diags := testCertImport(t, c, map[string]interface{}{"cert_file_content": testCertContent, "key_file_name": "web.key"})
		if d.Id() != "*1" || !strings.Contains(fmt.Sprint(diags), want) {
			t.Errorf("id %q, diagnostics %v, want %q", d.Id(), diags, want)
		}
	}
}

// lateCertTestClient has the certificate from the second print on.
type lateCertTestClient struct {
	*certImportTestClient
	looks *int
}

func (c lateCertTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if *c.looks++; *c.looks == 2 {
		c.addCert("web", "")
	}
	return c.certImportTestClient.SendRequest(method, url, item, result)
}

// A certificate that has the name already is not touched: with its id in the
// state, the replacement of a failed import would delete it.
func TestCertificateImportNameTaken(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	for transportName, transport := range testTransports {
		t.Run(transportName, func(t *testing.T) {
			c := newCertImportTestClient(transport)
			c.certs["*A"] = MikrotikItem{".id": "*A", "name": "web"}
			d, diags := testCertImport(t, c, map[string]interface{}{
				"cert_file_content": testCertContent, "key_file_content": testKeyContent,
			})
			if len(diags) != 1 || !strings.Contains(diags[0].Summary, `already has a certificate with the name "web" (id *A)`) {
				t.Errorf("diagnostics %v", diags)
			}
			if d.Id() != "" || len(c.written) > 0 || len(c.log) > 0 || len(c.certs) != 1 {
				t.Errorf("id %q, files %q, requests %q, certificates %v", d.Id(), c.written, c.log, c.certs)
			}
		})
	}
}

// RouterOS gives all certificates that it takes from a file the name, and tells about none that it skips.
func TestCertificateImportContents(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, false)
	const cert, key = testCertName, testKeyName
	for _, tt := range []struct {
		name    string
		block   map[string]interface{} // the contents of the files
		prepare func(c *certImportTestClient)
		id      string // in the state
		want    string // in the only diagnostic; "" for an import that works
		certs   int    // on the router
		imports int    // requests to import
	}{
		{"no key", map[string]interface{}{cert: testCertContent}, nil, "*1", "", 1, 1},
		{"certificate and key", map[string]interface{}{cert: testCertContent + testKeyContent}, nil, "*1", "", 1, 1},
		{"certificate and a key that is skipped", map[string]interface{}{cert: testCertContent + testKeyContent},
			func(c *certImportTestClient) { c.ignoreKey = true }, "*1", `"web" has no private key`, 1, 1},
		{"certificate and an encrypted key that is skipped",
			map[string]interface{}{cert: testCertContent + testPEM("ENCRYPTED PRIVATE KEY", "the private key")},
			func(c *certImportTestClient) { c.ignoreKey = true }, "*1", `"web" has no private key`, 1, 1},
		{"certificate and an indented key", map[string]interface{}{cert: testCertContent + "\t" + strings.ReplaceAll(testKeyContent, "\n", "\n\t")},
			nil, "*1", `"web" has no private key`, 1, 1},
		{"chain", map[string]interface{}{cert: testCertContent + testOtherContent}, nil, "", "has 2 certificates that are not on the router", 0, 0},
		{"chain with an issuer that the router has", map[string]interface{}{cert: testCertContent + testOtherContent, key: testKeyContent},
			addTestCert("ca", testOtherContent), "*2", "", 2, 2},
		{"chain whose certificate the router has", map[string]interface{}{cert: testCertContent + testOtherContent},
			addTestCert("old", testCertContent), "", `already has this certificate, with the name "old" (id *1)`, 1, 0},
		{"chain whose certificate the router has, with the key", map[string]interface{}{cert: testCertContent + testOtherContent, key: testKeyContent},
			addTestCert("old", testCertContent), "", `already has this certificate, with the name "old" (id *1)`, 1, 0},
		{"chain whose certificate the router has, issuer first", map[string]interface{}{cert: testOtherContent + testCertContent, key: testKeyContent},
			addTestCert("old", testCertContent), "", `already has this certificate, with the name "old" (id *1)`, 1, 0},
		{"chain with only the root missing", map[string]interface{}{cert: testCertContent + testOtherContent + testRootContent, key: testKeyContent},
			addTestCerts("old", testCertContent, "ca", testOtherContent), "", `already has this certificate, with the name "old" (id *1)`, 2, 0},
		{"chain with only the first issuer missing", map[string]interface{}{cert: testCertContent + testOtherContent + testRootContent},
			addTestCerts("old", testCertContent, "ca", testRootContent), "", `already has this certificate, with the name "old" (id *1)`, 2, 0},
		{"chain that the router has, issuers first", map[string]interface{}{cert: testRootContent + testOtherContent + testCertContent},
			addTestCerts("old", testCertContent, "ca", testOtherContent, "root", testRootContent), "", `already has this certificate, with the name "old" (id *1)`, 3, 0},
		{"chain with only its certificate missing", map[string]interface{}{cert: testRootContent + testOtherContent + testCertContent, key: testKeyContent},
			addTestCerts("ca", testOtherContent, "root", testRootContent), "*3", "", 3, 2},
		{"chain with a certificate that cannot be read", map[string]interface{}{cert: testCertContent + testPEM("CERTIFICATE", "not one")},
			addTestCert("old", testCertContent), "", "cannot tell which one to import", 1, 0},
		// RouterOS takes the other certificate and says nothing.
		{"chain with an indented certificate", map[string]interface{}{cert: indentPEM(testCertContent) + testOtherContent, key: testKeyContent},
			nil, "", "certificates in the text: 2, certificates that can be read: 1", 0, 0},
		{"chain with an indented issuer", map[string]interface{}{cert: testCertContent + indentPEM(testOtherContent), key: testKeyContent},
			nil, "", "certificates in the text: 2, certificates that can be read: 1", 0, 0},
		{"chain with an indented certificate that the router has", map[string]interface{}{cert: indentPEM(testCertContent) + testOtherContent},
			addTestCert("old", testCertContent), "", "certificates in the text: 2, certificates that can be read: 1", 1, 0},
		{"an indented certificate", map[string]interface{}{cert: indentPEM(testCertContent)}, nil, "", "certificates in the text: 1, certificates that can be read: 0", 0, 0},
		{"chain with a certificate without its first line", map[string]interface{}{cert: withoutFirstLine(testCertContent) + testOtherContent, key: testKeyContent},
			nil, "", "certificates in the text: 2, certificates that can be read: 1", 0, 0},
		{"chain with a trusted certificate", map[string]interface{}{cert: pemHeader(testCertContent, "TRUSTED CERTIFICATE") + testOtherContent, key: testKeyContent},
			nil, "", "certificates in the text: 2, certificates that can be read: 1", 0, 0},
		{"a key with an indented certificate", map[string]interface{}{cert: testCertContent, key: testKeyContent + indentPEM(testOtherContent)}, nil, "*1", "", 1, 2},
		{"the same certificate twice", map[string]interface{}{cert: testCertContent + testCertContent}, nil, "*1", "", 1, 1},
		{"a certificate that the router has", map[string]interface{}{cert: testCertContent},
			addTestCert("old", testCertContent), "", `already has this certificate, with the name "old" (id *1)`, 1, 0},
		{"a certificate that the router has with the name", map[string]interface{}{cert: testCertContent},
			addTestCert("web", testCertContent), "", `already has this certificate, with the name "web" (id *1)`, 1, 0},
		{"key with its certificate", map[string]interface{}{cert: testCertContent, key: testKeyContent + testCertContent}, nil, "*1", "", 1, 2},
		{"key with another certificate", map[string]interface{}{cert: testCertContent, key: testKeyContent + testOtherContent},
			nil, "", "key_file_content also has a certificate", 0, 0},
		{"key with a certificate that the router has", map[string]interface{}{cert: testCertContent, key: testKeyContent + testOtherContent},
			addTestCert("ca", testOtherContent), "*2", "", 2, 2},
	} {
		for transportName, transport := range testTransports {
			t.Run(tt.name+"/"+transportName, func(t *testing.T) {
				c := newCertImportTestClient(transport)
				if tt.prepare != nil {
					tt.prepare(c)
				}
				d, diags := testCertImport(t, c, tt.block)
				checkCertImport(t, c, d, diags, tt.id, tt.want, tt.certs, tt.imports)
			})
		}
	}
}

// The error of a text with a certificate that is skipped has nothing of the text.
func TestSkippedCertificates(t *testing.T) {
	a, b, key := testCertContent, testOtherContent, testKeyContent
	for name, tt := range map[string]struct {
		text string
		ok   bool
	}{
		"nothing":                     {"", true},
		"two":                         {a + b, true},
		"the same twice":              {a + a, true},
		"with the key":                {key + a, true},
		"with text":                   {"Bag Attributes\n    friendlyName: a\nsubject=CN=a\n" + a, true},
		"with a request":              {testPEM("CERTIFICATE REQUEST", "a request") + a, true},
		"CRLF":                        {strings.ReplaceAll(a+b, "\n", "\r\n"), true},
		"text after it":               {a + b + "subject=CN=b\n", true},
		"no final newline":            {a + strings.TrimSuffix(b, "\n"), true},
		"blank lines":                 {"\n\n" + a + "\n\n" + b + "\n\n", true},
		"the key between":             {a + key + b, true},
		"CRLF and the key":            {strings.ReplaceAll(key+a+"\n"+b, "\n", "\r\n"), true},
		"only the lines of it":        {strings.Replace(a, "\n", "\n  ", 3) + b, true}, // RouterOS takes that, too
		"first indented":              {indentPEM(a) + b, false},
		"second indented":             {a + indentPEM(b), false},
		"both indented":               {indentPEM(a + b), false},
		"last line indented":          {strings.Replace(a, "-----END", "  -----END", 1) + b, false},
		"on one line":                 {strings.TrimSuffix(a, "\n") + b, false},
		"cut":                         {a[:len(a)/2] + "\n" + b, false},
		"a wrong character":           {a[:100] + "!" + a[101:] + b, false},
		"a dash is missing":           {a[1:] + b, false},
		"no first line":               {withoutFirstLine(a) + b, false},
		"no first line, second":       {a + withoutFirstLine(b), false},
		"no first line, alone":        {withoutFirstLine(a), false},
		"no dashes in the first line": {strings.Replace(a, "-----BEGIN CERTIFICATE-----", "BEGIN CERTIFICATE", 1) + b, false},
		"no dashes after BEGIN":       {strings.Replace(a, "BEGIN CERTIFICATE-----", "BEGIN CERTIFICATE", 1) + b, false},
		"no last line":                {a[:strings.Index(a, "-----END")] + b, false},
		"no dashes in the last line":  {strings.Replace(a, "-----END CERTIFICATE-----", "END CERTIFICATE", 1) + b, false},
		"trusted":                     {pemHeader(a, "TRUSTED CERTIFICATE") + b, false},
		"X509":                        {pemHeader(a, "X509 CERTIFICATE") + b, false},
		"X509 issuer":                 {a + pemHeader(b, "X509 CERTIFICATE"), false},
		"X509, alone":                 {pemHeader(a, "X509 CERTIFICATE"), false},
		"a byte order mark":           {"\ufeff" + a + b, false},
		"commented out":               {"# " + a + b, false},
		"indented with the key":       {key + indentPEM(a) + b, false},
	} {
		err := skippedCertificates(tt.text)
		if (err == nil) != tt.ok {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil {
			continue
		}
		for _, line := range strings.Fields(tt.text) {
			if len(line) > 12 && strings.Contains(err.Error(), line) {
				t.Errorf("%s: the error has a line of the text: %v", name, err)
			}
		}
	}
}

// Which of the certificates in a text it is meant for.
func TestOwnCertificates(t *testing.T) {
	leaf, intermediate, root := testCertContent, testOtherContent, testRootContent
	leaf2 := newTestCertificate("other.example", false, nil).pem()
	root2 := newTestCertificate("root.example", true, nil).pem() // the same name, another key
	for _, tt := range []struct {
		name  string
		certs []string
		want  []string
	}{
		{"nothing", nil, nil},
		{"one", []string{leaf}, []string{leaf}},
		{"one that cannot be read", []string{testPEM("CERTIFICATE", "not one")}, []string{testPEM("CERTIFICATE", "not one")}},
		{"chain", []string{leaf, intermediate, root}, []string{leaf}},
		{"chain, root first", []string{root, intermediate, leaf}, []string{leaf}},
		{"chain with a gap", []string{root, leaf}, []string{leaf}},
		{"authorities", []string{root, intermediate}, []string{intermediate}},
		{"an authority with a new key", []string{root, root2}, []string{root, root2}},
		{"an issuer with the same name and another key", []string{root2, intermediate}, []string{root2, intermediate}},
		{"two that have nothing to do with each other", []string{leaf, leaf2}, []string{leaf, leaf2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ownCertificates(strings.Join(tt.certs, ""))
			want, _ := readPEM(strings.Join(tt.want, ""))
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("%q (%v), want %q", got, err, want)
			}
		})
	}
}

// An import that waits for another one sends nothing once Terraform is interrupted.
func TestCertificateImportInterruptedWhileWaiting(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	c := newCertImportTestClient(TransportREST)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan diag.Diagnostics)
	certImportMu.Lock()
	go func() {
		_, diags := testCertImportContext(t, ctx, c, map[string]interface{}{"cert_file_content": testCertContent, "key_file_content": testKeyContent})
		done <- diags
	}()
	cancel()
	certImportMu.Unlock()
	if diags := <-done; !strings.Contains(fmt.Sprint(diags), context.Canceled.Error()) || len(c.written) > 0 || len(c.log) > 0 {
		t.Errorf("diagnostics %v, files %q, requests %q", diags, c.written, c.log)
	}
}

// Without the number of certificates in the reply, only the content tells which certificate is the imported one.
func TestCertificateImportWithoutCount(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, false)
	for transportName, transport := range testTransports {
		t.Run(transportName, func(t *testing.T) {
			c := newCertImportTestClient(transport)
			c.noCount = true
			c.files["web.crt"] = testCertContent
			d, diags := testCertImport(t, c, map[string]interface{}{"cert_file_name": "web.crt", "key_file_content": testKeyContent})
			checkCertImport(t, c, d, diags, "", "did not say how many certificates it took", 1, 1)

			c = newCertImportTestClient(transport)
			c.noCount = true
			d, diags = testCertImport(t, c, map[string]interface{}{"cert_file_content": testCertContent, "key_file_content": testKeyContent})
			checkCertImport(t, c, d, diags, "*1", "", 1, 2)
		})
	}
}

const testCertName, testKeyName = "cert_file_content", "key_file_content"

func addTestCert(name, content string) func(c *certImportTestClient) {
	return func(c *certImportTestClient) {
		fingerprints, _ := readPEM(content)
		c.addCert(name, fingerprints[0])
	}
}

// addTestCerts takes names and contents in turn.
func addTestCerts(namesAndContents ...string) func(c *certImportTestClient) {
	return func(c *certImportTestClient) {
		for i := 0; i < len(namesAndContents); i += 2 {
			addTestCert(namesAndContents[i], namesAndContents[i+1])(c)
		}
	}
}

func checkCertImport(t *testing.T, c *certImportTestClient, d *schema.ResourceData, diags diag.Diagnostics, id, want string, certs, imports int) {
	t.Helper()
	if d.Id() != id {
		t.Errorf("id %q, want %q", d.Id(), id)
	}
	if want == "" && len(diags) > 0 || want != "" && (len(diags) != 1 || !strings.Contains(diags[0].Summary, want)) {
		t.Errorf("diagnostics %v, want %q", diags, want)
	}
	n := 0
	for _, request := range c.log {
		if strings.HasPrefix(request, "import ") {
			n++
		}
		if strings.HasPrefix(request, "remove ") {
			t.Errorf("the import removed a certificate: %q", c.log)
		}
	}
	if len(c.certs) != certs || n != imports {
		t.Errorf("%d imports, want %d; certificates %v, want %d", n, imports, c.certs, certs)
	}
	for certID, cert := range c.certs {
		if certID != id && (cert["trusted"] != "true" || cert["private-key"] != "") {
			t.Errorf("the provider changed another certificate: %v", cert)
		}
	}
}

// The files on the router are not known, only how many certificates RouterOS took from them.
func TestCertificateImportFileNames(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, false)
	for _, tt := range []struct {
		name, cert, key string
		prepare         func(c *certImportTestClient)
		id, want        string
		certs, imports  int
	}{
		{"certificate and key", testCertContent, testKeyContent, nil, "*1", "", 1, 2},
		{"chain", testCertContent + testOtherContent, testKeyContent, nil, "", `new certificates with the name "web" (id *1, *2)`, 2, 1},
		{"another client adds one with another name", testCertContent, testKeyContent, func(c *certImportTestClient) {
			c.meanwhile = func() { addTestCert("other", testOtherContent)(c) }
		}, "*2", "", 2, 2},
		{"another client adds one with the name", testCertContent, testKeyContent, func(c *certImportTestClient) {
			c.meanwhile = func() { addTestCert("web", testOtherContent)(c) }
		}, "", `new certificates with the name "web" (id *1, *2)`, 2, 1},
		{"a bad file, and another client adds one with the name", "not a certificate", testKeyContent, func(c *certImportTestClient) {
			c.meanwhile = func() { addTestCert("web", testOtherContent)(c) }
		}, "", "RouterOS imported no certificate", 1, 1},
		{"key with another certificate", testCertContent, testKeyContent + testOtherContent, nil,
			"*1", `more new certificates with the name "web" (id *2)`, 2, 2},
		{"key with its certificate", testCertContent, testKeyContent + testCertContent, nil, "*1", "", 1, 2},
	} {
		for transportName, transport := range testTransports {
			t.Run(tt.name+"/"+transportName, func(t *testing.T) {
				c := newCertImportTestClient(transport)
				c.files = map[string]string{"web.crt": tt.cert, "web.key": tt.key}
				if tt.prepare != nil {
					tt.prepare(c)
				}
				d, diags := testCertImport(t, c, map[string]interface{}{"cert_file_name": "web.crt", "key_file_name": "web.key"})
				checkCertImport(t, c, d, diags, tt.id, tt.want, tt.certs, tt.imports)
			})
		}
	}
}

// Without the reply, a certificate of a file on the router cannot be told from the one of another client.
func TestCertificateImportFileNameLostReply(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, false)
	c := newCertImportTestClient(TransportREST)
	c.files["web.crt"], c.loseReply = testCertContent, testCertContent
	d, diags := testCertImport(t, c, map[string]interface{}{"cert_file_name": "web.crt"})
	if text := fmt.Sprint(diags); d.Id() != "" || !strings.Contains(text, "unexpected EOF") || !strings.Contains(text, "(id *1)") ||
		strings.Contains(text, "did not say how many") {
		t.Errorf("id %q, diagnostics %v", d.Id(), diags)
	}
}

// The content of a key can go with a certificate from a file on the router.
func TestCertificateImportKeyContentForFileName(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, false)
	for _, tt := range []struct {
		key, want      string
		certs, imports int
	}{
		{testKeyContent + testCertContent, "", 1, 2},
		{testKeyContent + testOtherContent, "key_file_content also has a certificate", 1, 1},
	} {
		c := newCertImportTestClient(TransportREST)
		c.files["web.crt"] = testCertContent
		d, diags := testCertImport(t, c, map[string]interface{}{"cert_file_name": "web.crt", "key_file_content": tt.key})
		checkCertImport(t, c, d, diags, "*1", tt.want, tt.certs, tt.imports)
	}
}

// Another client adds a certificate with the name during the import. It is not taken into the state, not changed and
// not removed.
func TestCertificateImportOtherClient(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, false)
	for _, tt := range []struct {
		name     string
		prepare  func(c *certImportTestClient)
		id, want string
		certs    int
	}{
		{"both", func(*certImportTestClient) {}, "*2", "", 2},
		{"ours is not imported", func(c *certImportTestClient) { c.noCert = true }, "", "imported no certificate", 1},
		{"ours fails", func(c *certImportTestClient) { c.failImport = testCertContent }, "", "unable to import", 1},
	} {
		for transportName, transport := range testTransports {
			t.Run(tt.name+"/"+transportName, func(t *testing.T) {
				c := newCertImportTestClient(transport)
				c.meanwhile = func() { addTestCert("web", testOtherContent)(c) }
				tt.prepare(c)
				d, diags := testCertImport(t, c, map[string]interface{}{"cert_file_content": testCertContent})
				checkCertImport(t, c, d, diags, tt.id, tt.want, tt.certs, 1)
			})
		}
	}
}

// Of two resources with the same name, one gets its certificate and the other one an error.
func TestCertificateImportSameNameTwice(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	setCertImportTimes(t, false)
	c := newCertImportTestClient(TransportREST)
	locked := &lockedTestClient{Client: c}
	ids, failed := make([]string, 2), make([]bool, 2)
	var wg sync.WaitGroup
	for i, content := range []string{testCertContent, testOtherContent} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, diags := testCertImport(t, locked, map[string]interface{}{"cert_file_content": content})
			ids[i], failed[i] = d.Id(), strings.Contains(fmt.Sprint(diags), `already has a certificate with the name "web" (id *1)`)
		}()
	}
	wg.Wait()
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"", "*1"}) || failed[0] == failed[1] || len(c.certs) != 1 {
		t.Errorf("ids %q, failed %v, certificates %v", ids, failed, c.certs)
	}
}

// lockedTestClient takes one request at a time.
type lockedTestClient struct {
	Client
	mu sync.Mutex
}

func (c *lockedTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	time.Sleep(5 * time.Millisecond) // lets the other resource in between two requests
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Client.SendRequest(method, url, item, result)
}

// The next apply replaces a certificate whose key failed. Until then it has the
// trust settings of the configuration.
func TestCertificateImportReplacedAfterFailure(t *testing.T) {
	if os.Getenv("TF_ACC") != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	setCertImportTimes(t, false)
	config := fmt.Sprintf(`
resource "routeros_system_certificate" "test" {
  name        = "web"
  common_name = "web.example"
  trusted     = false
  import {
    cert_file_content = %q
    key_file_content  = %q
  }
}`, testCertContent, testKeyContent)
	cert, key := "import "+testCertContent, "import "+testKeyContent
	for transportName, transport := range testTransports {
		t.Run(transportName, func(t *testing.T) {
			c := newCertImportTestClient(transport)
			c.failImport = testKeyContent
			c.certs["*A"] = MikrotikItem{".id": "*A", "name": "old"}
			testRuleUnitTest(t, Provider(), c,
				resource.TestStep{Config: config, ExpectError: regexp.MustCompile("unable to import")},
				resource.TestStep{
					PreConfig: func() {
						if c.certs["*1"]["trusted"] != "false" {
							t.Errorf("the certificate without its key is trusted: %v", c.certs["*1"])
						}
						c.failImport = ""
					},
					Config: config,
					Check: func(*tfstate.State) error {
						want := []string{cert, "set trusted=false", key, "remove *1", cert, "set trusted=false", key}
						if !slices.Equal(c.log, want) || len(c.certs) != 2 {
							return fmt.Errorf("the router got %q, want %q; certificates %v", c.log, want, c.certs)
						}
						return nil
					},
				})
			if len(c.certs) != 1 || c.certs["*A"] == nil {
				t.Errorf("certificates after the destroy: %v", c.certs)
			}
		})
	}
}

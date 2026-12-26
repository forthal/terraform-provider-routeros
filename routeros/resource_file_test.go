package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testFile = "routeros_file.test"

func TestAccFileTest_basic(t *testing.T) {

	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/file", "routeros_file"),
				Steps: []resource.TestStep{
					{
						Config: testAccFileConfig("test"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testFile),
							resource.TestCheckResourceAttr(testFile, "name", "test"),
						),
					},
					{
						// RouterOS gives a renamed file another id: the
						// update finds it again by its new name.
						Config: testAccFileConfig("test-renamed"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testFile, plancheck.ResourceActionUpdate),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testFile, "name", "test-renamed"),
							resource.TestCheckResourceAttr(testFile, "contents", "This is a test"),
							testCheckRouterItemAttr(testFile, "/file", "name", "test-renamed"),
							testCheckRouterItemAttr(testFile, "/file", "contents", "This is a test"),
							testCheckNoFile("test"),
						),
					},
					{
						Config: testAccFileConfig("test-renamed"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						// RouterOS stores //test-slash as test-slash.
						Config: testAccFileConfig("//test-slash"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testFile, plancheck.ResourceActionUpdate),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testFile, "/file", "name", "test-slash"),
							testCheckRouterItemAttr(testFile, "/file", "contents", "This is a test"),
							testCheckNoFile("test-renamed"),
						),
					},
					{
						Config: testAccFileConfig("//test-slash"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						// The name is not cut at #, & or a space, nor + or
						// % read as an escape (the router item is read by
						// its id).
						Config: testAccFileConfig(testFileSpecialName),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testFile, plancheck.ResourceActionUpdate),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testFile, "name", testFileSpecialName),
							testCheckRouterItemAttr(testFile, "/file", "name", testFileSpecialName),
							testCheckRouterItemAttr(testFile, "/file", "contents", "This is a test"),
							testCheckNoFile("test-slash"),
						),
					},
					{
						Config: testAccFileConfig(testFileSpecialName),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						// RouterOS refuses a name another file has, and
						// both files stay.
						Config:      testAccFileConfig("test-other"),
						ExpectError: regexp.MustCompile("file already exists"),
					},
					{
						Config: testAccFileConfig(testFileSpecialName),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testFile, "/file", "name", testFileSpecialName),
							testCheckRouterItemAttr("routeros_file.other", "/file", "contents", "Another file"),
						),
					},
				},
			})
		})
	}
}

// testFileImportSteps import a file the configuration gives no contents, rename
// it, and then give it contents. add puts the file on the router, and contents
// checks what a file has there.
func testFileImportSteps(provider string, add func(), contents func(name, want string) resource.TestCheckFunc) []resource.TestStep {
	config := func(name, contents string) string {
		return fmt.Sprintf("%s\nresource \"routeros_file\" \"test\" {\n  name = %q\n  %s\n}\n", provider, name, contents)
	}
	return []resource.TestStep{
		{
			PreConfig:          add,
			Config:             config("t040.txt", ""),
			ResourceName:       testFile,
			ImportState:        true,
			ImportStateId:      "name=t040.txt",
			ImportStatePersist: true,
		},
		{
			Config: config("t040.txt", ""),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: contents("t040.txt", "keep me"),
		},
		{
			Config: config("t040-renamed.txt", ""),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testFile, plancheck.ResourceActionUpdate)},
			},
			Check: contents("t040-renamed.txt", "keep me"),
		},
		{
			Config: config("t040-renamed.txt", `contents = "new"`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testFile, plancheck.ResourceActionReplace)},
			},
			Check: contents("t040-renamed.txt", "new"),
		},
		{
			// The contents left out again: the file stays.
			Config: config("t040-renamed.txt", ""),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
			Check: contents("t040-renamed.txt", "new"),
		},
		{
			// Written as empty, they are a change.
			Config: config("t040-renamed.txt", `contents = ""`),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testFile, plancheck.ResourceActionReplace)},
			},
			Check: contents("t040-renamed.txt", ""),
		},
	}
}

// An imported file stays as it is when the configuration has no contents. It
// was replaced by an empty one.
func TestAccFileTest_importWithoutContents(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/file", "routeros_file"),
				Steps: testFileImportSteps(providerConfig, func() {
					c, closeClient, err := testRouterClient()
					if err != nil {
						t.Fatal(err)
					}
					defer closeClient()
					if _, diags := fileCreate(t.Context(), "t040.txt", "keep me", c); diags.HasError() {
						t.Fatal(diags)
					}
				}, func(_, want string) resource.TestCheckFunc {
					if want == "" {
						return testCheckRouterItemNoValue(testFile, "/file", "contents", false)
					}
					return testCheckRouterItemAttr(testFile, "/file", "contents", want)
				}),
			})
		})
	}
}

func TestFileImportWithoutContents(t *testing.T) {
	c := &fileTestClient{files: map[string]MikrotikItem{}}
	testRuleUnitTest(t, Provider(), c, testFileImportSteps("", func() {
		c.files[fileTestId("t040.txt")] = MikrotikItem{".id": fileTestId("t040.txt"), "name": "t040.txt", "contents": "keep me"}
	}, func(name, want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if f := c.files[fileTestId(name)]; len(c.files) != 1 || f == nil || f["contents"] != want {
				return fmt.Errorf("files on the router: %v, want %s with %q", c.files, name, want)
			}
			return nil
		}
	})...)
}

// testFileSpecialName has the characters a query in a URL cuts or reads
// otherwise.
const testFileSpecialName = "R&D #2+%41.txt"

// testCheckNoFile checks that the router has no file with the name.
func testCheckNoFile(name string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, err := testProviderClient()
		if err != nil {
			return err
		}
		res, err := PrintItems("/file", []string{"name=" + name}, nil, c)
		if err != nil {
			return err
		}
		for _, f := range res {
			if f["name"] == name {
				return fmt.Errorf("the router still has the file %q", name)
			}
		}
		return nil
	}
}

func testAccFileConfig(name string) string {
	return fmt.Sprintf(`%v

resource "routeros_file" "test" {
  name     = %q
  contents = "This is a test"
}

resource "routeros_file" "other" {
  name     = "test-other"
  contents = "Another file"
}
`, providerConfig, name)
}

// fileTestClient keeps files as RouterOS does: the id of a file is made from
// its name, so a rename gives the file another id.
type fileTestClient struct {
	mu    sync.Mutex
	files map[string]MikrotikItem
	// printErrs fails as many prints of /file with a reset connection
	// before one goes through; printErr fails every print with it, as the
	// router reports an error. prints counts the prints.
	printErrs int
	printErr  error
	prints    int
}

func fileTestId(name string) string { return "*" + name }

func (c *fileTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *fileTestClient) GetTransport() TransportType  { return TransportREST }
func (c *fileTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch method {
	case crudCreate:
		f := copyItem(item)
		f["name"] = fileTestName(f["name"])
		f[".id"] = fileTestId(f["name"])
		c.files[f[".id"]] = f
		*result.(*MikrotikItem) = copyItem(f)
	case crudRead:
		var res []MikrotikItem
		for _, f := range c.files {
			match := true
			for _, q := range url.Query {
				k, v, _ := strings.Cut(strings.TrimPrefix(q, "?"), "=")
				match = match && f[k] == v
			}
			if match {
				res = append(res, copyItem(f))
			}
		}
		*result.(*[]MikrotikItem) = res
	case crudUpdate:
		// A PATCH of /file/<id> renames the file, then reads it back by the
		// id it names and answers 404, as RouterOS does.
		if err := c.set(url.Path[strings.LastIndex(url.Path, "/")+1:], item); err != nil {
			return err
		}
		return fmt.Errorf("PATCH returned response code: 404, message: 'Not Found'")
	case crudPost:
		switch url.Path {
		case "/file/set":
			return c.set(item[".id"], item)
		case "/file/print":
			c.prints++
			if c.printErr != nil {
				return c.printErr
			}
			if c.printErrs > 0 {
				c.printErrs--
				return &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
			}
			var query []string
			if err := json.Unmarshal([]byte(item[restQueryKey]), &query); err != nil {
				return err
			}
			var res []MikrotikItem
			for _, f := range c.files {
				match := true
				for _, q := range query {
					k, v, _ := strings.Cut(q, "=")
					match = match && f[k] == v
				}
				if match {
					res = append(res, copyItem(f))
				}
			}
			*result.(*[]MikrotikItem) = res
			return nil
		}
		return fmt.Errorf("unexpected POST %s", url.Path)
	case crudRemove:
		delete(c.files, item[".id"])
	}
	return nil
}

// set changes the file with the id, which gets another id when its name changes.
func (c *fileTestClient) set(id string, item MikrotikItem) error {
	f, ok := c.files[id]
	if !ok {
		return fmt.Errorf("no such item (%s)", id)
	}
	if _, ok := item["contents"]; ok {
		return fmt.Errorf("an update sends the contents")
	}
	if n, ok := item["name"]; ok {
		n = fileTestName(n)
		if other, ok := c.files[fileTestId(n)]; ok && other[".id"] != id {
			return fmt.Errorf("failure: file already exists")
		}
	}
	delete(c.files, id)
	for k, v := range item {
		if k != ".id" {
			f[k] = v
		}
	}
	f["name"] = fileTestName(f["name"])
	f[".id"] = fileTestId(f["name"])
	c.files[f[".id"]] = f
	return nil
}

// fileTestName is a name as RouterOS stores it (7.24-7.26): no leading slash,
// one slash between directories.
func fileTestName(n string) string {
	for strings.Contains(n, "//") {
		n = strings.ReplaceAll(n, "//", "/")
	}
	return strings.TrimPrefix(n, "/")
}

// A renamed file keeps its contents and stays in the state: RouterOS gives it
// another id, which the update finds by the new name.
func TestFileRenameKeepsFile(t *testing.T) {
	c := &fileTestClient{files: map[string]MikrotikItem{}}
	config := func(name string) string {
		return fmt.Sprintf(`
resource "routeros_file" "test" {
  name     = %q
  contents = "This is a test"
}
`, name)
	}

	testRuleUnitTest(t, Provider(), c,
		resource.TestStep{Config: config("a.txt")},
		resource.TestStep{
			Config: config("b.txt"),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(testFile, plancheck.ResourceActionUpdate),
				},
			},
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(testFile, "id", fileTestId("b.txt")),
				resource.TestCheckResourceAttr(testFile, "contents", "This is a test"),
				func(*terraform.State) error {
					if len(c.files) != 1 || c.files[fileTestId("b.txt")] == nil {
						return fmt.Errorf("files on the router: %v", c.files)
					}
					return nil
				},
			),
		},
		resource.TestStep{Config: config("b.txt"), PlanOnly: true},
		// RouterOS stores //c.txt as c.txt: the update finds it so, and the
		// name written with slashes shows no change.
		resource.TestStep{
			Config: config("//c.txt"),
			Check:  resource.TestCheckResourceAttr(testFile, "id", fileTestId("c.txt")),
		},
		resource.TestStep{Config: config("//c.txt"), PlanOnly: true},
		resource.TestStep{Config: config("c.txt"), PlanOnly: true},
	)
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"a.txt":         "a.txt",
		"/a.txt":        "a.txt",
		"//a.txt":       "a.txt",
		"d1//a.txt":     "d1/a.txt",
		"/d1///d2/a":    "d1/d2/a",
		" a.txt":        " a.txt",
		"D1/a.txt":      "D1/a.txt",
		"b#2&R+%41.txt": "b#2&R+%41.txt",
	} {
		if got := fileName(in); got != want {
			t.Errorf("fileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFileIdByName(t *testing.T) {
	ctx := context.Background()
	c := &fileTestClient{files: map[string]MikrotikItem{
		"*1": {".id": "*1", "name": "one"},
		"*2": {".id": "*2", "name": "two"},
		"*3": {".id": "*3", "name": "two"},
	}}

	if id, err := fileIdByName(ctx, "one", c); err != nil || id != "*1" {
		t.Errorf("one: got %q, %v, want *1", id, err)
	}
	if id, err := fileIdByName(ctx, "//one", c); err != nil || id != "*1" {
		t.Errorf("//one: got %q, %v, want *1", id, err)
	}
	if _, err := fileIdByName(ctx, "none", c); err == nil || !strings.Contains(err.Error(), "no file") {
		t.Errorf("none: got %v, want an error that no file was found", err)
	}
	if _, err := fileIdByName(ctx, "two", c); err == nil || !strings.Contains(err.Error(), "2 files") {
		t.Errorf("two: got %v, want an error that 2 files were found", err)
	}

	// A request that fails on the way is tried again.
	c.printErrs, c.prints = 2, 0
	if id, err := fileIdByName(ctx, "one", c); err != nil || id != "*1" || c.prints != 3 {
		t.Errorf("one after 2 reset connections: got %q, %v after %d prints, want *1 after 3", id, err, c.prints)
	}

	// An error the router reports is not.
	c.printErr, c.prints = fmt.Errorf("POST returned response code: 400, message: 'Bad Request'"), 0
	if _, err := fileIdByName(ctx, "one", c); err == nil || !strings.Contains(err.Error(), "Bad Request") || c.prints != 1 {
		t.Errorf("router error: got %v after %d prints, want the error after 1", err, c.prints)
	}
	c.printErr = nil

	// Cancelling stops the tries before fileLookupTimeout.
	c.printErrs = 1 << 30
	cctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := fileIdByName(cctx, "one", c); err == nil || time.Since(start) > 2*time.Second {
		t.Errorf("cancelled: got %v after %v, want an error within 2s", err, time.Since(start))
	}

	// The tries end at fileLookupTimeout with the last error.
	defer func(d time.Duration) { fileLookupTimeout = d }(fileLookupTimeout)
	fileLookupTimeout = time.Second
	if _, err := fileIdByName(ctx, "one", c); err == nil || !strings.Contains(err.Error(), "connection reset") {
		t.Errorf("timeout: got %v, want the reset connection", err)
	}
}

func TestFileTransportError(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{&net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}, true},
		{fmt.Errorf("reconnecting to the API after EOF: %w", &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}), true},
		{io.EOF, true},
		{fmt.Errorf("read: %w", syscall.ECONNRESET), true},
		{&routeros.DeviceError{}, false},
		{fmt.Errorf("POST 'https://r/rest/file/print' returned response code: 400, message: 'Bad Request'"), false},
	} {
		if got := transportError(tc.err); got != tc.want {
			t.Errorf("transportError(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

// Over REST the name of the file is sent in the body, not in the URL. The
// router has a file named b, which a URL query cut at # would find for b#2.txt.
func TestFileIdByNameREST(t *testing.T) {
	files := []MikrotikItem{
		{".id": "*1", "name": "b"},
		{".id": "*2", "name": "R"},
		{".id": "*3", "name": "b#2.txt"},
		{".id": "*4", "name": "R&D.txt"},
		{".id": "*5", "name": "a+b%41.txt"},
	}
	filter := func(name string) []MikrotikItem {
		var res []MikrotikItem
		for _, f := range files {
			if f["name"] == name {
				res = append(res, f)
			}
		}
		return res
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var res []MikrotikItem
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/file":
			// Read as a form, where + is a space; RouterOS takes it for a plus.
			res = filter(r.URL.Query().Get("name"))
		case r.Method == http.MethodPost && r.URL.Path == "/rest/file/print":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Query []string `json:".query"`
			}
			if json.Unmarshal(body, &req) != nil || len(req.Query) != 1 || !strings.HasPrefix(req.Query[0], "name=") {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":400,"message":"Bad Request"}`))
				return
			}
			res = filter(strings.TrimPrefix(req.Query[0], "name="))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":404,"message":"Not Found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	defer srv.Close()

	c := &RestClient{ctx: context.Background(), HostURL: srv.URL, Transport: TransportREST, Client: srv.Client()}
	for _, f := range files[2:] {
		if id, err := fileIdByName(context.Background(), f["name"], c); err != nil || id != f[".id"] {
			t.Errorf("%s: got %q, %v, want %s", f["name"], id, err, f[".id"])
		}
	}
}

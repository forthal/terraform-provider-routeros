package routeros

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// A service of RouterOS can hang: that of DHCPv6 answered nothing for up to a minute after a change of a binding, and held
// up the requests to other menus, too. The test of the resource then ends at the first request without an answer, says
// which one it is, and leaves the router as the next test needs it.

var (
	lifecycleTimeout = 30 * time.Second // for one request
	hangEnds         = 3 * time.Minute  // for the router to answer again
	hangPause        = 2 * time.Second
)

// hangWatch sees the requests of the provider in one test.
type hangWatch struct {
	mu      sync.Mutex
	menu    string          // of the resource
	hung    string          // the first request without an answer
	path    string          // where it was to add an item
	sent    MikrotikItem    // and which one
	before  map[string]bool // the IDs that were there before, nil where the menu could not be read
	created [][2]string     // the menu and the ID of each new item
}

// hangClient is the client of the provider in such a test.
type hangClient struct {
	Client
	watch *hangWatch
}

func timedOut(err error) bool {
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}

// under is for usesSafeMode and testPlainClient.
func (c hangClient) under() Client { return c.Client }

func (c hangClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result any) error {
	c.watch.mu.Lock()
	hung := c.watch.hung
	c.watch.mu.Unlock()
	if hung != "" {
		return fmt.Errorf("not sent, as RouterOS did not answer %s", hung)
	}
	var before map[string]bool
	if method == crudCreate { // An item without a name or a comment is known by its new ID only.
		items, err := ReadItems(nil, url.Path, c.Client)
		if timedOut(err) { // Then the item is not sent at all.
			c.watch.mu.Lock()
			defer c.watch.mu.Unlock()
			c.watch.hung = cmp.Or(c.watch.hung, "GET "+url.Path)
			return err
		}
		if err == nil {
			before = map[string]bool{}
			for _, item := range *items {
				before[item[".id"]] = true
			}
		}
	}
	err := c.Client.SendRequest(method, url, item, result)
	c.watch.mu.Lock()
	defer c.watch.mu.Unlock()
	if timedOut(err) && c.watch.hung == "" {
		c.watch.hung = strings.TrimSpace(restMethodName[method] + " " + url.Path)
		if method == crudCreate {
			c.watch.path, c.watch.sent, c.watch.before = url.Path, item, before
		}
	}
	if created, ok := result.(*MikrotikItem); ok && err == nil && method == crudCreate {
		for _, field := range []string{"ret", ".id"} {
			if id := (*created)[field]; id != "" {
				c.watch.created = append(c.watch.created, [2]string{url.Path, id})
				break
			}
		}
	}
	return err
}

// watchHangs has the provider of a test wait less for an answer, and only for one. The clean-up that it registers has to
// run before the others that talk to the router: call it after them.
func watchHangs(t *testing.T, menu string) (watched func(p *schema.Provider) *schema.Provider) {
	watch := &hangWatch{menu: menu}
	t.Cleanup(func() { watch.afterHang(t) })
	return func(p *schema.Provider) *schema.Provider {
		before := p.ConfigureContextFunc
		t.Cleanup(func() { p.ConfigureContextFunc = before })
		p.ConfigureContextFunc = func(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
			if err := d.Set("rest_timeout", int(lifecycleTimeout.Seconds())); err != nil {
				return nil, diag.FromErr(err)
			}
			meta, diags := NewClient(ctx, d)
			switch c := meta.(type) {
			case *bulkReadClient:
				c.Client = hangClient{c.Client, watch}
			case Client:
				meta = hangClient{c, watch}
			}
			return meta, diags
		}
		return p
	}
}

// hangReport is what afterHang needs of a testing.T.
type hangReport interface {
	Errorf(format string, args ...any)
	Logf(format string, args ...any)
}

// afterHang names the request, waits until the menu answers again, and removes what the test has added.
func (w *hangWatch) afterHang(t hangReport) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hung == "" {
		return
	}
	t.Errorf("RouterOS has not answered %s within %s: the test ended there", w.hung, lifecycleTimeout)
	var c Client
	items := &[]MikrotikItem{}
	for start := time.Now(); ; {
		client, closeClient, err := testRouterClientWith(map[string]any{"rest_timeout": 5})
		if err == nil {
			if _, err = ReadItems(nil, w.menu, client); err == nil && w.path != "" {
				items, err = ReadItems(nil, w.path, client)
			}
			if err == nil {
				t.Logf("it answers again after another %s", time.Since(start).Round(time.Second))
				c = client
				defer closeClient()
				break
			}
			closeClient()
		}
		if time.Since(start) > hangEnds {
			t.Errorf("and it does not answer after another %s, so nothing was cleaned up: %v", hangEnds, err)
			return
		}
		time.Sleep(hangPause)
	}
	// The request without an answer can have added the item, too: one that was not there before, or without
	// that knowledge one with a name or a comment of the test.
	for _, item := range *items {
		id := item[".id"]
		isNew := w.before != nil && !w.before[id] && !BoolFromMikrotikJSON(item["dynamic"])
		if w.before == nil {
			isNew = slices.ContainsFunc([]string{KeyName, KeyComment}, func(field string) bool {
				return strings.HasPrefix(w.sent[field], "lifecycle") && item[field] == w.sent[field]
			})
		}
		if isNew && id != "" {
			w.created = append(w.created, [2]string{w.path, id})
		}
	}
	if w.path != "" && w.before == nil {
		t.Errorf("nobody knows what %s had before the request, so an item without a name or a comment of the test can be left there", w.path)
	}
	slices.Reverse(w.created)
	for i, item := range w.created {
		if slices.Contains(w.created[:i], item) {
			continue
		}
		id := &ItemId{Id, item[1]}
		found, err := ReadItems(id, item[0], c)
		if err == nil && len(*found) == 0 {
			continue // The test has removed it.
		}
		if err == nil {
			err = DeleteItem(id, item[0], c)
		}
		if err != nil {
			t.Errorf("the item %s of %s is left on the router: %v", item[1], item[0], err)
			continue
		}
		t.Logf("removed %s of %s, which the test had added", item[1], item[0])
	}
}

// menuClient answers from a list of items. An add in hangs adds its item without an answer.
type menuClient struct {
	Client
	items []MikrotikItem
	hangs bool
	blind bool // the menu cannot be read
	sent  []crudMethod
}

type lostAnswer struct{ error }

func (lostAnswer) Timeout() bool   { return true }
func (lostAnswer) Temporary() bool { return true }

func (c *menuClient) GetTransport() TransportType { return TransportREST }

func (c *menuClient) SendRequest(method crudMethod, _ *URL, item MikrotikItem, result any) error {
	c.sent = append(c.sent, method)
	switch method {
	case crudRead:
		if c.blind {
			return errors.New("no such command")
		}
		*result.(*[]MikrotikItem) = slices.Clone(c.items)
	case crudCreate:
		item = maps.Clone(item)
		item[".id"] = fmt.Sprintf("*%d", len(c.items)+1)
		c.items = append(c.items, item)
		if c.hangs {
			return lostAnswer{errors.New("no answer")}
		}
		*result.(*MikrotikItem) = item
	}
	return nil
}

type hangReported struct{ errors, logs []string }

func (r *hangReported) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}
func (r *hangReported) Logf(format string, args ...any) {
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
}

// After a request without an answer nothing more reaches the router, the test fails for it, and the item that the request
// added all the same goes: by its new ID, also without a name or a comment, or else the test says what can be left.
func TestAfterHang(t *testing.T) {
	const path = "/system/ntp/client/servers"
	old := MikrotikItem{".id": "*1", "address": "192.0.2.9"}
	for _, tt := range []struct {
		name   string
		blind  bool
		sent   MikrotikItem
		left   int // items on the router afterwards
		errors []string
	}{
		{"by its ID", false, MikrotikItem{"address": "192.0.2.1"}, 1, []string{"has not answered PUT " + path}},
		{"by its comment", true, MikrotikItem{"address": "192.0.2.1", "comment": "lifecycle"}, 1,
			[]string{"has not answered PUT " + path, "can be left there"}},
		{"not known", true, MikrotikItem{"address": "192.0.2.1"}, 2, []string{"has not answered PUT " + path, "can be left there"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycle{path: path}})
			router := &menuClient{items: []MikrotikItem{old}, hangs: true, blind: tt.blind}
			watch := &hangWatch{menu: path}
			c := hangClient{router, watch}
			if err := c.SendRequest(crudCreate, &URL{Path: path}, tt.sent, &MikrotikItem{}); !timedOut(err) {
				t.Fatalf("the add: %v", err)
			}
			requests := len(router.sent)
			for _, method := range []crudMethod{crudRead, crudCreate, crudUpdate, crudDelete} {
				if err := c.SendRequest(method, &URL{Path: path}, tt.sent, nil); err == nil || !strings.Contains(err.Error(), "not sent, as RouterOS did not answer PUT "+path) {
					t.Errorf("after the hang: %v", err)
				}
			}
			if len(router.sent) != requests {
				t.Errorf("%d requests reached the router after the hang", len(router.sent)-requests)
			}
			f.menus[path] = router.items // It answers again.
			report := &hangReported{}
			watch.afterHang(report)
			if len(f.menus[path]) != tt.left || f.menus[path][0][".id"] != "*1" {
				t.Errorf("the router has %v, want %d item(s) and the one from before", f.menus[path], tt.left)
			}
			if len(report.errors) != len(tt.errors) {
				t.Fatalf("errors %q, want %q", report.errors, tt.errors)
			}
			for i, want := range tt.errors {
				if !strings.Contains(report.errors[i], want) {
					t.Errorf("error %q, want %q", report.errors[i], want)
				}
			}
		})
	}
	report := &hangReported{}
	(&hangWatch{menu: path}).afterHang(report)
	if len(report.errors)+len(report.logs) > 0 {
		t.Errorf("without a hang: %q %q", report.errors, report.logs)
	}
}

// Safe Mode and the checks know the client under the watch.
func TestHangClientUnder(t *testing.T) {
	api := &ApiClient{}
	safe := &safeModeClient{ApiClient: api}
	for _, c := range []Client{hangClient{safe, nil}, &bulkReadClient{Client: hangClient{safe, nil}}, hangClient{&bulkReadClient{Client: safe}, nil}} {
		if !usesSafeMode(c) || testPlainClient(c) != Client(api) {
			t.Errorf("%T: Safe Mode %v, the client of the checks is %T", c, usesSafeMode(c), testPlainClient(c))
		}
	}
	if c := (hangClient{api, nil}); usesSafeMode(c) || testPlainClient(c) != Client(api) {
		t.Errorf("without Safe Mode: %v, %T", usesSafeMode(c), testPlainClient(c))
	}
}

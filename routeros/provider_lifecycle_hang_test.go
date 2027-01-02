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
	menu    string // of the resource
	hung    []hungRequest
	created []*sentItem
}

// hungRequest is one without an answer. Several can wait at once, each in a menu of its own.
type hungRequest struct {
	name   string
	add    *sentItem       // of an add
	before map[string]bool // the IDs that were there before it, and which of them are dynamic; nil where nobody knows
}

// sentItem is an item that the test has added, or can have, with every value that it has sent for each field. The last
// one of a change without an answer can be there or not.
type sentItem struct {
	path, id string
	values   map[string][]string
	removed  bool // RouterOS has confirmed it
}

func newSentItem(path, id string, item MikrotikItem) *sentItem {
	i := &sentItem{path: path, id: id, values: map[string][]string{}}
	i.send(item)
	return i
}

// named tells whether a change or a removal is of this item: REST has the number in the path, and the API in the item or
// the query. A certificate and a file have a remove of their own.
func (i *sentItem) named(url *URL, item MikrotikItem) bool {
	return url.Path == i.path+"/"+i.id || (url.Path == i.path || url.Path == i.path+"/remove") &&
		(item[".id"] == i.id || item["numbers"] == i.id || slices.Contains(url.Query, "=.id="+i.id))
}

func (i *sentItem) send(item MikrotikItem) {
	for field, value := range item {
		if name, unset := strings.CutPrefix(field, "!"); unset {
			field, value = name, ""
		}
		if field != ".id" && !slices.Contains(noSettings, field) {
			i.values[field] = append(i.values[field], value)
		}
	}
}

// is tells whether an item of the router has everything that the test sent. A value that RouterOS shows in a form of its
// own can make it false: then a person looks at the item, and nobody removes that of somebody else.
func (i *sentItem) is(item MikrotikItem) bool {
	words := func(s string) []string { return slices.Sorted(strings.SplitSeq(strings.ToLower(s), ",")) }
	for field, values := range i.values {
		if !slices.ContainsFunc(values, func(v string) bool {
			return sameAsWritten(item[field], v) || slices.Equal(words(item[field]), words(v))
		}) {
			return false
		}
	}
	return len(i.values) > 0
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
	hung := slices.Clone(c.watch.hung)
	c.watch.mu.Unlock()
	if len(hung) > 0 {
		return fmt.Errorf("not sent, as RouterOS did not answer %s", hung[0].name)
	}
	var before map[string]bool
	if method == crudCreate {
		items, err := ReadItems(nil, url.Path, c.Client)
		if timedOut(err) { // Then the item is not sent at all.
			c.watch.mu.Lock()
			defer c.watch.mu.Unlock()
			c.watch.hung = append(c.watch.hung, hungRequest{name: "GET " + url.Path})
			return err
		}
		if err == nil {
			before = map[string]bool{}
			for _, item := range *items {
				before[item[".id"]] = BoolFromMikrotikJSON(item["dynamic"])
			}
		}
	}
	err := c.Client.SendRequest(method, url, item, result)
	c.watch.mu.Lock()
	defer c.watch.mu.Unlock()
	if timedOut(err) {
		request := hungRequest{name: strings.TrimSpace(restMethodName[method] + " " + url.Path), before: before}
		if method == crudCreate {
			request.add = newSentItem(url.Path, "", item)
		}
		c.watch.hung = append(c.watch.hung, request)
	}
	if created, ok := result.(*MikrotikItem); ok && err == nil && method == crudCreate {
		if id := cmp.Or((*created)["ret"], (*created)[".id"]); id != "" {
			c.watch.created = append(c.watch.created, newSentItem(url.Path, id, item))
		}
	}
	for _, i := range c.watch.created {
		switch {
		case !i.named(url, item):
		case method == crudUpdate:
			i.send(item)
		case method == crudDelete || method == crudRemove:
			i.removed = i.removed || err == nil
		}
	}
	return err
}

// watchHangs has the provider of a test wait less for an answer, and only for one. The clean-up that it registers has to
// run before the others that talk to the router: call it after them.
func watchHangs(t *testing.T, menu string) (watched func(p *schema.Provider) *schema.Provider) {
	watch := &hangWatch{menu: menu}
	t.Cleanup(func() { watch.afterHang(t) })
	configure := seesNewItems(&schema.Provider{ConfigureContextFunc: NewClient}).ConfigureContextFunc // p can have this of a step before.
	return func(p *schema.Provider) *schema.Provider {
		before := p.ConfigureContextFunc
		t.Cleanup(func() { p.ConfigureContextFunc = before })
		p.ConfigureContextFunc = func(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
			if err := d.Set("rest_timeout", int(lifecycleTimeout.Seconds())); err != nil {
				return nil, diag.FromErr(err)
			}
			meta, diags := configure(ctx, d)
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

// afterHang names the requests, waits until their menus answer again, and removes what the test has added. Somebody else
// can work on the router meanwhile, and after a restart the items can have other IDs: so it removes only an item that has
// everything the test sent, and reports the others, also one that is gone.
func (w *hangWatch) afterHang(t hangReport) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.hung) == 0 {
		return
	}
	menus := []string{w.menu}
	for _, request := range w.hung {
		t.Errorf("RouterOS has not answered %s within %s: the test ended there", request.name, lifecycleTimeout)
		if request.add != nil {
			menus = append(menus, request.add.path)
		}
	}
	var c Client
	items := map[string][]MikrotikItem{}
	for start := time.Now(); ; {
		client, closeClient, err := testRouterClientWith(map[string]any{"rest_timeout": 5})
		if err == nil {
			for _, menu := range menus {
				var found *[]MikrotikItem
				if found, err = ReadItems(nil, menu, client); err != nil {
					break
				}
				items[menu] = *found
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
	for _, request := range w.hung {
		if request.add != nil {
			w.findAdded(t, request, items[request.add.path])
		}
	}
	for _, i := range slices.Backward(w.created) {
		if i.removed {
			continue
		}
		id := &ItemId{Id, i.id}
		found, err := ReadItems(id, i.path, c)
		if err == nil && len(*found) == 0 {
			t.Errorf("%s of %s, which the test had added, is not there, and RouterOS has not confirmed a removal: it can be left under another number", i.id, i.path)
			continue
		}
		if err == nil && !i.is((*found)[0]) {
			t.Errorf("%s of %s was not removed: it does not have the values that the test sent for its item with that number", i.id, i.path)
			continue
		}
		if err == nil {
			err = DeleteItem(id, i.path, c)
		}
		if err != nil {
			t.Errorf("the item %s of %s is left on the router: %v", i.id, i.path, err)
			continue
		}
		t.Logf("removed %s of %s, which has all that the test sent", i.id, i.path)
	}
}

// findAdded finds the item that an add without an answer has added all the same: the only new one, with everything that
// was sent.
func (w *hangWatch) findAdded(t hangReport, request hungRequest, items []MikrotikItem) {
	path := request.add.path
	var added []MikrotikItem
	var ids []string
	there := map[string]bool{}
	for _, item := range items {
		id := item[".id"]
		there[id] = true
		_, old := request.before[id]
		known := slices.ContainsFunc(w.created, func(i *sentItem) bool { return i.path == path && i.id == id && !i.removed })
		if !old && !known && !BoolFromMikrotikJSON(item["dynamic"]) {
			added, ids = append(added, item), append(ids, id)
		}
	}
	var gone []string
	for id, dynamic := range request.before {
		if !dynamic && !there[id] {
			gone = append(gone, id)
		}
	}
	slices.Sort(gone)
	report := func(why string) {
		t.Errorf("nothing of %s was removed after %s, and an item of the test can be left there: %s", path, request.name, why)
	}
	switch {
	case request.before == nil:
		report("nobody knows what it had before. It has " + strings.Join(ids, ", "))
	case len(gone) > 0:
		report(fmt.Sprintf("%s of before are gone, so the numbers can be others now. New are %s", strings.Join(gone, ", "), strings.Join(ids, ", ")))
	case len(added) == 0:
		t.Logf("%s has added nothing", request.name)
	case len(added) > 1:
		report("more than one item is new: " + strings.Join(ids, ", "))
	case !request.add.is(added[0]):
		report("the new item " + ids[0] + " does not have all that the test sent")
	default:
		request.add.id = ids[0]
		w.created = append(w.created, request.add)
	}
}

// menuClient answers from a list of items. An add in hangs adds its item without an answer.
type menuClient struct {
	Client
	items []MikrotikItem
	hangs bool
	blind bool // the menu cannot be read
	waits func()
	sent  []crudMethod
	// refuses is for a removal.
	refuses bool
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
		if c.waits != nil {
			c.waits()
		}
		if c.hangs {
			return lostAnswer{errors.New("no answer")}
		}
		*result.(*MikrotikItem) = item
	case crudUpdate:
		if c.hangs {
			return lostAnswer{errors.New("no answer")}
		}
	case crudDelete, crudRemove:
		if c.refuses {
			return errors.New("in use")
		}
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

// After a request without an answer nothing more reaches the router, and the test fails for it. The item that the request
// added all the same goes only where it is the one new item, with everything that was sent.
func TestAfterHang(t *testing.T) {
	const path = "/ip/firewall/filter"
	sent := MikrotikItem{"chain": "forward", "action": "accept", "disabled": "yes", "place-before": "*1"}
	old := MikrotikItem{".id": "*1", "chain": "input", "action": "accept"}
	ours := MikrotikItem{".id": "*2", "chain": "forward", "action": "accept", "disabled": "true"}
	admin := MikrotikItem{".id": "*3", "chain": "input", "action": "drop", "comment": "rule of the admin"}
	with := func(item MikrotikItem, field, value string) MikrotikItem {
		item = maps.Clone(item)
		item[field] = value
		return item
	}
	for _, tt := range []struct {
		name    string
		blind   bool
		now     []MikrotikItem // when it answers again
		removes string
		want    string // the second error
	}{
		{"the only new item", false, []MikrotikItem{old, ours}, "*2", ""},
		{"nothing added", false, []MikrotikItem{old}, "", ""},
		{"with a dynamic one", false, []MikrotikItem{old, ours, with(with(ours, ".id", "*4"), "dynamic", "true")}, "*2", ""},
		{"a dynamic one alone", false, []MikrotikItem{old, with(ours, "dynamic", "true")}, "", ""},
		{"a rule of the admin, too", false, []MikrotikItem{old, ours, admin}, "", "more than one item is new: *2, *3"},
		{"a rule of the admin alone", false, []MikrotikItem{old, admin}, "", "the new item *3 does not have all that the test sent"},
		{"another value", false, []MikrotikItem{old, with(ours, "disabled", "false")}, "", "the new item *2 does not have all"},
		{"without a value", false, []MikrotikItem{old, {".id": "*2", "chain": "forward", "action": "accept"}}, "", "the new item *2 does not have all"},
		{"other numbers", false, []MikrotikItem{with(old, ".id", "*11"), with(ours, ".id", "*12")}, "",
			"*1 of before are gone, so the numbers can be others now. New are *11, *12"},
		{"another number of the only one", false, []MikrotikItem{with(ours, ".id", "*11")}, "", "*1 of before are gone"},
		{"nobody knows what was there", true, []MikrotikItem{old, ours}, "", "nobody knows what it had before. It has *1, *2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycle{path: path}})
			// RouterOS has taken back a dynamic one meanwhile: that says nothing about the others.
			router := &menuClient{items: []MikrotikItem{old, {".id": "*9", "dynamic": "true"}}, hangs: true, blind: tt.blind}
			watch := &hangWatch{menu: path}
			c := hangClient{router, watch}
			if err := c.SendRequest(crudCreate, &URL{Path: path}, sent, &MikrotikItem{}); !timedOut(err) {
				t.Fatalf("the add: %v", err)
			}
			requests := len(router.sent)
			for _, method := range []crudMethod{crudRead, crudCreate, crudUpdate, crudDelete} {
				if err := c.SendRequest(method, &URL{Path: path}, sent, nil); err == nil || !strings.Contains(err.Error(), "not sent, as RouterOS did not answer PUT "+path) {
					t.Errorf("after the hang: %v", err)
				}
			}
			if len(router.sent) != requests {
				t.Errorf("%d requests reached the router after the hang", len(router.sent)-requests)
			}
			want := slices.DeleteFunc(slices.Clone(tt.now), func(i MikrotikItem) bool { return i[".id"] == tt.removes })
			f.menus[path] = slices.Clone(tt.now)
			watch.wantAfterHang(t, "has not answered PUT "+path, tt.want)
			if !slices.EqualFunc(f.menus[path], want, maps.Equal[MikrotikItem]) {
				t.Errorf("the router has %v, want %v", f.menus[path], want)
			}
		})
	}
	(&hangWatch{menu: path}).wantAfterHang(t)
}

// wantAfterHang runs afterHang, which has to report these errors, and no other. An empty one stands for none.
func (w *hangWatch) wantAfterHang(t *testing.T, want ...string) {
	t.Helper()
	report := &hangReported{}
	w.afterHang(report)
	want = slices.DeleteFunc(want, func(s string) bool { return s == "" })
	if len(report.errors) != len(want) {
		t.Fatalf("errors %q, want %q", report.errors, want)
	}
	for i, s := range want {
		if !strings.Contains(report.errors[i], s) {
			t.Errorf("error %q, want %q", report.errors[i], s)
		}
	}
	if len(want) == 0 && len(report.logs) > 0 {
		t.Errorf("logs %q without a hang", report.logs)
	}
}

// An item that RouterOS confirmed goes, too, with what the test changed in it, also by a change without an answer. An item
// with other values has only taken over its number.
func TestAfterHangCreated(t *testing.T) {
	const path = "/ip/firewall/filter"
	for _, tt := range []struct {
		name string
		now  MikrotikItem
		want string // the second error
	}{
		{"as it was added", MikrotikItem{"chain": "forward", "comment": "lifecycle"}, ""},
		{"changed", MikrotikItem{"chain": "forward", "comment": "newer"}, ""},
		{"with the last change", MikrotikItem{"chain": "forward"}, ""},
		{"that of somebody else", MikrotikItem{"chain": "input", "comment": "rule of the admin"}, "*1 of " + path + " was not removed"},
	} {
		for _, rest := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, REST %v", tt.name, rest), func(t *testing.T) {
				f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycle{path: path}})
				router := &menuClient{}
				watch := &hangWatch{menu: path}
				c := hangClient{router, watch}
				change := func(item MikrotikItem) error {
					url := &URL{Path: path + "/*1"}
					if !rest {
						url.Path, item[".id"] = path, "*1"
					}
					return c.SendRequest(crudUpdate, url, item, &MikrotikItem{})
				}
				if err := errors.Join(c.SendRequest(crudCreate, &URL{Path: path}, MikrotikItem{"chain": "forward", "comment": "lifecycle"}, &MikrotikItem{}),
					change(MikrotikItem{"comment": "newer"})); err != nil {
					t.Fatal(err)
				}
				router.hangs = true
				if err := change(MikrotikItem{"!comment": ""}); !timedOut(err) {
					t.Fatalf("the change: %v", err)
				}
				tt.now[".id"] = "*1"
				f.menus[path] = []MikrotikItem{tt.now}
				watch.wantAfterHang(t, "has not answered PATCH "+path, tt.want)
				if left := len(f.menus[path]); (left == 1) != (tt.want != "") {
					t.Errorf("%d item(s) left", left)
				}
			})
		}
	}
}

// An item that is gone has another number now, unless RouterOS has confirmed that it removed it.
func TestAfterHangGone(t *testing.T) {
	const path = "/ip/pool"
	item := MikrotikItem{"name": "lifecycle"}
	for _, tt := range []struct {
		name    string
		remove  crudMethod
		url     *URL
		item    MikrotikItem
		refused bool
		want    string // the second error
	}{
		{name: "nobody removed it", want: "*1 of " + path + ", which the test had added, is not there"},
		{name: "removed over REST", remove: crudDelete, url: &URL{Path: path + "/*1"}},
		{name: "removed over the API", remove: crudDelete, url: &URL{Path: path, Query: []string{"=.id=*1"}}},
		{name: "removed as a file", remove: crudRemove, url: &URL{Path: path + "/remove"}, item: MikrotikItem{".id": "*1"}},
		{name: "removed as a certificate", remove: crudRemove, url: &URL{Path: path}, item: MikrotikItem{"numbers": "*1"}},
		{name: "another one was removed", remove: crudDelete, url: &URL{Path: path + "/*11"}, want: "*1 of " + path + ", which"},
		{name: "one of another menu was removed over REST", remove: crudDelete, url: &URL{Path: "/ip/vrf/*1"}, want: "*1 of " + path + ", which"},
		{name: "one of another menu was removed over the API", remove: crudDelete, url: &URL{Path: "/ip/vrf", Query: []string{"=.id=*1"}}, want: "*1 of " + path + ", which"},
		{name: "RouterOS refused to", remove: crudDelete, url: &URL{Path: path + "/*1"}, refused: true, want: "*1 of " + path + ", which"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycle{path: path}})
			// Somebody else can have its number by now.
			admin := MikrotikItem{".id": "*7", "name": "lifecycle"}
			if tt.want == "" {
				admin[".id"] = "*1"
			}
			f.menus[path] = []MikrotikItem{admin}
			router := &menuClient{}
			watch := &hangWatch{menu: path}
			c := hangClient{router, watch}
			if err := c.SendRequest(crudCreate, &URL{Path: path}, item, &MikrotikItem{}); err != nil {
				t.Fatal(err)
			}
			if tt.url != nil {
				router.refuses = tt.refused
				if err := c.SendRequest(tt.remove, tt.url, tt.item, nil); (err != nil) != tt.refused {
					t.Fatalf("the removal: %v", err)
				}
			}
			router.hangs = true
			if err := c.SendRequest(crudUpdate, &URL{Path: path + "/*9"}, item, nil); !timedOut(err) {
				t.Fatalf("the change: %v", err)
			}
			watch.wantAfterHang(t, "has not answered PATCH "+path, tt.want)
			if len(f.menus[path]) != 1 {
				t.Error("the item of somebody else is gone")
			}
		})
	}
}

// An item that RouterOS confirmed while the add was waiting is no second new one. A number of an item that the test has
// removed is new.
func TestAfterHangConfirmedMeanwhile(t *testing.T) {
	const path = "/ip/pool"
	for _, removed := range []bool{false, true} {
		f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycle{path: path}})
		first, second := MikrotikItem{"name": "lifecycle-a"}, MikrotikItem{"name": "lifecycle-b"}
		watch := &hangWatch{menu: path}
		c := hangClient{&menuClient{hangs: true, waits: func() {
			other := hangClient{&menuClient{}, watch}
			if err := other.SendRequest(crudCreate, &URL{Path: path}, second, &MikrotikItem{}); err != nil {
				t.Error(err)
			}
			if removed {
				if err := other.SendRequest(crudDelete, &URL{Path: path + "/*1"}, nil, nil); err != nil {
					t.Error(err)
				}
			}
		}}, watch}
		if err := c.SendRequest(crudCreate, &URL{Path: path}, first, &MikrotikItem{}); !timedOut(err) {
			t.Fatalf("the add: %v", err)
		}
		f.menus[path] = []MikrotikItem{{".id": "*1", "name": "lifecycle-b"}, {".id": "*2", "name": "lifecycle-a"}}
		if removed {
			f.menus[path] = []MikrotikItem{{".id": "*1", "name": "lifecycle-a"}}
		}
		watch.wantAfterHang(t, "has not answered PUT "+path)
		if len(f.menus[path]) > 0 {
			t.Errorf("removed %v: left %v", removed, f.menus[path])
		}
	}
}

// What RouterOS writes in its own way is the same item: yes, the order of a list, capital letters.
func TestSentItemIs(t *testing.T) {
	shown := MikrotikItem{".id": "*1", "disabled": "true", "connection-state": "established,new", "src-mac-address": "02:00:00:00:00:AB", "chain": "forward"}
	for _, tt := range []struct {
		name string
		sent MikrotikItem
		want bool
	}{
		{"as it is shown", MikrotikItem{"chain": "forward", "disabled": "yes"}, true},
		{"another order", MikrotikItem{"connection-state": "new,established"}, true},
		{"small letters", MikrotikItem{"src-mac-address": "02:00:00:00:00:ab"}, true},
		{"a part of a list", MikrotikItem{"connection-state": "new"}, false},
		{"another value", MikrotikItem{"chain": "forward", "disabled": "no"}, false},
		{"nothing sent", MikrotikItem{}, false},
		{"nothing sent that an item shows", MikrotikItem{"place-before": "*1"}, false},
	} {
		if got := newSentItem("/ip/firewall/filter", "*1", tt.sent).is(shown); got != tt.want {
			t.Errorf("%s: %v", tt.name, got)
		}
	}
}

// Two adds that wait at once, in two menus, are both named and cleaned up.
func TestAfterTwoHangs(t *testing.T) {
	menus := []string{"/ip/pool", "/ip/firewall/filter"}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycle{path: menus[0]}})
	watch := &hangWatch{menu: menus[0]}
	both := make(chan struct{})
	var ready, done sync.WaitGroup
	ready.Add(len(menus))
	for _, menu := range menus {
		item := MikrotikItem{"comment": "lifecycle"}
		f.menus[menu] = []MikrotikItem{{".id": "*1", "comment": "lifecycle"}}
		done.Go(func() {
			router := &menuClient{hangs: true, waits: func() { ready.Done(); <-both }}
			if err := (hangClient{router, watch}).SendRequest(crudCreate, &URL{Path: menu}, item, &MikrotikItem{}); !timedOut(err) {
				t.Errorf("%s: %v", menu, err)
			}
		})
	}
	ready.Wait()
	close(both)
	done.Wait()
	slices.SortFunc(watch.hung, func(a, b hungRequest) int { return strings.Compare(b.name, a.name) })
	watch.wantAfterHang(t, "has not answered PUT "+menus[0], "has not answered PUT "+menus[1])
	for _, menu := range menus {
		if len(f.menus[menu]) > 0 {
			t.Errorf("%s has %v", menu, f.menus[menu])
		}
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

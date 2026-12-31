package routeros

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-routeros/routeros/v3/proto"
	"github.com/hashicorp/terraform-plugin-log/tflogtest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// bulkReadDefault is the value of the provider: a package variable gets it before init changes it.
var bulkReadDefault = bulkReadAfter

func init() {
	// The acceptance tests, with ROS_BULK_READ_REFRESH, then read every item from its menu, also a single one.
	if os.Getenv("ROS_TEST_BULK_READ") != "" {
		bulkReadAfter = 0
	}
}

const bulkMenu = "/ip/dns/static"

// menuRouter is a router with menus, over REST and over the API, on 127.0.0.1.
type menuRouter struct {
	mu    sync.Mutex
	menus map[string][]MikrotikItem
	log   []string // the requests: "GET /menu *1", "GET /menu", "PRINT /menu" and "WRITE /menu"
	// fail may answer a request with an error, or with a part of the items and an error.
	fail func(request string) (failed, part bool)
	// before is called before a request is answered, without the lock.
	before func(request string)
}

// queryFinds tells whether a query finds the item, as RouterOS works it out: name=value puts on a stack whether the item
// has that value, and name whether it has the field, -name whether not. The operations of a word with # change the top of
// the stack, and in the end all of it has to be true.
//
// A comparison with blackhole of a route, which RouterOS reports without a value, is odd: it finds the item, but only if
// nothing else is on the stack (TestQueryFinds has what was measured). With a disabled route it is false.
func queryFinds(item MikrotikItem, query []string) bool {
	const no, yes, odd, notOdd = 0, 1, 2, 3
	is := func(b bool) int {
		if b {
			return yes
		}
		return no
	}
	var stack []int
	for _, word := range query {
		operations, ok := strings.CutPrefix(word, "#")
		if !ok {
			// The API also takes ?=name=value.
			field, value, compare := strings.Cut(strings.TrimPrefix(word, "="), "=")
			got, set := item[field]
			switch {
			case !compare && strings.HasPrefix(field, "-"):
				_, set = item[field[1:]]
				stack = append(stack, is(!set))
			case !compare:
				stack = append(stack, is(set))
			case set && got == "" && field == "blackhole" && item["disabled"] != "true":
				stack = append(stack, odd)
			default:
				stack = append(stack, is(set && got == value))
			}
			continue
		}
		for _, operation := range operations {
			top := len(stack) - 1
			switch operation {
			case '!':
				stack[top] = []int{no: yes, yes: no, odd: notOdd, notOdd: odd}[stack[top]]
			case '|':
				a, b := stack[top-1], stack[top]
				switch stack = stack[:top]; {
				case a == yes || b == yes || a != b && a != no && b != no:
					stack[top-1] = yes
				default:
					stack[top-1] = max(a, b)
				}
			case '&':
				stack = append(stack[:top-1], is(stack[top-1] == yes && stack[top] == yes))
			default:
				panic(fmt.Sprintf("query %q", query))
			}
		}
	}
	for _, result := range stack {
		if result != yes && (result != odd || len(stack) > 1) {
			return false
		}
	}
	return true
}

// What RouterOS 7.24.8, 7.25.3 and 7.26rc4 find, over the API and REST, for two blackhole routes and one that is none.
func TestQueryFinds(t *testing.T) {
	hole := MikrotikItem{"distance": "45", "blackhole": "", "static": "true", "active": "true"}
	plain := MikrotikItem{"distance": "45", "static": "true"}
	for _, tt := range []struct {
		query       string
		hole, plain bool
	}{
		{"blackhole=true", true, false},
		{"blackhole=true #!", false, true},
		{"blackhole=true #! #!", true, false},
		{"distance=45", true, true},
		{"distance=45 blackhole=true", false, false},
		{"blackhole=true distance=45", false, false},
		{"distance=45 blackhole=true #!", false, true},
		{"distance=45 blackhole=true #! #!", false, false},
		{"blackhole=true #! #! distance=45", false, false},
		{"distance=45 blackhole=true #!!", false, false},
		{"distance=45 blackhole=true #&", false, false},
		{"distance=45 blackhole=true blackhole=true #|", false, false},
		{"distance=45 blackhole=true #! blackhole=true #|", true, true},
		{"distance=45 blackhole", true, false},
		{"distance=45 blackhole=", false, false},
		{"distance=45 -blackhole #!", true, false},
		{"distance=45 static=true #! #!", true, true},
		{"distance=45 active=true", true, false},
		{"distance=45 active=true #! #!", true, false},
	} {
		query := strings.Fields(tt.query)
		if h, p := queryFinds(hole, query), queryFinds(plain, query); h != tt.hole || p != tt.plain {
			t.Errorf("%s: blackhole route %v, want %v; other route %v, want %v", tt.query, h, tt.hole, p, tt.plain)
		}
	}
	disabled := MikrotikItem{"distance": "45", "blackhole": "", "disabled": "true"}
	for query, want := range map[string]bool{"blackhole=true": false, "blackhole=true #!": true, "distance=45 blackhole=true #!": true,
		"blackhole": true, "-blackhole": false, "distance=45 -blackhole": false} {
		if got := queryFinds(disabled, strings.Fields(query)); got != want {
			t.Errorf("%s: disabled blackhole route %v, want %v", query, got, want)
		}
	}
}

// answer returns the items a request finds.
func (r *menuRouter) answer(method, path string, query []string) (items []MikrotikItem, failed, part bool) {
	request := method + " " + path
	if len(query) == 1 {
		request += " " + strings.TrimPrefix(query[0], ".id=")
	}
	r.mu.Lock()
	r.log = append(r.log, request)
	before, fail := r.before, r.fail
	r.mu.Unlock()
	if before != nil {
		before(request)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if fail != nil {
		if failed, part = fail(request); failed && !part {
			return nil, true, false
		}
	}
	if path == "/system/resource" {
		return []MikrotikItem{{"version": "7.25.3 (stable)"}}, false, false
	}
	if method == "WRITE" {
		return nil, failed, part
	}
	for _, item := range r.menus[path] {
		if !queryFinds(item, query) {
			continue
		}
		items = append(items, item)
	}
	return items, failed, part
}

func (r *menuRouter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	path := strings.TrimPrefix(req.URL.Path, "/rest")
	method, query := "WRITE", []string(nil)
	body, _ := io.ReadAll(req.Body)
	switch {
	case req.Method == http.MethodGet:
		method = "GET"
		for k, v := range req.URL.Query() {
			query = append(query, k+"="+v[0])
		}
	case strings.HasSuffix(path, "/print"):
		method, path = "PRINT", strings.TrimSuffix(path, "/print")
		var print struct {
			Query []string `json:".query"`
		}
		if err := json.Unmarshal(body, &print); err != nil {
			panic(err)
		}
		query = print.Query
	}
	items, failed, part := r.answer(method, path, query)
	reply, _ := json.Marshal(append([]MikrotikItem{}, items...))
	switch {
	case part:
		_, _ = w.Write(reply[:len(reply)-3])
	case failed:
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":500,"message":"Internal Server Error","detail":"broken"}`)
	default:
		_, _ = w.Write(reply)
	}
}

func (r *menuRouter) serveAPI(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	in, out := bufio.NewReader(conn), proto.NewWriter(conn)
	send := func(words ...string) {
		out.BeginSentence()
		for _, word := range words {
			out.WriteWord(word)
		}
		_ = out.EndSentence()
	}
	for {
		words, err := readAPISentence(in)
		if err != nil {
			return
		}
		if words[0] == "/login" {
			send("!done")
			continue
		}
		var query []string
		for _, word := range words[1:] {
			if q, ok := strings.CutPrefix(word, "?"); ok {
				query = append(query, q)
			}
		}
		path, read := strings.CutSuffix(words[0], "/print")
		method := "WRITE"
		if read {
			method = "GET"
			if len(query) == 2 {
				method = "PRINT"
			}
		}
		items, failed, _ := r.answer(method, path, query)
		for _, item := range items {
			words := []string{"!re"}
			for k, v := range item {
				words = append(words, "="+k+"="+v)
			}
			send(words...)
		}
		if failed {
			send("!trap", "=message=broken")
		}
		send("!done")
	}
}

// requests returns the requests since the last call.
func (r *menuRouter) requests() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	log := r.log
	r.log = nil
	return log
}

func (r *menuRouter) set(f func(r *menuRouter)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f(r)
}

// testMenuRouter runs a test over both transports, with the client the provider configures. Its router has 20 items
// in bulkMenu, *1 to *14.
func testMenuRouter(t *testing.T, attrs map[string]interface{}, f func(t *testing.T, r *menuRouter, c Client)) {
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			r := &menuRouter{menus: map[string][]MikrotikItem{}}
			for i := 1; i <= 20; i++ {
				r.menus[bulkMenu] = append(r.menus[bulkMenu], bulkItem(i, "first"))
			}
			attrs := maps.Clone(attrs)
			if transport == "REST" {
				srv := httptest.NewServer(r)
				t.Cleanup(srv.Close)
				attrs["hosturl"] = srv.URL
			} else {
				l, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = l.Close() })
				go func() {
					for {
						conn, err := l.Accept()
						if err != nil {
							return
						}
						go r.serveAPI(conn)
					}
				}()
				attrs["hosturl"] = "api://" + l.Addr().String()
			}
			after := bulkReadAfter
			bulkReadAfter = bulkReadDefault
			t.Cleanup(func() { bulkReadAfter = after })
			c, diags := testNewClient(t, attrs)
			if diags.HasError() {
				t.Fatal(diags)
			}
			r.requests()
			f(t, r, c)
		})
	}
}

func bulkId(i int) string { return fmt.Sprintf("*%X", i) }

func bulkItem(i int, comment string) MikrotikItem {
	return MikrotikItem{".id": bulkId(i), "name": fmt.Sprintf("host%d", i), "comment": comment, "dynamic": "false"}
}

// wantItem reads an item by its id. An empty comment is for an item that does not exist.
func wantItem(t *testing.T, c Client, i int, comment string) {
	t.Helper()
	res, err := ReadItems(&ItemId{Id, bulkId(i)}, bulkMenu, c)
	var want []MikrotikItem
	if comment != "" {
		want = []MikrotikItem{bulkItem(i, comment)}
	}
	if err != nil || len(*res) != len(want) || len(want) == 1 && !maps.Equal((*res)[0], want[0]) {
		t.Errorf("%s: %v, error %v, want %v", bulkId(i), *res, err, want)
	}
}

func wantRequests(t *testing.T, r *menuRouter, want ...string) {
	t.Helper()
	if got := r.requests(); !slices.Equal(got, want) {
		t.Errorf("the requests are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// bulkSingle are the requests for the items first to last, read one by one.
func bulkSingle(first, last int) (res []string) {
	for i := first; i <= last; i++ {
		res = append(res, "GET "+bulkMenu+" "+bulkId(i))
	}
	return res
}

var bulkOn = map[string]interface{}{"bulk_read_refresh": true}

// Without the option the client is the one it was, and every item a request.
func TestBulkReadOff(t *testing.T) {
	for _, attrs := range []map[string]interface{}{{}, {"bulk_read_refresh": false}} {
		testMenuRouter(t, attrs, func(t *testing.T, r *menuRouter, c Client) {
			switch c.(type) {
			case *RestClient, *ApiClient:
			default:
				t.Errorf("the client is a %T", c)
			}
			for i := 1; i <= 20; i++ {
				wantItem(t, c, i, "first")
			}
			wantRequests(t, r, bulkSingle(1, 20)...)
		})
	}
}

// The first five items, as the docs say, are read one by one, as a huge menu may have a few resources only. The next
// one reads the menu.
func TestBulkRead(t *testing.T) {
	testMenuRouter(t, bulkOn, func(t *testing.T, r *menuRouter, c Client) {
		for range 2 {
			for i := 1; i <= 20; i++ {
				wantItem(t, c, i, "first")
			}
		}
		wantRequests(t, r, append(bulkSingle(1, 5), "PRINT "+bulkMenu)...)

		// Another menu starts anew, and so do reads that are not by the id.
		for _, query := range []*ItemId{nil, {Name, "host1"}} {
			if res, err := ReadItems(query, bulkMenu, c); err != nil || len(*res) == 0 {
				t.Errorf("%v: %v", *res, err)
			}
		}
		if _, err := ReadItems(&ItemId{Id, "*1"}, "/ip/pool", c); err != nil {
			t.Error(err)
		}
		wantRequests(t, r, "GET "+bulkMenu, "GET "+bulkMenu+" name=host1", "GET /ip/pool *1")

		// A print with arguments asks for something else than the item, also with its id.
		if _, err := PrintItems(bulkMenu, []string{".id=*1"}, MikrotikItem{".proplist": ".id"}, c); err != nil {
			t.Error(err)
		}
		method := "GET"
		if c.GetTransport() == TransportREST {
			method = "PRINT"
		}
		wantRequests(t, r, method+" "+bulkMenu+" *1")
	})
}

// The option can come from the environment.
func TestBulkReadEnvironment(t *testing.T) {
	for value, want := range map[string]bool{"": false, "false": false, "true": true} {
		t.Setenv("ROS_BULK_READ_REFRESH", value)
		d := schema.TestResourceDataRaw(t, Provider().Schema, map[string]interface{}{})
		if _, got := clientFor(t.Context(), d, &memoryClient{}).(*bulkReadClient); got != want {
			t.Errorf("ROS_BULK_READ_REFRESH=%q: the option is on: %v", value, got)
		}
	}
}

// Reads at the same time wait for one read of the menu.
func TestBulkReadConcurrent(t *testing.T) {
	testMenuRouter(t, bulkOn, func(t *testing.T, r *menuRouter, c Client) {
		var wg sync.WaitGroup
		for range 10 {
			for i := 1; i <= 20; i++ {
				wg.Go(func() { wantItem(t, c, i, "first") })
			}
		}
		wg.Wait()
		got := r.requests()
		if n := slices.Index(got, "PRINT "+bulkMenu); len(got) != 6 || n < 0 {
			t.Errorf("%d requests: %q", len(got), got)
		}
	})
}

// What the menu does not show is for the router to say: a dynamic item is there, one that was removed is not, and an
// error is an error and not a missing item.
func TestBulkReadMissing(t *testing.T) {
	testMenuRouter(t, bulkOn, func(t *testing.T, r *menuRouter, c Client) {
		dynamic := MikrotikItem{".id": "*64", "name": "dynamic", "dynamic": "true"}
		r.set(func(r *menuRouter) { r.menus[bulkMenu] = append(r.menus[bulkMenu], dynamic) })
		for i := 1; i <= 6; i++ {
			wantItem(t, c, i, "first")
		}
		r.requests()

		if res, err := ReadItems(&ItemId{Id, "*64"}, bulkMenu, c); err != nil || len(*res) != 1 || !maps.Equal((*res)[0], dynamic) {
			t.Errorf("a dynamic item: %v, %v", *res, err)
		}
		wantItem(t, c, 50, "")
		wantRequests(t, r, "GET "+bulkMenu+" *64", "GET "+bulkMenu+" *32")

		r.set(func(r *menuRouter) { r.fail = func(string) (bool, bool) { return true, false } })
		if res, err := ReadItems(&ItemId{Id, "*32"}, bulkMenu, c); err == nil {
			t.Errorf("no error, but %v", *res)
		}
	})
}

// A menu that cannot be read, or not to its end, costs one request. Nobody gets the error or takes the items for
// missing, and other menus are still read as a whole.
func TestBulkReadError(t *testing.T) {
	for _, part := range []bool{false, true} {
		testMenuRouter(t, bulkOn, func(t *testing.T, r *menuRouter, c Client) {
			r.set(func(r *menuRouter) {
				r.menus["/ip/pool"] = r.menus[bulkMenu]
				r.fail = func(request string) (bool, bool) {
					menu := request == "PRINT "+bulkMenu
					return menu, menu && part
				}
			})
			var wg sync.WaitGroup
			for i := 1; i <= 20; i++ {
				wg.Go(func() { wantItem(t, c, i, "first") })
			}
			wg.Wait()
			got := r.requests()
			slices.Sort(got)
			if want := append(bulkSingle(1, 20), "PRINT "+bulkMenu); len(slices.Compact(got)) != 21 || !sameElements(got, want) {
				t.Errorf("part %v: the requests are %q", part, got)
			}
			wantItem(t, c, 1, "first")
			wantRequests(t, r, bulkSingle(1, 1)...)
			for i := 1; i <= 20; i++ {
				if res, err := ReadItems(&ItemId{Id, bulkId(i)}, "/ip/pool", c); err != nil || len(*res) != 1 {
					t.Errorf("%v, %v", *res, err)
				}
			}
			if got := r.requests(); len(got) != 6 || got[5] != "PRINT /ip/pool" {
				t.Errorf("part %v: the requests of the other menu are %q", part, got)
			}
		})
	}
}

func sameElements(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// After a write, of whatever menu and with whatever result, every read goes to the router. A print is no write.
func TestBulkReadWrite(t *testing.T) {
	for name, write := range map[string]func(t *testing.T, c Client) error{
		"create": func(t *testing.T, c Client) error {
			_, err := CreateItem(t.Context(), MikrotikItem{"name": "x"}, "/interface/list", c)
			return err
		},
		"update": func(_ *testing.T, c Client) error {
			_, err := UpdateItem(&ItemId{Id, "*1"}, bulkMenu, MikrotikItem{"comment": "x"}, c)
			return err
		},
		"delete": func(_ *testing.T, c Client) error { return DeleteItem(&ItemId{Id, "*99"}, bulkMenu, c) },
		"settings": func(_ *testing.T, c Client) error {
			return c.SendRequest(crudPost, &URL{Path: "/ip/dns/set"}, MikrotikItem{"servers": "192.0.2.1"}, nil)
		},
		"move": func(_ *testing.T, c Client) error {
			return c.SendRequest(crudMove, &URL{Path: "/ip/firewall/filter"}, MikrotikItem{"numbers": "*1"}, nil)
		},
		"moves in order": func(_ *testing.T, c Client) error {
			_, err := sendInOrder(c, crudMove, &URL{Path: "/ip/firewall/filter"}, []MikrotikItem{{"numbers": "*1"}, {"numbers": "*2"}})
			return err
		},
		"script": func(_ *testing.T, c Client) error {
			return c.SendRequest(crudRun, &URL{Path: "/system/script"}, MikrotikItem{".id": "*1"}, nil)
		},
	} {
		for _, failed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, failed %v", name, failed), func(t *testing.T) {
				testMenuRouter(t, bulkOn, func(t *testing.T, r *menuRouter, c Client) {
					for i := 1; i <= 6; i++ {
						wantItem(t, c, i, "first")
					}
					if _, err := PrintItems(bulkMenu, []string{"dynamic=true", "#!"}, nil, c); err != nil {
						t.Error(err)
					}
					r.requests()
					wantItem(t, c, 7, "first")
					wantRequests(t, r)

					r.set(func(r *menuRouter) {
						for i := range r.menus[bulkMenu] {
							r.menus[bulkMenu][i] = bulkItem(i+1, "second")
						}
						r.fail = func(request string) (bool, bool) { return failed && strings.HasPrefix(request, "WRITE"), false }
					})
					if err := write(t, c); (err != nil) != failed {
						t.Errorf("the write: %v", err)
					}
					r.requests()
					for i := 1; i <= 20; i++ {
						wantItem(t, c, i, "second")
					}
					wantRequests(t, r, bulkSingle(1, 20)...)
				})
			})
		}
	}
}

// memoryClient answers without a network, so that a test can hold a reply back.
type memoryClient struct {
	Client
	menu chan []MikrotikItem // the replies of the menu
	item MikrotikItem        // the reply for any item
}

func (c *memoryClient) GetTransport() TransportType { return TransportAPI }

func (c *memoryClient) SendRequest(method crudMethod, url *URL, _ MikrotikItem, result interface{}) error {
	if method == crudRead {
		items := []MikrotikItem{c.item}
		if len(url.Query) == 2 {
			items = <-c.menu
		}
		*result.(*[]MikrotikItem) = items
	}
	return nil
}

// A write while the menu is read: the items may be from before it, so whoever waits for them reads its own.
func TestBulkReadWriteWhileReading(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		memory := &memoryClient{menu: make(chan []MikrotikItem), item: bulkItem(1, "second")}
		c := newBulkReadClient(t.Context(), memory)
		c.menus[bulkMenu] = &bulkReadMenu{single: bulkReadAfter}
		for range 3 {
			go wantItem(t, c, 1, "second")
		}
		synctest.Wait()
		if _, err := UpdateItem(&ItemId{Id, "*1"}, bulkMenu, MikrotikItem{}, c); err != nil {
			t.Error(err)
		}
		memory.menu <- []MikrotikItem{bulkItem(1, "first")}
		synctest.Wait()
	})
}

// Old items are not used: the provider may run for days in a program that is not Terraform.
func TestBulkReadExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		memory := &memoryClient{menu: make(chan []MikrotikItem, 1)}
		c := newBulkReadClient(t.Context(), memory)
		c.menus[bulkMenu] = &bulkReadMenu{single: bulkReadAfter}
		memory.menu <- []MikrotikItem{bulkItem(1, "first")}
		wantItem(t, c, 1, "first")
		time.Sleep(bulkReadKeep)
		wantItem(t, c, 1, "first")
		time.Sleep(time.Second)
		memory.menu <- []MikrotikItem{bulkItem(1, "second")}
		wantItem(t, c, 1, "second")
	})
}

// A caller may change the item it gets.
func TestBulkReadCopies(t *testing.T) {
	testMenuRouter(t, bulkOn, func(t *testing.T, _ *menuRouter, c Client) {
		for range 10 {
			res, err := ReadItems(&ItemId{Id, "*1"}, bulkMenu, c)
			if err != nil || len(*res) != 1 {
				t.Fatalf("%v, %v", *res, err)
			}
			(*res)[0]["comment"] = "changed"
		}
		wantItem(t, c, 1, "first")
	})
}

// The log has nothing of the items that Terraform does not manage, also what no attribute marks as a secret.
func TestBulkReadLog(t *testing.T) {
	t.Setenv("TF_LOG", "DEBUG")
	testMenuRouter(t, bulkOn, func(t *testing.T, r *menuRouter, c Client) {
		var log bytes.Buffer
		ctx := tflogtest.RootLogger(t.Context(), &log)
		bulk := c.(*bulkReadClient)
		bulk.ctx = ctx
		switch inner := bulk.Client.(type) {
		case *RestClient:
			inner.ctx = ctx
		case *ApiClient:
			inner.ctx = ctx
		}
		r.set(func(r *menuRouter) { r.menus[bulkMenu][19]["comment"] = "p4ss" })
		for i := 1; i <= 19; i++ {
			wantItem(t, c, i, "first")
		}
		if got := log.String(); strings.Contains(got, "p4ss") || strings.Contains(got, "host19") || !strings.Contains(got, "read 20 items of") {
			t.Errorf("the log is\n%s", got)
		}
		// The replies for one item are still there.
		if got := log.String(); !strings.Contains(got, "host5") {
			t.Errorf("the log is\n%s", got)
		}
	})
}

// Every method but a read is a write, one that is new, too.
func TestIsWrite(t *testing.T) {
	for m := crudUnknown; m <= crudGenerateKey; m++ {
		if got := isWrite(m, &URL{Path: "/ip/pool"}); got != (m != crudRead) {
			t.Errorf("method %d is a write: %v", m, got)
		}
	}
	if isWrite(crudPost, &URL{Path: "/ip/pool/print"}) || !isWrite(crudPost, &URL{Path: "/ip/dns/set"}) {
		t.Error("only a POST to print is a read")
	}
	if n := reflect.TypeFor[Client]().NumMethod(); n != 3 {
		t.Errorf("Client has %d methods: does the new one write? bulkReadClient passes it on", n)
	}
}

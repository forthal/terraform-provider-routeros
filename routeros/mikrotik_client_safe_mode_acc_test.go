package routeros

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3/proto"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	safeModeList = "/ip/firewall/address-list"
	safeModeMark = "safe-mode-test" // the list and the comment of what these tests add
	// A list of addresses that a rule blocks.
	safeModeBlocked = "safe-mode-test-blocked"
)

// testSafeModeRouter returns a client over REST, which the rules of these tests do not block, and a way to get one
// with safe_mode over the API. The rules block the API for every address, but Safe Mode undoes them; what a failed
// test leaves is removed over REST.
func testSafeModeRouter(t *testing.T) (rest Client, safe func() *safeModeClient) {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testAccPreCheck(t)
	t.Setenv("ROS_HOSTURL", os.Getenv("ROS_HOSTURL")) // back after the test
	testSetTransportEnv(t, "REST")
	t.Setenv("ROS_SAFE_MODE", "false")
	rest, _, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeSafeModeItems(t, rest) })
	testSetTransportEnv(t, "API")
	t.Setenv("ROS_SAFE_MODE", "true")
	return rest, func() *safeModeClient {
		t.Helper()
		plain, closeClient, err := testRouterClient()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(closeClient)
		return newSafeModeClient(plain.(*ApiClient), 30*time.Second)
	}
}

func removeSafeModeItems(t *testing.T, rest Client) {
	t.Helper()
	for filter, path := range map[string]string{"list=" + safeModeMark: safeModeList, "list=" + safeModeBlocked: safeModeList,
		"comment=" + safeModeMark: "/ip/firewall/filter"} {
		items, err := ReadItemsFiltered([]string{filter}, path, rest)
		if err != nil {
			t.Errorf("looking for what is left in %s: %v", path, err)
		}
		for _, item := range *items {
			if err := DeleteItem(&ItemId{Id, item.GetID(Id)}, path, rest); err != nil {
				t.Errorf("removing %v from %s: %v", item, path, err)
			}
		}
	}
}

func safeModeCount(t *testing.T, c Client) int {
	t.Helper()
	items, err := ReadItemsFiltered([]string{"list=" + safeModeMark}, safeModeList, c)
	if err != nil {
		t.Fatal(err)
	}
	return len(*items)
}

func safeModeEntry(n int) MikrotikItem {
	return MikrotikItem{"list": safeModeMark, "address": fmt.Sprintf("192.0.2.%d", n)}
}

// waitSafeMode waits until the router has n entries in the list.
func waitSafeMode(t *testing.T, c Client, n int, timeout time.Duration) {
	t.Helper()
	for start := time.Now(); safeModeCount(t, c) != n; time.Sleep(20 * time.Millisecond) {
		if time.Since(start) > timeout {
			t.Fatalf("%d entries after %v, want %d", safeModeCount(t, c), timeout, n)
		}
	}
}

// trackConnections has the router track connections until the end of the test. Without a firewall rule it does not
// (enabled=auto). If the tracking begins together with a rule that drops new connections, a session that was open before
// is a new one, too, and the rule cuts it off (ADR-0006).
func trackConnections(t *testing.T, rest Client) {
	t.Helper()
	rule := MikrotikItem{"chain": "input", "action": "passthrough", "comment": safeModeMark}
	if _, err := CreateItem(t.Context(), rule, "/ip/firewall/filter", rest); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeSafeModeItems(t, rest) })
	for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		items, err := ReadItems(nil, "/ip/firewall/connection/tracking", rest)
		if err != nil || len(*items) == 0 {
			t.Fatal(items, err)
		}
		if BoolFromMikrotikJSON((*items)[0]["active-ipv4"]) {
			return
		}
		if time.Since(start) > 30*time.Second {
			t.Fatalf("the router does not track connections: %v", (*items)[0])
		}
	}
}

// checkSafeModeFree fails if somebody holds Safe Mode, or a job of it is left.
func checkSafeModeFree(t *testing.T, c *safeModeClient) {
	t.Helper()
	s, err := c.connect(c.timeout)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if state, err := s.state(c.timeout); err != nil || state.enabled {
		t.Errorf("Safe Mode after the test: %+v %v", state, err)
	}
	// The command that asks has its session as its parent, a job has none. One that has just ended a session may
	// need a moment for its own end.
	for start := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		reply, err := s.do(c.timeout, "/system/script/job/print", "=.proplist=.id,parent", "?type=command")
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(reply.Re, func(re *proto.Sentence) bool { return re.Map["parent"] == "" })
		if i < 0 {
			return
		}
		if time.Since(start) > 5*time.Second {
			t.Fatalf("a job is left: %v", reply.Re[i].Map)
		}
	}
}

// sameInStateAndRouter fails if the state has an entry of TestAccSafeModeUndoes that the router lacks, or the other
// way round.
type sameInStateAndRouter struct {
	t    *testing.T
	rest Client
}

func (c sameInStateAndRouter) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, res *plancheck.CheckPlanResponse) {
	var errs []error
	// The refresh of the plan takes out of the state what the router lacks.
	for _, change := range req.Plan.ResourceDrift {
		errs = append(errs, fmt.Errorf("the router does not have what the state says of %s: %v", change.Address, change.Change.Actions))
	}
	items, err := ReadItemsFiltered([]string{"list=" + safeModeMark}, safeModeList, c.rest)
	errs = append(errs, err)
	onRouter := map[string]bool{}
	for _, item := range *items {
		onRouter[item["address"]] = true
	}
	entries := map[string]bool{}
	for _, change := range req.Plan.ResourceChanges {
		if change.Type != "routeros_ip_firewall_addr_list" {
			continue
		}
		planned, _ := change.Change.After.(map[string]any)
		entry, _ := planned["address"].(string)
		has := onRouter[entry]
		entries[entry] = true
		if actions := change.Change.Actions; actions.NoOp() != has || actions.Create() == has {
			errs = append(errs, fmt.Errorf("%s: on the router %v, but the plan is %v", change.Address, has, actions))
		}
	}
	if len(entries) != 4 {
		errs = append(errs, fmt.Errorf("entries in the plan: %v, want 4", entries))
	}
	c.t.Logf("%d of the 4 entries were not in the group with the rule", len(onRouter))
	res.Error = errors.Join(errs...)
}

// A rule that cuts off the provider is undone, together with what was written in the same group, and none of that is in
// the state. An entry that comes when the group is cut off is made after the undo, and is on the router and in the
// state: how many do is a matter of time. The same configuration without the mistake then works.
// TestAccSafeModeUndoIsComplete has a group of a known size.
func TestAccSafeModeUndoes(t *testing.T) {
	rest, safe := testSafeModeRouter(t)
	t.Setenv("ROS_SAFE_MODE_TIMEOUT", "30")
	config := func(more, port string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_ip_firewall_addr_list" "test" {
  count   = 4
  list    = %q
  address = "192.0.2.${count.index + 1}"
}
resource "routeros_ip_firewall_filter" "test" {
  chain    = "input"
  action   = "drop"
  protocol = "tcp"
  dst_port = [%s]
  comment  = %q
  %s
}`, safeModeMark, port, safeModeMark, more)
	}
	for name, more := range map[string]string{"new connections": `connection_state = ["new"]`, "everything": ""} {
		t.Run(name, func(t *testing.T) {
			undone := regexp.MustCompile(`(?s)Safe\s+Mode:.*the\s+router\s+undid\s+it`)
			resource.Test(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:      config(more, `"8728", "8729"`),
						ExpectError: undone,
					},
					{
						PreConfig: func() {
							entries := safeModeCount(t, rest)
							for _, when := range []string{"at once", "three seconds later"} {
								rules, err := ReadItemsFiltered([]string{"comment=" + safeModeMark}, "/ip/firewall/filter", rest)
								if n := safeModeCount(t, rest); err != nil || n != entries || len(*rules) != 0 {
									t.Errorf("on the router after the undo, %s: %d entries, at first %d, rules %v, %v", when, n, entries, rules, err)
								}
								time.Sleep(3 * time.Second)
							}
						},
						Config: config(more, `"1"`),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction("routeros_ip_firewall_filter.test", plancheck.ResourceActionCreate),
							sameInStateAndRouter{t, rest},
						}},
						Check: func(*terraform.State) error {
							if n := safeModeCount(t, rest); n != 4 {
								return fmt.Errorf("%d entries on the router, want 4", n)
							}
							checkSafeModeFree(t, safe())
							return nil
						},
					},
					// The same mistake in an update: the router is as before. The state needs a refresh for the ports: TestSafeModeState.
					{Config: config(more, `"8728", "8729"`), ExpectError: undone},
					{RefreshState: true, ExpectNonEmptyPlan: true}, // with the mistake still in the configuration
					{Config: config(more, `"1"`), PlanOnly: true},
				},
			})
		})
	}
}

// testKeepingProxy lets the client reach the router through a proxy that keeps a connection to the router when the
// client has dropped its own, with what is stuck in it, as a tunnel, or the network of a virtual router, can do. It
// holds the first write with the word last after one with the word rule back until stick has blocked the API, so that
// this write gets stuck, and no other. The word last alone is not enough: the .id of an item can be that of an item in
// another menu, too. It has to read the words, so the way from the client to the proxy is without TLS.
func testKeepingProxy(t *testing.T, c *safeModeClient, rule, last string, stick func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	router, useTLS, conf := c.HostURL, c.useTLS, c.tlsConf
	c.HostURL, c.useTLS = l.Addr().String(), false
	dial := func() (net.Conn, error) {
		if useTLS {
			return tls.Dial("tcp", router, conf)
		}
		return net.Dial("tcp", router)
	}
	var once sync.Once
	mark := func(word string) []byte { return append([]byte{byte(len(word))}, word...) } // as the API sends a word
	go func() {
		for {
			client, err := l.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = client.Close() })
			go func() {
				conn, err := dial()
				if err != nil {
					_ = client.Close()
					return
				}
				t.Cleanup(func() { _ = conn.Close() })
				go func() { _, _ = io.Copy(client, conn); _ = client.Close() }()
				var sent []byte // from the rule on, if that has come
				seen := false
				buf := make([]byte, 4096)
				for {
					n, err := client.Read(buf)
					sent = append(sent, buf[:n]...)
					if i := bytes.Index(sent, mark(rule)); !seen && i >= 0 {
						sent, seen = sent[i:], true
					}
					if seen && bytes.Contains(sent, mark(last)) {
						once.Do(stick)
					}
					if _, werr := conn.Write(buf[:n]); err != nil || werr != nil {
						return
					}
				}
			}()
		}
	}()
}

// The rule and an entry of a list can have the same .id. The proxy then holds back the write of the entry after the rule
// that blocks, and not one before that rule.
func TestSafeModeKeepingProxy(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.items = []MikrotikItem{{".id": "*3", "path": safeModeFilter}, {".id": "*3", "path": safeModeList}}
	c := r.patientClient()
	stuck := make(chan int, 10)
	testKeepingProxy(t, c, "=src-address-list="+safeModeBlocked, "=.id=*3", func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		stuck <- len(slices.DeleteFunc(slices.Clone(r.log), func(command string) bool {
			return !strings.HasPrefix(command, safeModeFilter) && !strings.HasPrefix(command, safeModeList)
		}))
	})
	s, err := c.connect(c.timeout)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for _, words := range [][]string{
		{safeModeFilter + "/set", "=.id=*3", "=src-address=192.0.2.1"},
		{safeModeFilter + "/add", "=src-address-list=" + safeModeBlocked},
		{safeModeList + "/set", "=.id=*3", "=disabled=yes"},
		{safeModeList + "/set", "=.id=*3", "=disabled=no"},
	} {
		if _, err := s.run(words); err != nil {
			t.Fatal(words, err)
		}
	}
	if len(stuck) != 1 {
		t.Fatalf("the proxy held back %d writes, want 1", len(stuck))
	}
	if n := <-stuck; n != 2 {
		t.Errorf("the proxy held a write back after %d others, want 2", n)
	}
}

// safeModeLastChange returns the number of the last change in the history of the router, 0 if it has none, and how many
// of the changes there have a number with fewer digits.
func safeModeLastChange(t *testing.T, c *safeModeClient) (last uint64, shorter int) {
	t.Helper()
	reply, err := c.run([]string{"/system/history/print", "=.proplist=.id"})
	if err != nil {
		t.Fatal(err)
	}
	if len(reply.Re) == 0 {
		return 0, 0
	}
	newest := reply.Re[0].Map[".id"]
	if last, err = strconv.ParseUint(strings.TrimPrefix(newest, "*"), 16, 64); err != nil {
		t.Fatal(err)
	}
	for _, re := range reply.Re {
		if len(re.Map[".id"]) < len(newest) {
			shorter++
		}
	}
	return last, shorter
}

// safeModeHistoryBefore makes changes until the next number with a digit more is left changes away, and returns that
// number. If that takes too many, it says so and returns 0, and the test has to do without: how far away it is depends
// on what else ran on the router before.
func safeModeHistoryBefore(t *testing.T, c *safeModeClient, left uint64) uint64 {
	t.Helper()
	const most = 5000 // some seconds on a CHR
	entry, err := CreateItem(t.Context(), safeModeEntry(200), safeModeList, c.ApiClient)
	if err != nil {
		t.Fatal(err)
	}
	last, _ := safeModeLastChange(t, c)
	next := uint64(0x10)
	for next <= last+left {
		next *= 0x10
	}
	if next-last > most {
		t.Logf("without a digit more: the history of the router is at *%X, and *%X is more than %d changes away", last, next, most)
		return 0
	}
	start := time.Now()
	for n := range next - last - left {
		disabled := []string{"yes", "no"}[n%2]
		if _, err := c.run([]string{safeModeList + "/set", "=.id=" + entry.GetID(Id), "=disabled=" + disabled}); err != nil {
			t.Fatal(err)
		}
	}
	now, _ := safeModeLastChange(t, c)
	t.Logf("the history went from *%X to *%X in %v", last, now, time.Since(start).Round(time.Millisecond))
	return next
}

// The provider sees each new change in the history, also those of others, and none of the older ones. If the router is
// close enough, that is also so when the numbers of the history get a digit more, which RouterOS compares as text. If
// not, TestSafeModeHistoryLimit and TestSafeModeHistoryCountRandom have that point, with gaps, on the fake router.
func TestAccSafeModeHistoryNumbers(t *testing.T) {
	rest, safe := testSafeModeRouter(t)
	c := safe()
	groups := []string{"while the numbers get a digit more", "after that"}
	next := safeModeHistoryBefore(t, c, 5)
	if next == 0 {
		groups = []string{"without a digit more"}
	}
	n := 0
	for _, when := range groups {
		s, err := c.open()
		if err != nil {
			t.Fatal(err)
		}
		var writes []*safeModeWrite
		others := 0
		for i := 1; i <= 10; i++ {
			if i == 4 { // then the provider asks for the undo of several changes, of which some have the digit more
				for ; others < 3; others++ {
					n++
					if _, err := CreateItem(t.Context(), safeModeEntry(n), safeModeList, rest); err != nil {
						t.Fatal(err)
					}
				}
			}
			n++
			w := &safeModeWrite{method: crudCreate, url: &URL{Path: safeModeList}, item: safeModeEntry(n)}
			c.write(s, w)
			writes = append(writes, w)
			if w.err != nil || w.silent || w.noUndo || s.changes != i+others {
				t.Errorf("%s, write %d: %d changes in the group and not %d, none in the history: %v, no undo: %v, %v",
					when, i, s.changes, i+others, w.silent, w.noUndo, w.err)
			}
		}
		// One write can be so many changes that the provider asks for the undo of the whole history.
		all, err := (&safeModeSession{ApiClient: s.ApiClient}).newChanges(c.times.dial)
		if err != nil {
			t.Fatal(err)
		}
		if undo, err := s.undoOf(all, c.times.dial); err != nil || len(undo) != len(all) || len(all) < 13 {
			t.Errorf("%s: the undo of %d changes in the history, and it has %d, %v", when, len(undo), len(all), err)
		}
		if err := c.confirm(s, writes, time.Now()); err != nil {
			t.Error(err)
		}
	}
	if last, _ := safeModeLastChange(t, c); last < next {
		t.Errorf("the history is at *%X, and has not passed *%X", last, next)
	}
	removeSafeModeItems(t, rest)
	checkSafeModeFree(t, safe())
}

// When the provider says that the router undid a change, it has: the undo has ended, and a write that was stuck in the
// connection does not arrive later. That is so for a create, an update and a delete, and what RouterOS does not undo is
// in the error. "stuck set" comes first, right after the numbers in the history got a digit more, if the router is close
// enough to that: in 2.19.0 the group then ended before the rule.
func TestAccSafeModeUndoIsComplete(t *testing.T) {
	const filter = "/ip/firewall/filter"
	rest, safe := testSafeModeRouter(t)
	add := func(t *testing.T, path string, item MikrotikItem) string {
		t.Helper()
		res, err := CreateItem(t.Context(), item, path, rest)
		if err != nil {
			t.Fatal(err)
		}
		return res.GetID(Id)
	}
	for _, method := range []crudMethod{crudUpdate, crudCreate, crudDelete} {
		t.Run("stuck"+strings.ReplaceAll(apiMethodName[method], "/", " "), func(t *testing.T) {
			t.Cleanup(func() { removeSafeModeItems(t, rest) })
			if method == crudUpdate {
				c := safe()
				if _, shorter := safeModeLastChange(t, c); shorter < 30 { // 12 are enough, and the setup below takes some
					safeModeHistoryBefore(t, c, 0)
					removeSafeModeItems(t, rest)
				}
				last, shorter := safeModeLastChange(t, c)
				t.Logf("the history is at *%X, and %d changes have fewer digits", last, shorter)
			}
			var ids []string
			for n := 1; n <= 3; n++ {
				ids = append(ids, add(t, safeModeList, safeModeEntry(n)))
			}
			rule := add(t, filter, MikrotikItem{"chain": safeModeMark, "action": "passthrough", "comment": safeModeMark})
			items := func() string {
				t.Helper()
				var res []string
				for path, field := range map[string]string{safeModeList: "list", filter: "comment"} {
					rows, err := ReadItemsFiltered([]string{field + "=" + safeModeMark}, path, rest)
					if err != nil {
						t.Fatal(err)
					}
					for _, row := range *rows {
						res = append(res, strings.Join([]string{row.GetID(Id), row["address"], row["disabled"], row["comment"], row["action"]}, " "))
					}
				}
				slices.Sort(res)
				return strings.Join(res, "\n")
			}
			before := items()

			c, direct := safe(), safe()
			c.times.timeout, c.times.margin = 20*time.Second, 3*time.Second // which leaves 10.5 seconds for a write
			// The rule of the group blocks nobody until this list has an entry. So the last write gets stuck, and not one
			// before it or the read before it: how fast RouterOS loads the rule does not matter.
			block := func() {
				start := time.Now()
				everybody := MikrotikItem{"list": safeModeBlocked, "address": "0.0.0.0/0"}
				if _, err := CreateItem(t.Context(), everybody, safeModeList, rest); err != nil {
					t.Error(err)
					return
				}
				// Twice, because a busy router can be slow to answer.
				for failed := 0; time.Since(start) < 8*time.Second; {
					s, err := direct.connect(time.Second)
					if err == nil {
						_ = s.Close()
						failed = 0
					} else if failed++; failed == 2 {
						return
					}
				}
				t.Error("the rule does not block the API")
			}
			word := "=.id=" + ids[2]
			if method == crudCreate {
				word = "=address=" + safeModeEntry(5)["address"]
			}
			testKeepingProxy(t, c, "=src-address-list="+safeModeBlocked, word, block)

			write := func(method crudMethod, path, id string, item MikrotikItem) func() error {
				url := &URL{Path: path}
				switch method {
				case crudDelete:
					url.Query = []string{"=.id=" + id}
				case crudUpdate:
					item[".id"] = id
				}
				return func() error { return c.SendRequest(method, url, item, &MikrotikItem{}) }
			}
			last := write(method, safeModeList, "", safeModeEntry(5))
			switch method {
			case crudUpdate:
				last = write(method, safeModeList, ids[2], MikrotikItem{"disabled": "yes"})
			case crudDelete:
				last = write(method, safeModeList, ids[2], nil)
			}
			errs := inOneGroup(c,
				write(crudUpdate, filter, rule, MikrotikItem{"src-address": "192.0.2.1"}),
				write(crudUpdate, safeModeList, ids[0], MikrotikItem{"disabled": "yes"}),
				write(crudDelete, safeModeList, ids[1], nil),
				write(crudCreate, safeModeList, "", safeModeEntry(4)),
				write(crudCreate, filter, "", MikrotikItem{"chain": "input", "action": "drop", "protocol": "tcp",
					"dst-port": "8728,8729", "src-address-list": safeModeBlocked, "comment": safeModeMark}),
				last)
			for i, err := range errs {
				wantSafeModeError(t, err, "the router undid it", "did not answer the change", "6 changes shared the check")
				if i > 0 && err != nil && strings.Contains(err.Error(), "RouterOS") {
					t.Errorf("write %d: %v", i, err)
				}
			}
			source := errs[0] // of the change of src-address
			for _, when := range []string{"at once", "three seconds later"} {
				if after := items(); after != before {
					t.Errorf("%s the router has\n%s\nand not\n%s", when, after, before)
				}
				time.Sleep(3 * time.Second)
			}
			// RouterOS 7.25.3 does not put back a field that had no value.
			rules, err := ReadItemsFiltered([]string{"comment=" + safeModeMark}, filter, rest)
			if err != nil || len(*rules) != 1 {
				t.Fatalf("the rule: %v %v", rules, err)
			}
			kept := (*rules)[0]["src-address"] != ""
			if says := source != nil && strings.Contains(source.Error(), "did not undo src-address"); says != kept {
				t.Errorf("src-address is still on the router: %v, but the error says %v: %v", kept, says, source)
			}
			t.Logf("RouterOS keeps an address that a rule did not have before: %v", kept)
		})
	}
	checkSafeModeFree(t, safe())
}

// The provider writes nothing while somebody else holds Safe Mode, and leaves it and its changes alone.
func TestAccSafeModeOfOthers(t *testing.T) {
	rest, safe := testSafeModeRouter(t)
	same := safe()
	other := testUserWithoutSensitive(t, rest, "api,read,write")
	c := safe() // the user of this one is the other, too
	c.times.hold = time.Second
	for name, holder := range map[string]*safeModeClient{"the same user": safe(), "another user": same} {
		t.Run(name, func(t *testing.T) {
			s, err := holder.take()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			if _, err := CreateItem(t.Context(), safeModeEntry(1), safeModeList, s); err != nil {
				t.Fatal(err)
			}
			_, err = CreateItem(t.Context(), safeModeEntry(2), safeModeList, c)
			wantSafeModeError(t, err, "nothing was written", fmt.Sprintf("the user %q", holder.Username))
			if state, err := s.state(c.timeout); err != nil || !state.current || !state.enabled {
				t.Errorf("the Safe Mode of the other session: %+v %v", state, err)
			}
			if n := safeModeCount(t, other); n != 1 {
				t.Errorf("%d entries, want 1", n)
			}
			_ = s.Close()
			waitSafeMode(t, rest, 0, 20*time.Second)
		})
	}

	t.Run("ended by the same user", func(t *testing.T) {
		c.times.timeout, c.times.settle, c.times.hold = time.Minute, 5*time.Second, 30*time.Second
		created := make(chan error, 1)
		go func() { _, err := CreateItem(t.Context(), safeModeEntry(3), safeModeList, c); created <- err }()
		waitSafeMode(t, rest, 1, 20*time.Second) // now the provider waits before its check
		if reply, err := c.run([]string{"/safe-mode/release"}); err != nil || reply.Done.Map["ret"] != "true" {
			t.Errorf("release: %v %v", reply, err)
		}
		wantSafeModeError(t, <-created, "somebody else ended")
	})
	checkSafeModeFree(t, c)
}

// The changes of a provider that is killed are undone, and its job does not touch the Safe Mode of the next one.
func TestAccSafeModeKilled(t *testing.T) {
	rest, safe := testSafeModeRouter(t)
	c := safe()
	c.times.timeout = 10 * time.Second // long enough for what comes before the job acts
	killed, err := c.open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateItem(t.Context(), safeModeEntry(1), safeModeList, killed); err != nil {
		t.Fatal(err)
	}
	_ = killed.Close()
	waitSafeMode(t, rest, 0, 8*time.Second)

	next, err := c.take()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = next.Close() }()
	if _, err := CreateItem(t.Context(), safeModeEntry(2), safeModeList, next); err != nil {
		t.Fatal(err)
	}
	if time.Now().After(killed.deadline) {
		t.Fatal("the job of the killed provider ended before the next one had Safe Mode: this router is too slow for the test")
	}
	time.Sleep(time.Until(killed.deadline.Add(2 * time.Second)))
	if state, err := next.state(c.timeout); err != nil || !state.current || safeModeCount(t, rest) != 1 {
		t.Errorf("the Safe Mode of the next run: %+v %v, %d entries", state, err, safeModeCount(t, rest))
	}

	// The job does undo while the session is there, and ends it.
	_ = next.Close()
	waitSafeMode(t, rest, 0, 20*time.Second)
	if next, err = c.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateItem(t.Context(), safeModeEntry(3), safeModeList, next); err != nil {
		t.Fatal(err)
	}
	waitSafeMode(t, rest, 1, 5*time.Second)
	waitSafeMode(t, rest, 0, 30*time.Second)
	if _, err := next.state(c.timeout); err == nil {
		t.Error("the job has left the session")
	}
}

// What the provider relies on, and what ADR-0006 measured on one release only.
func TestAccSafeModeOfRouterOS(t *testing.T) {
	rest, safe := testSafeModeRouter(t)
	c := safe()
	c.times.timeout = 5 * time.Minute // no job is to end a session here, however slow the router is
	open := func(t *testing.T) *safeModeSession {
		t.Helper()
		s, err := c.open()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	write := func(s *safeModeSession, method crudMethod, path string, item MikrotikItem) *safeModeWrite {
		w := &safeModeWrite{method: method, url: &URL{Path: path}, item: item}
		c.write(s, w)
		return w
	}
	spare := func(t *testing.T) {
		t.Helper()
		fresh, err := c.connect(c.timeout)
		if err != nil {
			t.Fatal(err)
		}
		c.dropSpare()
		c.keepSpare(fresh)
		t.Cleanup(c.dropSpare)
	}
	unroll := func(t *testing.T, s *safeModeSession) {
		t.Helper()
		if reply, err := s.do(c.timeout, "/safe-mode/unroll"); err != nil || reply.Done.Map["ret"] != "true" {
			t.Errorf("unroll: %v %v", reply, err)
		}
		c.removeJob(s, s.job)
	}

	t.Run("100 changes", func(t *testing.T) {
		t.Cleanup(func() { removeSafeModeItems(t, rest) }) // RouterOS keeps them
		s := open(t)
		for n := 1; n <= 101; n++ {
			if state, err := s.state(c.timeout); err != nil || !state.enabled {
				t.Fatalf("before change %d: %+v %v", n, state, err)
			}
			if _, err := CreateItem(t.Context(), safeModeEntry(n), safeModeList, s); err != nil {
				t.Fatal(err)
			}
		}
		if state, err := s.state(c.timeout); err != nil || state.enabled || !state.current {
			t.Errorf("after 101 changes: %+v %v", state, err)
		}
		spare(t)
		if kept, err := c.turnedOff(s, 30*time.Second); err != nil || !kept {
			t.Errorf("RouterOS has kept 101 changes, but the provider thinks otherwise: %v %v", kept, err)
		}
		c.removeJob(s, s.job)
		_ = s.Close()
		time.Sleep(2 * time.Second)
		if n := safeModeCount(t, rest); n != 101 {
			t.Errorf("%d entries after the end of the session, want 101", n)
		}
	})

	// While another session or a job of the same user undoes the changes, the state is that of more than 100 changes.
	// The provider must not take it for that.
	for _, how := range []string{"another session", "a job"} {
		t.Run("undone by "+how, func(t *testing.T) {
			seen := 0
			for range 4 {
				s := open(t)
				for n := 1; n <= 60; n++ {
					if _, err := CreateItem(t.Context(), safeModeEntry(n), safeModeList, s); err != nil {
						t.Fatal(err)
					}
				}
				rule := MikrotikItem{"chain": "input", "action": "drop", "protocol": "tcp", "dst-port": "4999", "comment": safeModeMark}
				if _, err := CreateItem(t.Context(), rule, "/ip/firewall/filter", s); err != nil {
					t.Fatal(err)
				}
				spare(t)
				other, err := c.connect(c.timeout)
				if err != nil {
					t.Fatal(err)
				}
				words := []string{"/safe-mode/unroll"}
				if how == "a job" {
					words = []string{"/execute", "=script=/safe-mode/unroll"}
				}
				done := make(chan error, 1)
				go func() { _, err := other.do(c.timeout, words...); done <- err }()
				state := safeModeState{enabled: true}
				for start := time.Now(); state.enabled && time.Since(start) < 20*time.Second; {
					if state, err = s.state(c.timeout); err != nil {
						t.Fatal(err)
					}
				}
				if state.current {
					seen++
				}
				if kept, err := c.turnedOff(s, 30*time.Second); err != nil || kept {
					t.Errorf("the changes are undone, but the provider thinks that they stay: %v %v", kept, err)
				}
				if n := safeModeCount(t, rest); n != 0 {
					t.Errorf("%d entries, want 0", n)
				}
				if err := <-done; err != nil {
					t.Error(err)
				}
				_ = other.Close()
				c.removeJob(s, s.job)
				_ = s.Close()
			}
			t.Logf("enabled=false with current=true during the undo: %d of 4", seen)
		})
	}

	// The provider keeps so many changes, too, as long as it can still connect.
	t.Run("100 changes of others", func(t *testing.T) {
		t.Cleanup(func() { removeSafeModeItems(t, rest) })
		s := open(t)
		w := write(s, crudCreate, safeModeList, safeModeEntry(1))
		for n := 2; n <= 102; n++ {
			if _, err := CreateItem(t.Context(), safeModeEntry(n), safeModeList, c.ApiClient); err != nil {
				t.Fatal(err)
			}
		}
		if state, err := s.state(c.timeout); err != nil || state.enabled || !state.current {
			t.Errorf("after 101 changes of others: %+v %v", state, err)
		}
		if err := errors.Join(w.err, c.confirm(s, []*safeModeWrite{w}, time.Now())); err != nil {
			t.Error(err)
		}
		if n := safeModeCount(t, rest); n != 102 {
			t.Errorf("%d entries, want 102", n)
		}
	})

	// The check would pass too early if a rule took longer to work.
	t.Run("delay of a rule", func(t *testing.T) {
		trackConnections(t, rest) // The undo goes over the session that adds the rule.
		var slowest time.Duration // the last connection that the rule let through
		for i := range 4 {
			s := open(t)
			rule := MikrotikItem{"chain": "input", "action": "passthrough", "comment": safeModeMark}
			if w := write(s, crudCreate, "/ip/firewall/filter", rule); w.err != nil {
				t.Fatal(w.err)
			}
			time.Sleep(time.Duration(i) * 250 * time.Millisecond)
			rule = MikrotikItem{"chain": "input", "action": "drop", "protocol": "tcp", "dst-port": "8728,8729",
				"connection-state": "new", "comment": safeModeMark}
			if w := write(s, crudCreate, "/ip/firewall/filter", rule); w.err != nil {
				t.Fatal(w.err)
			}
			for start := time.Now(); ; {
				try := time.Now()
				fresh, err := c.connect(500 * time.Millisecond)
				if err != nil {
					break
				}
				slowest = max(slowest, try.Sub(start))
				_ = fresh.Close()
				if time.Since(start) > 5*time.Second {
					t.Fatal("the rule does not work after 5 seconds")
				}
			}
			unroll(t, s)
			_ = s.Close()
		}
		t.Logf("a rule still did not work %v after the answer", slowest)
		if slowest > c.times.settle-200*time.Millisecond {
			t.Errorf("a rule needs %v to work, the check comes after %v", slowest, c.times.settle)
		}
	})

	t.Run("without an undo", func(t *testing.T) {
		clients, err := ReadItems(nil, "/system/ntp/client", rest)
		if err != nil || len(*clients) == 0 {
			t.Fatal(clients, err)
		}
		setServers := func(servers string) *safeModeWrite {
			return &safeModeWrite{method: crudPost, url: &URL{Path: "/system/ntp/client"}, item: MikrotikItem{"servers": servers}}
		}
		before := setServers((*clients)[0]["servers"])
		t.Cleanup(func() {
			if err := c.ApiClient.SendRequest(before.method, before.url, before.item, nil); err != nil {
				t.Errorf("putting back the NTP servers %q: %v", before.item["servers"], err)
			}
		})
		user, err := CreateItem(t.Context(), MikrotikItem{"name": safeModeMark, "group": "read", "password": rand.Text()}, "/user", rest)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := DeleteItem(&ItemId{Id, user.GetID(Id)}, "/user", rest); err != nil {
				t.Error(err)
			}
		})

		s := open(t)
		if w := write(s, crudCreate, safeModeList, safeModeEntry(1)); w.err != nil || w.noUndo {
			t.Errorf("an address list entry: %+v", w)
		}
		servers := setServers("192.0.2.123")
		if c.write(s, servers); servers.err != nil || !servers.noUndo {
			t.Errorf("the NTP servers: %+v", servers)
		}
		password := MikrotikItem{".id": user.GetID(Id), "password": rand.Text()}
		if w := write(s, crudUpdate, "/user", password); w.err != nil || !w.noUndo {
			t.Errorf("the password of a user: error %v, no undo %v", w.err, w.noUndo)
		}
		unroll(t, s)
		if n := safeModeCount(t, rest); n != 0 {
			t.Errorf("%d entries after the undo", n)
		}
	})

	// The menus that are written without Safe Mode.
	t.Run("certificates and files", func(t *testing.T) {
		file, err := CreateItem(t.Context(), MikrotikItem{"name": safeModeMark + ".txt", "contents": "before"}, "/file", rest)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if diags := fileDelete(t.Context(), file.GetID(Id), rest); diags.HasError() {
				t.Error(diags)
			}
		})
		s := open(t)
		w := write(s, crudCreate, "/certificate", MikrotikItem{"name": safeModeMark, "common-name": safeModeMark})
		if w.err != nil {
			t.Fatal(w.err)
		}
		if w := write(s, crudUpdate, "/file", MikrotikItem{".id": file.GetID(Id), "contents": "after"}); w.err != nil {
			t.Fatal(w.err)
		}
		unroll(t, s)
		certificates, err := ReadItemsFiltered([]string{"name=" + safeModeMark}, "/certificate", rest)
		if err != nil || len(*certificates) != 1 {
			t.Fatalf("the certificate after the undo: %v %v", certificates, err)
		}
		if err := DeleteItem(&ItemId{Id, (*certificates)[0].GetID(Id)}, "/certificate", rest); err != nil {
			t.Error(err)
		}
		files, err := PrintItems("/file", []string{"name=" + safeModeMark + ".txt"}, nil, rest)
		if err != nil || len(files) != 1 || !strings.Contains(files[0]["contents"], "after") {
			t.Errorf("the file after the undo: %v %v", files, err)
		}
	})
	checkSafeModeFree(t, c)
}

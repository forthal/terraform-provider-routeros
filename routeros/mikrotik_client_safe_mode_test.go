package routeros

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3/proto"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// safeModeRouter is a router with an API that has Safe Mode as it was measured on a hAP ax3 with RouterOS 7.25.3
// (ADR-0006). An item with a comment "block ..." cuts off the API: "block new" new connections only, "block all"
// everything. A firewall rule works between 0 and 1 second after the answer. Here it is not a matter of time, or the
// tests would depend on the load of the computer: a block works when the next connection comes, which is the check.
type safeModeRouter struct {
	t       *testing.T
	address string
	slow    time.Duration // the time that an undo takes after a session ends: first the block goes, then the rest
	proxy   bool          // something on the way keeps a connection, and what is stuck in it, after a reset of the client
	started time.Time

	// answer replaces an answer: it returns "" for the usual one, "close" to end the connection, "hang" for no answer,
	// "lost" to carry the command out and end the connection, or the message of an error.
	answer func(session, command string) string

	mu       sync.Mutex
	opened   *sync.Cond // mu, for the end of a block
	ids      int
	items    []MikrotikItem // each has its "path"
	blocked  string
	block    string // works with the next connection
	sessions map[string]net.Conn
	holder   string // the session that holds Safe Mode
	enabled  bool
	undoing  bool   // another session or a job undoes the changes: current=true and enabled=false until the end
	stale    string // the session whose Safe Mode RouterOS turned off, after another one took it: it still says current=true
	undo     []func()
	history  []MikrotikItem // the newest first
	recorded int            // the number of the last change in the history
	asked    int            // times that somebody asked for the history
	oldUndo  int            // bytes of undo that it sent of changes from before the test
	jobs     map[string]*time.Timer
	log      []string // the commands, without logins and reads
	logins   int
	most     int // changes in one Safe Mode
	resets   int // connections that the client ended with a reset

	keepOrder bool // the undo does not put back the order of a menu
}

const safeModeFilter = "/ip/firewall/filter"

func newSafeModeRouter(t *testing.T) *safeModeRouter {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	r := &safeModeRouter{t: t, address: l.Addr().String(), started: time.Now().Add(-time.Hour), ids: 0x100,
		sessions: map[string]net.Conn{}, slow: 40 * time.Millisecond, jobs: map[string]*time.Timer{}}
	r.opened = sync.NewCond(&r.mu)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go r.serve(conn)
		}
	}()
	return r
}

// newID is called with mu.
func (r *safeModeRouter) newID() string {
	r.ids++
	return fmt.Sprintf("*%X", r.ids)
}

func (r *safeModeRouter) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r.mu.Lock()
	session := r.newID()
	known := false // to a firewall that lets established connections through
	r.sessions[session] = conn
	if r.block != "" {
		r.blocked, r.block = r.block, ""
		r.opened.Broadcast()
	}
	r.mu.Unlock()

	// The kernel of the test has what the client sent. A router behind a block gets it later, unless the client threw
	// it away with a reset.
	var reset, hidden bool
	gone := func() bool { return reset || r.sessions[session] == nil } // with mu
	sentences := make(chan []string, 100)
	go func() {
		defer close(sentences)
		for in := bufio.NewReader(conn); ; {
			words, err := readAPISentence(in)
			if err != nil {
				r.mu.Lock()
				if errors.Is(err, syscall.ECONNRESET) {
					r.resets++
				}
				hidden = r.proxy && errors.Is(err, syscall.ECONNRESET)
				reset = !hidden && errors.Is(err, syscall.ECONNRESET)
				r.opened.Broadcast()
				r.mu.Unlock()
				return
			}
			sentences <- words
		}
	}()
	out := proto.NewWriter(conn)
	for words := range sentences {
		r.mu.Lock()
		for (r.blocked == "all" || r.blocked == "new" && !known) && !gone() {
			r.opened.Wait()
		}
		if gone() {
			r.mu.Unlock()
			break
		}
		known = true
		how := ""
		if r.answer != nil {
			how = r.answer(session, words[0])
		}
		if gone() { // answer can wait
			r.mu.Unlock()
			break
		}
		r.mu.Unlock()
		var rows []MikrotikItem
		var done MikrotikItem
		message := how
		switch how {
		case "close":
			_ = conn.Close()
			continue
		case "hang":
			continue
		case "", "lost":
			rows, done, message = r.run(session, words)
		}
		if how == "lost" {
			_ = conn.Close()
			continue
		}
		r.mu.Lock()
		for r.blocked == "all" && !gone() {
			r.opened.Wait()
		}
		r.mu.Unlock()
		for _, row := range rows {
			writeSentence(out, "!re", row)
		}
		if message != "" {
			writeSentence(out, "!trap", MikrotikItem{"message": message})
		}
		writeSentence(out, "!done", done)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for (r.blocked == "all" || hidden) && r.sessions[session] != nil { // the router does not notice the end of the connection
		r.opened.Wait()
	}
	r.end(session)
}

// end ends a session. It is called with mu, as unroll is.
func (r *safeModeRouter) end(session string) {
	if r.stale == session {
		r.stale = ""
	}
	if conn := r.sessions[session]; conn != nil {
		_ = conn.Close()
	}
	delete(r.sessions, session)
	r.opened.Broadcast()
	if r.holder != session {
		return
	}
	if !r.enabled { // turned off: the changes stay
		r.release()
		return
	}
	undo := r.undo
	r.undo, r.enabled, r.holder = nil, false, "the undo" // print says enabled=false already, and nobody can take it
	later := func(f func()) {
		time.AfterFunc(r.slow, func() { r.mu.Lock(); defer r.mu.Unlock(); f() })
	}
	later(func() {
		if len(undo) > 0 {
			r.blocked, r.block = "", ""
			r.opened.Broadcast()
		}
		later(func() { r.undo = undo; r.unroll() })
	})
}

func writeSentence(out proto.Writer, word string, values MikrotikItem) {
	out.BeginSentence()
	out.WriteWord(word)
	for k, v := range values {
		out.WriteWord("=" + k + "=" + v)
	}
	_ = out.EndSentence()
}

func (r *safeModeRouter) unroll() {
	for _, undo := range slices.Backward(r.undo) {
		undo()
	}
	r.release()
}

func (r *safeModeRouter) release() { r.undo, r.holder, r.enabled, r.undoing = nil, "", false, false }

// unrollByOther is what another session of the same user or a job does, with a rule among the changes.
func (r *safeModeRouter) unrollByOther() {
	r.enabled, r.undoing = false, true
	time.AfterFunc(3*r.slow, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.unroll()
		r.opened.Broadcast()
	})
}

// wait waits until something is so on the router, which is asked with mu.
func (r *safeModeRouter) wait(what string, is func() bool) {
	r.t.Helper()
	for start := time.Now(); ; time.Sleep(time.Millisecond) {
		r.mu.Lock()
		ok := is()
		r.mu.Unlock()
		if ok {
			return
		}
		if time.Since(start) > 10*time.Second {
			r.t.Fatal("the router is not so after 10 seconds: ", what)
		}
	}
}

// afterWrite does something on the router when the provider has the answer to its first write, and before it checks.
func (r *safeModeRouter) afterWrite(do func()) {
	done := false
	r.answer = func(_, command string) string {
		if command == "/system/history/print" && len(r.items) > 0 && !done {
			done = true
			do()
		}
		return ""
	}
}

// afterMove does something on the router when the provider reads the history after its first move.
func (r *safeModeRouter) afterMove(do func()) {
	done := false
	r.answer = func(_, command string) string {
		if command == "/system/history/print" && !done && slices.Contains(r.log, safeModeFilter+"/move") {
			done = true
			do()
		}
		return ""
	}
}

var reSafeModeJob = regexp.MustCompile(`^:delay (\d+)s; :if \(\[:len \[/system script job find where \.id=(\*\w+)\]\] > 0\) do=\{(.+)\}$`)

func (r *safeModeRouter) run(session string, words []string) (rows []MikrotikItem, done MikrotikItem, message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	args, above := MikrotikItem{}, ""
	var ids []bool // the stack of the query: whether the entry is one of these
	is := func(id string) bool {
		ids = nil
		for _, word := range words[1:] {
			if want, ok := strings.CutPrefix(word, "?.id="); ok {
				ids = append(ids, id == want)
			} else if word == "?#|" {
				n := len(ids) - 2
				ids = append(ids[:n], ids[n] || ids[n+1])
			}
		}
		return !slices.Contains(ids, false)
	}
	for _, word := range words[1:] {
		if id, ok := strings.CutPrefix(word, "?>.id="); ok {
			above = id
		} else if k, v, ok := strings.Cut(strings.TrimPrefix(word, "="), "="); ok {
			args[k] = v
		}
	}
	command := words[0]
	path, verb := command[:strings.LastIndex(command, "/")], command[strings.LastIndex(command, "/"):]
	if verb != "/print" && command != "/login" {
		r.log = append(r.log, strings.TrimSpace(command+" "+args["comment"]))
	}
	ok := MikrotikItem{"ret": "true"}
	switch command {
	case "/login":
		r.logins++
	case "/system/identity/print":
		return []MikrotikItem{{"name": "router"}}, nil, ""
	case "/system/resource/print":
		return []MikrotikItem{{"uptime": time.Since(r.started).Truncate(time.Second).String(), "version": "7.25.3 (stable)"}}, nil, ""
	case "/safe-mode/print":
		row := MikrotikItem{"enabled": strconv.FormatBool(r.enabled), "current": strconv.FormatBool(r.holder == session || r.stale == session)}
		if r.enabled {
			row["user"], row["owner"] = "somebody", "winbox"
		}
		return []MikrotikItem{row}, nil, ""
	case "/safe-mode/take":
		if r.holder != "" && (r.enabled || r.undoing || r.holder == "the undo") {
			return nil, nil, ""
		}
		if r.holder != "" {
			r.stale = r.holder
		}
		r.holder, r.enabled = session, true
		return nil, ok, ""
	case "/safe-mode/release", "/safe-mode/unroll":
		for r.undoing {
			r.opened.Wait()
		}
		if r.holder == session && !r.enabled || r.stale == session { // after 5 seconds
			return nil, MikrotikItem{"ret": "false"}, ""
		}
		if r.holder == "" || !r.enabled && verb == "/unroll" {
			return nil, MikrotikItem{}, ""
		}
		if verb == "/unroll" {
			r.unroll()
		}
		r.release()
		return nil, ok, ""
	case "/system/script/job/print":
		// The command of this session, one that another session runs all the time, and one of a busy session.
		rows = []MikrotikItem{{".id": r.newID(), "parent": session}, {".id": "*2", "parent": "*1"}}
		if r.ids%3 != 0 {
			rows = append(rows, MikrotikItem{".id": r.newID(), "parent": "*3"})
		}
		return rows, nil, ""
	case "/execute":
		m := reSafeModeJob.FindStringSubmatch(args["script"])
		if m == nil {
			return nil, nil, "syntax error"
		}
		id := r.newID()
		delay, _ := strconv.Atoi(m[1])
		r.jobs[id] = time.AfterFunc(time.Duration(delay)*time.Second, func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			delete(r.jobs, id)
			switch {
			case r.sessions[m[2]] == nil:
			case m[3] == "/system script job remove "+m[2]:
				r.end(m[2])
			case m[3] == "/safe-mode/unroll" && r.enabled: // leaves the session, and what is stuck in it
				r.unroll()
				r.opened.Broadcast()
			}
		})
		return nil, MikrotikItem{"ret": id}, ""
	case "/system/script/job/remove":
		job := r.jobs[args[".id"]]
		if r.sessions[args[".id"]] != nil {
			r.end(args[".id"])
			return nil, nil, ""
		}
		if job == nil {
			return nil, nil, "no such item (4)"
		}
		job.Stop()
		delete(r.jobs, args[".id"])
	case "/system/history/print":
		r.asked++
		for _, entry := range r.history {
			if entry[".id"] > above && is(entry[".id"]) { // as text, as RouterOS does
				if !strings.Contains(args[".proplist"], "undo") {
					entry = MikrotikItem{".id": entry[".id"]}
				}
				if strings.HasPrefix(entry["undo"], "old") {
					r.oldUndo += len(entry["undo"])
				}
				rows = append(rows, entry)
			}
		}
		return rows, nil, ""
	default:
		return r.change(path, verb, args)
	}
	return nil, nil, ""
}

// record adds a change to the history, which has the last 100. It is called with mu.
func (r *safeModeRouter) record(undo string) {
	r.recorded++
	r.history = slices.Insert(r.history, 0, MikrotikItem{".id": fmt.Sprintf("*%X", r.recorded), "undo": undo})
	r.history = r.history[:min(len(r.history), 100)]
}

// fill gives the router a history of changes that end with a number, each with this undo.
func (r *safeModeRouter) fill(last int, undo string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recorded = max(last-100, 0)
	for r.recorded < last {
		r.record(undo)
	}
}

// change adds, sets or removes an item, or prints those of a menu. The undo of a set does not put back a field that had
// no value.
func (r *safeModeRouter) change(path, verb string, args MikrotikItem) (rows []MikrotikItem, done MikrotikItem, message string) {
	switch verb {
	case "/print":
		for _, item := range r.items {
			if item["path"] == path && (args["?.id"] == "" || args["?.id"] == item[".id"]) {
				rows = append(rows, maps.Clone(item))
			}
		}
		return rows, nil, ""
	case "/set", "/remove":
		i := slices.IndexFunc(r.items, func(item MikrotikItem) bool { return item[".id"] == args[".id"] })
		if i < 0 {
			return nil, nil, "no such item (4)"
		}
		item := r.items[i]
		old, undo, recorded := maps.Clone(item), "", verb == "/remove"
		if verb == "/remove" {
			r.items = slices.Delete(slices.Clone(r.items), i, i+1)
			undo = "add"
		} else {
			for k, v := range args {
				if k == "log-prefix" { // it has the value already, and does not show it
					continue
				}
				if k == "password" {
					recorded = true
				} else if item[k] != v {
					recorded = true
					undo += old[k]
					item[k] = v
				}
			}
		}
		if recorded {
			r.record(undo)
		}
		if r.enabled && recorded {
			r.undo = append(r.undo, func() {
				if verb == "/remove" && old["comment"] != "no undo" {
					r.items = append(r.items, old)
				}
				for k, v := range old {
					item[k] = v
				}
			})
		}
		return nil, nil, ""
	case "/move":
		f := &fakeRouter{menus: map[string][]MikrotikItem{path: r.items}}
		f.moved = func(string, []MikrotikItem) { // each item is a change, with an empty undo, and put back all the same
			old := r.items
			r.items = f.menus[path]
			r.record("")
			if r.enabled {
				r.undo = append(r.undo, func() {
					if !r.keepOrder {
						r.items = old
					}
					r.blocked, r.block = "", ""
					r.opened.Broadcast()
				})
				if r.most = max(r.most, len(r.undo)); len(r.undo) > 100 {
					r.undo, r.enabled = nil, false
				}
			}
		}
		return nil, nil, f.move(path, args)
	case "/add":
		if args["comment"] == "refused" {
			return nil, nil, "failure: already have such item"
		}
		id := r.newID()
		item := MikrotikItem{".id": id, "path": path, "comment": args["comment"]}
		r.items = append(r.items, item)
		comment, number, _ := strings.Cut(args["comment"], " changes ")
		if block, ok := strings.CutPrefix(comment, "block "); ok {
			r.block = block
		}
		changes := 1
		if number != "" {
			changes, _ = strconv.Atoi(number)
		}
		for range changes {
			if args["comment"] == "no undo" {
				r.record("")
			} else {
				r.record("remove " + id)
			}
			if r.enabled {
				r.undo = append(r.undo, func() {
					if args["comment"] != "no undo" {
						r.items = slices.DeleteFunc(r.items, func(i MikrotikItem) bool { return i[".id"] == id })
					}
					r.blocked, r.block = "", ""
					r.opened.Broadcast()
				})
				r.most = max(r.most, len(r.undo))
				if len(r.undo) > 100 {
					r.undo, r.enabled = nil, false
				}
			}
		}
		return nil, MikrotikItem{"ret": id}, ""
	}
	return nil, nil, "no such command"
}

// comments returns those of the items the router has.
func (r *safeModeRouter) comments() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	res := []string{}
	for _, item := range r.items {
		res = append(res, item["comment"])
	}
	slices.Sort(res)
	return res
}

// commands returns what the router got, without logins and reads.
func (r *safeModeRouter) commands() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.log)
}

func (r *safeModeRouter) held() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.holder
}

// clean fails if something is left of Safe Mode.
func (r *safeModeRouter) clean() {
	r.t.Helper()
	r.wait("nobody holds Safe Mode", func() bool { return r.holder == "" }) // for the end of a connection
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.jobs) > 0 {
		r.t.Errorf("left on the router: jobs %v", r.jobs)
	}
}

// client returns one with short times. A test that needs one of them to be over sets it.
func (r *safeModeRouter) client() *safeModeClient {
	r.t.Helper()
	api, err := newApiClientTimeout(context.Background(), r.address, "terraform", "", false, 500*time.Millisecond)
	if err != nil {
		r.t.Fatal(err)
	}
	c := newSafeModeClient(api, time.Second)
	c.times = safeModeTimes{timeout: 2 * time.Second, settle: 80 * time.Millisecond, join: 200 * time.Millisecond,
		margin: 500 * time.Millisecond, hold: 5 * time.Second, back: 5 * time.Second, dial: 300 * time.Millisecond,
		pause: 10 * time.Millisecond}
	return c
}

// patientClient is for a test in which every request gets an answer: a busy computer can take long for it.
func (r *safeModeRouter) patientClient() *safeModeClient {
	r.t.Helper()
	c := r.client()
	c.timeout, c.times.dial, c.times.timeout = 10*time.Second, 10*time.Second, time.Minute
	return c
}

// inOneGroup makes the writes in their order, and lets the group start when all of them wait. Otherwise the load of
// the computer, or a rule that works early, would split them into several groups.
func inOneGroup(c *safeModeClient, writes ...func() error) []error {
	for c.busy() { // the group before ends after the answer to its writes
		time.Sleep(time.Millisecond)
	}
	c.times.join = time.Minute
	c.mu.Lock()
	c.group = make(chan struct{})
	c.mu.Unlock()
	errs := make([]error, len(writes))
	var wg sync.WaitGroup
	for i, write := range writes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = write()
		}()
		for waiting := 0; waiting <= i; time.Sleep(time.Millisecond) {
			c.mu.Lock()
			waiting = len(c.waiting)
			c.mu.Unlock()
		}
	}
	go c.serve()
	wg.Wait()
	return errs
}

// safeModeAdds are writes for inOneGroup.
func safeModeAdds(c Client, comments ...string) []func() error {
	var res []func() error
	for _, comment := range comments {
		res = append(res, func() error { return safeModeAdd(c, comment)[0] })
	}
	return res
}

// add writes items at the same time, and returns their errors.
func safeModeAdd(c Client, comments ...string) []error {
	errs := make([]error, len(comments))
	var wg sync.WaitGroup
	for i, comment := range comments {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = CreateItem(context.Background(), MikrotikItem{"comment": comment}, "/ip/firewall/filter", c)
		}()
	}
	wg.Wait()
	return errs
}

func wantSafeModeError(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Errorf("no error, want one with %q", parts)
		return
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("the error lacks %q: %v", part, err)
		}
	}
	if noAnswer(err) {
		t.Errorf("a caller would wait for the result of the request: %v", err)
	}
}

// A change that does no harm stays, and the order of the commands is the one that keeps it safe.
func TestSafeModeKeeps(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	c.times.hold = time.Minute // as long the connection of a check is good for the next group
	for i := range 2 {
		if err := safeModeAdd(c, fmt.Sprint("fine ", i))[0]; err != nil {
			t.Fatal(err)
		}
	}
	r.clean()
	if got := r.comments(); !slices.Equal(got, []string{"fine 0", "fine 1"}) {
		t.Error("items", got)
	}
	want := []string{}
	for i := range 2 {
		want = append(want, "/safe-mode/take", "/execute", fmt.Sprint("/ip/firewall/filter/add fine ", i), "/safe-mode/release",
			"/system/script/job/remove")
	}
	if got := r.commands(); !slices.Equal(got, want) {
		t.Errorf("commands %q, want %q", got, want)
	}
	// The connection of the check serves the next group: the client under it, the first group, and two checks.
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.logins != 4 {
		t.Errorf("%d logins, want 4", r.logins)
	}
}

// The check comes no earlier than a firewall rule may need to work, also if the size of a group has ended it.
func TestSafeModeCheckWaits(t *testing.T) {
	t.Parallel()
	for _, comment := range []string{"fine", "fine changes 60"} {
		checkWaits(t, comment)
	}
}

func checkWaits(t *testing.T, comment string) {
	t.Helper()
	r := newSafeModeRouter(t)
	c := r.client()
	c.times.settle = 300 * time.Millisecond
	var written, checked time.Time
	r.answer = func(_, command string) string {
		if len(r.items) == 1 && command == "/system/history/print" {
			written = time.Now()
		} else if len(r.items) == 1 && command == "/login" {
			checked = time.Now()
		}
		return ""
	}
	if err := safeModeAdd(c, comment)[0]; err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if after := checked.Sub(written); after < c.times.settle {
		t.Errorf("%s: the check came %v after the write, want %v", comment, after, c.times.settle)
	}
}

// A check that cannot connect tries again as long as it has time: a change can cut the provider off for a moment only.
func TestSafeModeCheckTriesAgain(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	c.times.timeout = time.Minute
	failed := 0
	r.answer = func(_, command string) string {
		if command == "/login" && len(r.items) > 0 && failed < 5 {
			failed++
			return "close"
		}
		return ""
	}
	if err := safeModeAdd(c, "fine")[0]; err != nil {
		t.Error(err)
	}
	if got := r.comments(); !slices.Equal(got, []string{"fine"}) {
		t.Error("items", got)
	}
	r.clean()
	r.mu.Lock()
	defer r.mu.Unlock()
	if failed != 5 {
		t.Errorf("%d connections failed, want 5", failed)
	}
}

// A change that cuts the provider off is undone, and returns an error: by the provider over the connection that a
// firewall lets through, or by the job. One that ends its group at once is checked no earlier.
func TestSafeModeUndoes(t *testing.T) {
	t.Parallel()
	for _, block := range []string{"new", "all", "new changes 60"} {
		t.Run(block, func(t *testing.T) {
			t.Parallel()
			r := newSafeModeRouter(t)
			c := r.client()
			start := time.Now()
			err := safeModeAdd(c, "block "+block)[0]
			wantSafeModeError(t, err, "the router undid it", "could not connect to the router again")
			if strings.Contains(err.Error(), "-parallelism") {
				t.Error("one change has no others to look for:", err)
			}
			if byJob := !slices.Contains(r.commands(), "/safe-mode/unroll"); byJob != (block == "all") {
				t.Errorf("undone by the job: %v, after %v", byJob, time.Since(start))
			}
			if got := r.comments(); len(got) != 0 {
				t.Error("items", got)
			}
			r.clean()
			if err := safeModeAdd(c, "fine")[0]; err != nil {
				t.Error("the next change:", err)
			}
		})
	}
}

// A write that is stuck in the connection does not arrive after the undo, also if something on the way keeps the
// connection when the provider has dropped it. That is so for a create, an update and a delete.
func TestSafeModeStuckWrite(t *testing.T) {
	t.Parallel()
	for _, proxy := range []bool{false, true} {
		for _, method := range []crudMethod{crudCreate, crudUpdate, crudDelete} {
			t.Run(fmt.Sprintf("proxy %v%s", proxy, apiMethodName[method]), func(t *testing.T) {
				t.Parallel()
				r := newSafeModeRouter(t)
				r.items = []MikrotikItem{{".id": "*1", "path": safeModeFilter, "comment": "old"}}
				r.proxy = proxy
				c := r.client()
				url, item := &URL{Path: safeModeFilter}, MikrotikItem{".id": "*1", "comment": "stuck"}
				switch method {
				case crudCreate:
					delete(item, ".id")
				case crudDelete:
					url.Query, item = []string{"=.id=*1"}, nil
				}
				// Held back until the rule works: the read before a write would be stuck instead of it.
				held := false
				r.answer = func(_, command string) string {
					if command == safeModeFilter+apiMethodName[method] && len(r.items) == 2 && !held {
						held = true
						r.blocked = "all"
						for r.blocked == "all" {
							r.opened.Wait()
						}
					}
					return ""
				}
				stuck := func() error { return c.SendRequest(method, url, item, &MikrotikItem{}) }
				for _, err := range inOneGroup(c, append(safeModeAdds(c, "block all"), stuck)...) {
					wantSafeModeError(t, err, "the router undid it", "2 changes")
				}
				for range 2 { // at once, and when a late write has had its time
					if got := r.comments(); !slices.Equal(got, []string{"old"}) {
						t.Error("items", got)
					}
					time.Sleep(150 * time.Millisecond)
				}
				r.clean()
				r.mu.Lock()
				defer r.mu.Unlock()
				if r.resets == 0 { // on a slow computer a try to connect can end with one, too
					t.Error("the connection that was cut did not end with a reset")
				}
			})
		}
	}
}

// A write that comes while a group is cut off, before its undo has ended, belongs to the next group: it is made after the
// undo, and stays. So it has no error.
func TestSafeModeWriteDuringUndo(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.items = []MikrotikItem{{".id": "*1", "path": safeModeFilter, "comment": "old"}}
	cut := make(chan struct{})
	r.answer = func(_, command string) string {
		// The rule works right after the answer to its write: the group is cut off, and takes no more writes.
		if command == "/system/history/print" && len(r.items) == 2 {
			r.answer, r.blocked = nil, "all"
			close(cut)
			for r.blocked == "all" {
				r.opened.Wait()
			}
		}
		return ""
	}
	c := r.client()
	c.times.join = time.Minute // only the cut ends the group
	first := make(chan error, 1)
	go func() { first <- safeModeAdd(c, "block all")[0] }()
	<-cut
	item := MikrotikItem{".id": "*1", "comment": "new"}
	if err := c.SendRequest(crudUpdate, &URL{Path: safeModeFilter}, item, &MikrotikItem{}); err != nil {
		t.Error("the write of the next group:", err)
	}
	wantSafeModeError(t, <-first, "the router undid it")
	if got := r.comments(); !slices.Equal(got, []string{"new"}) {
		t.Error("items", got)
	}
	r.clean()
}

// A session that something on the way keeps is ended at once if the provider can connect, not only by the job.
func TestSafeModeEndsKeptSession(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.proxy = true
	r.answer = func(_, command string) string {
		if command == safeModeFilter+"/add" {
			return "hang"
		}
		return ""
	}
	c := r.client()
	c.times.timeout = 30 * time.Second
	start := time.Now()
	wantSafeModeError(t, safeModeAdd(c, "change")[0], "the router undid it")
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("undone after %v, only by the job", took)
	}
	r.clean()
}

// The job alone does the same if the provider was killed.
func TestSafeModeStuckWriteOfKilled(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.proxy = true
	c := r.client()
	s, err := c.open()
	if err != nil {
		t.Fatal(err)
	}
	for _, comment := range []string{"block all", "stuck"} {
		c.write(s, &safeModeWrite{method: crudCreate, url: &URL{Path: safeModeFilter}, item: MikrotikItem{"comment": comment}})
		r.mu.Lock()
		r.blocked = "all"
		r.mu.Unlock()
	}
	s.reset()
	r.wait("the job has undone the change", func() bool { return r.holder == "" })
	time.Sleep(150 * time.Millisecond) // for a late write
	if got := r.comments(); len(got) != 0 {
		t.Error("items", got)
	}
	r.clean()
}

// The error says what is still on the router after the undo, by what the router has and not by its history.
func TestSafeModeKeptByRouter(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		method  crudMethod
		item    MikrotikItem
		message string // "" if all is undone
	}{
		{"an update", crudUpdate, MikrotikItem{".id": "*1", "comment": "new"}, ""},
		{"a field without a value before", crudUpdate, MikrotikItem{".id": "*1", "comment": "new", "src-address": "secret"},
			"RouterOS did not undo src-address of /ip/firewall/filter/set"},
		{"an update that changes nothing", crudUpdate, MikrotikItem{".id": "*1", "comment": "old", "log-prefix": "x"}, ""},
		{"a field that the router does not show", crudUpdate, MikrotikItem{".id": "*1", "password": "secret"},
			"RouterOS may have no undo for /ip/firewall/filter/set"},
		{"a delete", crudDelete, MikrotikItem{".id": "*1"}, ""},
		{"a delete without an undo", crudDelete, MikrotikItem{".id": "*2"}, "did not put back what /ip/firewall/filter/remove"},
		{"a create", crudCreate, MikrotikItem{"comment": "new"}, ""},
		{"a create without an undo", crudCreate, MikrotikItem{"comment": "no undo"}, "is still on the router, and not in the state"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newSafeModeRouter(t)
			r.items = []MikrotikItem{{".id": "*1", "path": safeModeFilter, "comment": "old"},
				{".id": "*2", "path": safeModeFilter, "comment": "no undo"}}
			c := r.client()
			url := &URL{Path: safeModeFilter}
			if tt.method == crudDelete {
				url.Query, tt.item = []string{"=.id=" + tt.item[".id"]}, nil
			}
			write := func() error { return c.SendRequest(tt.method, url, tt.item, &MikrotikItem{}) }
			errs := inOneGroup(c, append(safeModeAdds(c, "block new"), write)...)
			wantSafeModeError(t, errs[0], "the router undid it", "2 changes")
			if strings.Contains(errs[0].Error(), "RouterOS") {
				t.Error("this one was undone:", errs[0])
			}
			err := errs[1]
			wantSafeModeError(t, err, "the router undid it", tt.message)
			if tt.message == "" && (strings.Contains(err.Error(), "RouterOS") || strings.Contains(err.Error(), "still on")) {
				t.Error("all is undone:", err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Error("the error has a value:", err)
			}
		})
	}
}

// Moves in order share a check, up to the changes that a group can have. None is sent after one that failed.
func TestSafeModeInOrder(t *testing.T) {
	t.Parallel()
	setup := func(n int) (*safeModeRouter, *safeModeClient, []MikrotikItem) {
		r := newSafeModeRouter(t)
		var moves []MikrotikItem // of all items to the end, so the order is the same after all of them
		for i := range n {
			id := fmt.Sprintf("*%X", i+1)
			r.items = append(r.items, MikrotikItem{".id": id, "path": safeModeFilter})
			moves = append(moves, MikrotikItem{"numbers": id})
		}
		return r, r.patientClient(), moves
	}
	count := func(r *safeModeRouter, command string) (n int) {
		for _, c := range r.commands() {
			if c == command {
				n++
			}
		}
		return n
	}
	url := &URL{Path: safeModeFilter}

	r, c, moves := setup(120)
	c.times.join = time.Minute
	if made, err := c.SendInOrder(crudMove, url, moves); made != 120 || err != nil {
		t.Error(made, err)
	}
	if groups := count(r, "/safe-mode/take"); groups != 3 || r.most > 60 || r.items[0][".id"] != "*1" {
		t.Errorf("%d groups, %d changes in one, first %v", groups, r.most, r.items[0])
	}
	r.clean()

	// The router refuses the third of five.
	r, c, moves = setup(5)
	moves[2] = MikrotikItem{"numbers": "*77"}
	if made, err := c.SendInOrder(crudMove, url, moves); made != 2 || err == nil || !strings.Contains(err.Error(), "no such item") {
		t.Error(made, err)
	}
	if got := strings.Join(testMoveIds(r.items), " "); got != "*3 *4 *5 *1 *2" || count(r, safeModeFilter+"/move") != 3 {
		t.Error("the router has", got, r.commands())
	}
	r.clean()

	// The check of the first group fails: what waits for the next one is not sent, and the order is back.
	for _, keepOrder := range []bool{false, true} {
		r, c, moves = setup(70)
		c.times.join, c.times.timeout, c.times.dial, r.keepOrder = time.Minute, 5*time.Second, time.Second, keepOrder
		r.afterMove(func() { r.block = "new" })
		made, err := c.SendInOrder(crudMove, url, moves)
		wantSafeModeError(t, err, "the router undid it")
		if made != 0 || count(r, safeModeFilter+"/move") != 50 {
			t.Errorf("made %d, sent %d", made, count(r, safeModeFilter+"/move"))
		}
		if err == nil {
			continue
		}
		if says := strings.Contains(err.Error(), "But RouterOS did not put back the order that /ip/firewall/filter/move changed"); says != keepOrder {
			t.Errorf("the order is kept: %v, and the error is %v", keepOrder, err)
		}
		if strings.Contains(err.Error(), "may have no undo") || strings.Contains(err.Error(), "parallelism") {
			t.Error(err)
		}
		if !keepOrder && r.items[0][".id"] != "*1" {
			t.Error("the router has", testMoveIds(r.items))
		}
	}
}

// Two lists of one menu in one group: after the undo the order is that from before the first move, for both of them.
func TestSafeModeTwoMoves(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	for _, id := range []string{"*1", "*2", "*3"} {
		r.items = append(r.items, MikrotikItem{".id": id, "path": safeModeFilter})
	}
	c := r.client()
	move := func(id string) func() error {
		return func() error {
			return c.SendRequest(crudMove, &URL{Path: safeModeFilter}, MikrotikItem{"numbers": id}, nil)
		}
	}
	for i, err := range inOneGroup(c, append(safeModeAdds(c, "block new"), move("*1"), move("*2"))...) {
		wantSafeModeError(t, err, "the router undid it", "3 changes shared the check")
		if err != nil && strings.Contains(err.Error(), "RouterOS") {
			t.Errorf("write %d was undone: %v", i, err)
		}
	}
	if got := strings.Join(testMoveIds(r.items), " "); got != "*1 *2 *3" {
		t.Error("the router has", got)
	}
}

func TestSafeModeSameOrder(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		before, after string
		same          bool
	}{{"*1,*2,*3", "*1,*2,*3", true}, {"*1,*2,*3", "*1,*3,*2", false}, {"*1,*2,*3", "*1,*9,*3", true}, {"*1,*2,*3", "*3,*9,*1", false}, {"", "", true}} {
		if got := sameOrder(tt.before, tt.after); got != tt.same {
			t.Errorf("%s and %s: %v", tt.before, tt.after, got)
		}
	}
}

// Writes that come at the same time share a check and its result. The router's own error stays with its write.
func TestSafeModeGroup(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	for i, err := range inOneGroup(c, safeModeAdds(c, "a", "b", "refused", "c")...) {
		if refused := err != nil; refused != (i == 2) || refused && !strings.Contains(err.Error(), "already have") {
			t.Errorf("write %d: %v", i, err)
		}
	}
	taken := func() (n int) {
		for _, command := range r.commands() {
			if command == "/safe-mode/take" {
				n++
			}
		}
		return n
	}
	if n := taken(); n != 1 {
		t.Errorf("%d groups, want 1", n)
	}
	errs := inOneGroup(c, safeModeAdds(c, "d", "block new", "refused", "no undo")...)
	wantSafeModeError(t, errs[0], "undid it", "4 changes", `comment="block new"`, `comment="d"`, "-parallelism=1")
	wantSafeModeError(t, errs[1], "undid it")
	if !strings.Contains(errs[2].Error(), "already have") {
		t.Error("the refused write:", errs[2])
	}
	wantSafeModeError(t, errs[3], "what /ip/firewall/filter/add", "is still on the router")
	if strings.Contains(errs[0].Error(), "still on") {
		t.Error("this one has an undo:", errs[0])
	}
	if got := r.comments(); !slices.Equal(got, []string{"a", "b", "c", "no undo"}) {
		t.Error("items", got)
	}
	r.clean()
}

// A write that comes a little later than the first one shares its check, too.
func TestSafeModeLaterWrite(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	c.times.timeout, c.times.settle, c.times.join = time.Minute, 2*time.Second, time.Minute
	first := make(chan error, 1)
	go func() { first <- safeModeAdd(c, "first")[0] }()
	r.wait("it has the first item", func() bool { return len(r.items) == 1 })
	time.Sleep(200 * time.Millisecond) // the first write is over, and its group waits for more
	if err := errors.Join(safeModeAdd(c, "later")[0], <-first); err != nil {
		t.Error(err)
	}
	if n := len(slices.DeleteFunc(r.commands(), func(command string) bool { return command != "/safe-mode/take" })); n != 1 {
		t.Errorf("%d groups, want 1", n)
	}
}

// A group stays below the 100 changes at which RouterOS turns Safe Mode off, whether each write is one or several.
func TestSafeModeGroupSize(t *testing.T) {
	t.Parallel()
	for comment, writes := range map[string]int{"fine": 120, "fine changes 9": 20} {
		t.Run(comment, func(t *testing.T) {
			t.Parallel()
			r := newSafeModeRouter(t)
			c := r.patientClient()
			c.times.join = time.Minute
			for _, err := range safeModeAdd(c, slices.Repeat([]string{comment}, writes)...) {
				if err != nil {
					t.Fatal(err)
				}
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.most > 60 || len(r.items) != writes {
				t.Errorf("%d changes in one group, %d items", r.most, len(r.items))
			}
		})
	}
}

// The older changes in the history do not count, and all the new ones do, also when their numbers get a digit more.
func TestSafeModeHistoryNumbers(t *testing.T) {
	t.Parallel()
	for _, last := range []int{0, 0x6, 0xF, 0x18, 0x5F, 0xF8, 0xFF, 0x130, 0xFF8, 0x1020} {
		t.Run(fmt.Sprintf("%X", last), func(t *testing.T) {
			t.Parallel()
			r := newSafeModeRouter(t)
			r.fill(last, "") // which nobody can undo
			r.mu.Lock()
			r.items = []MikrotikItem{{".id": "*1", "path": safeModeFilter, "comment": "user"}}
			r.mu.Unlock()
			c := r.client()
			password := func() error {
				return c.SendRequest(crudUpdate, &URL{Path: safeModeFilter}, MikrotikItem{".id": "*1", "password": "x"}, &MikrotikItem{})
			}
			writes := append(safeModeAdds(c, slices.Repeat([]string{"fine"}, 11)...), password)
			for i, err := range inOneGroup(c, append(writes, safeModeAdds(c, "block new")...)...) {
				wantSafeModeError(t, err, "the router undid it", "13 changes shared the check")
				if says := err != nil && strings.Contains(err.Error(), "RouterOS may have no undo"); says != (i == 11) {
					t.Errorf("write %d: %v", i, err)
				}
			}
			r.clean()
		})
	}
}

// The provider reads the numbers in the history, and then the undo of its own changes only: that of older ones can be
// long. A write that changes nothing needs no second request.
func TestSafeModeHistoryCount(t *testing.T) {
	t.Parallel()
	for _, last := range []int{0, 0xD, 0xFD, 0x400, 0xFFD, 0xDA0C} {
		r := newSafeModeRouter(t)
		r.fill(last, "old"+strings.Repeat("x", 10_000))
		c := r.patientClient()
		s, err := c.open()
		if err != nil {
			t.Fatal(err)
		}
		// write returns also how often it asked for the history.
		write := func(method crudMethod, item MikrotikItem) (*safeModeWrite, int) {
			w := &safeModeWrite{method: method, url: &URL{Path: safeModeFilter}, item: item, result: &MikrotikItem{}}
			asked := r.asked
			c.write(s, w)
			return w, r.asked - asked
		}
		var id string
		for n := 1; n <= 6; n++ {
			w, asked := write(crudCreate, MikrotikItem{"comment": "fine"})
			if w.err != nil || w.silent || w.noUndo || s.changes != n || asked != 2 {
				t.Errorf("*%X, write %d: %d changes, silent %v, no undo %v, asked %d times, %v", last, n, s.changes, w.silent, w.noUndo, asked, w.err)
			}
			id = (*w.result.(*MikrotikItem))["ret"]
		}
		w, asked := write(crudUpdate, MikrotikItem{".id": id, "comment": "fine"})
		if w.err != nil || !w.silent || s.changes != 6 || asked != 1 {
			t.Errorf("*%X, a write that changes nothing: %d changes, silent %v, asked %d times, %v", last, s.changes, w.silent, asked, w.err)
		}
		if r.oldUndo > 0 {
			t.Errorf("*%X: the provider got %d bytes of old undo", last, r.oldUndo)
		}
		_ = s.Close()
	}
}

// Both requests for the history share the time of one: a write leaves no more for them before the check.
func TestSafeModeHistoryTime(t *testing.T) {
	t.Parallel()
	const slow = 50 * time.Millisecond
	r := newSafeModeRouter(t)
	c := r.patientClient()
	s, err := c.open()
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	r.mu.Lock()
	r.answer = func(_, command string) string {
		if command == "/system/history/print" {
			if reads++; reads == 1 {
				time.Sleep(slow)
			}
		}
		return ""
	}
	r.mu.Unlock()
	w := &safeModeWrite{method: crudCreate, url: &URL{Path: safeModeFilter}, item: MikrotikItem{"comment": "fine"}}
	c.write(s, w)
	r.mu.Lock()
	defer r.mu.Unlock()
	if w.err != nil || reads != 2 || s.timeout > c.times.dial-slow { // s.timeout is that of the last request
		t.Errorf("%d reads, the second one had %v of %v, %v", reads, s.timeout, c.times.dial, w.err)
	}
	_ = s.Close()
}

// The count is exact wherever the numbers are, also with gaps, which undone groups leave, and with changes of others
// before and between all the requests.
func TestSafeModeHistoryCountRandom(t *testing.T) {
	t.Parallel()
	seed := rand.Uint64()
	random := rand.New(rand.NewPCG(seed, 0))
	for _, last := range []int{0, 5, 0xF, 0x10, 0x60, 0xF0, 0xFF, 0x100, 0x1F0, 0xE80, 0xEFF, 0xF01, 0xFFF, 0x1000, 0x10FF, 0x5000, 0xFE00, 0xFFF0, 0xFFFFF0} {
		for range 6 {
			r := newSafeModeRouter(t)
			r.fill(last, "old")
			gap := random.IntN(2) * random.IntN(700)
			r.recorded += gap
			c := r.patientClient()
			s, err := c.open()
			if err != nil {
				t.Fatal(err)
			}
			others, quiet := 0, false
			r.mu.Lock()
			r.answer = func(_, _ string) string {
				if !quiet && others < 40 && random.IntN(3) == 0 {
					for range 1 + random.IntN(4) {
						r.record("other")
						others++
					}
				}
				return ""
			}
			r.mu.Unlock()
			for n := 1; n <= 8; n++ {
				r.mu.Lock()
				quiet = n == 8 // the last write counts what came after the numbers were read
				r.mu.Unlock()
				w := &safeModeWrite{method: crudCreate, url: &URL{Path: safeModeFilter}, item: MikrotikItem{"comment": "fine"}}
				if c.write(s, w); w.err != nil || w.silent || w.noUndo {
					t.Errorf("seed %d, *%X and a gap of %d, write %d: silent %v, no undo %v, %v", seed, last, gap, n, w.silent, w.noUndo, w.err)
				}
			}
			if s.changes != 8+others {
				t.Errorf("seed %d, *%X and a gap of %d: %d changes, and not %d", seed, last, gap, s.changes, 8+others)
			}
			_ = s.Close()
		}
	}
}

// If RouterOS refuses to show the numbers, nobody knows how many changes there are, and the group ends. The provider
// then does not say that there is an undo, and neither does it if the change is no longer in the history.
func TestSafeModeHistoryRefused(t *testing.T) {
	t.Parallel()
	// The read in open, that of the numbers, that of the undo, and that of the undo without the change.
	for refused, changes := range []int{safeModeWrites, safeModeWrites, 1, 1} {
		r := newSafeModeRouter(t)
		r.fill(0x400, "old")
		reads := 0
		r.answer = func(_, command string) string {
			if command == "/system/history/print" {
				if reads++; reads == refused+1 {
					return "failure: busy"
				}
				if refused == 3 && reads == 3 {
					r.history = r.history[1:] // the newest is the first
				}
			}
			return ""
		}
		c := r.patientClient()
		s, err := c.open()
		if err != nil {
			t.Fatal(err)
		}
		w := &safeModeWrite{method: crudCreate, url: &URL{Path: safeModeFilter}, item: MikrotikItem{"comment": "fine"}}
		if c.write(s, w); w.err != nil || w.silent || !w.noUndo || s.changes != changes || r.oldUndo > 0 {
			t.Errorf("read %d refused: %d changes, silent %v, no undo %v, %d bytes of old undo, %v", refused+1, s.changes, w.silent, w.noUndo, r.oldUndo, w.err)
		}
		_ = s.Close()
	}
}

// Writes that make 9 changes each do not come to the 100 changes at which RouterOS turns Safe Mode off and keeps
// everything, wherever the numbers in the history are, with a gap between them, and when RouterOS refuses to show them.
// In 2.19.0 the provider missed changes right before a digit more, and the rule that cut it off stayed.
func TestSafeModeHistoryLimit(t *testing.T) {
	t.Parallel()
	never := func(int) bool { return false }
	for _, tt := range []struct {
		name       string
		last, next int
		refuse     func(read int) bool
	}{
		{"new", 0, 1, never},
		{"before 10", 0x8, 0x9, never},
		{"before 100", 0xF0, 0xF1, never},
		{"before 1000", 0xFF0, 0xFF1, never},
		{"a gap to 1000", 0xE80, 0x1000, never},
		{"a gap to 1001", 0xEFF, 0x1001, never},
		{"a gap to 10011", 0xFE00, 0x10011, never},
		{"first read refused", 0x400, 0x401, func(read int) bool { return read == 1 }},
		{"three reads refused", 0x400, 0x401, func(read int) bool { return read <= 3 }},
		{"every second read refused", 0x400, 0x401, func(read int) bool { return read%2 == 0 }},
		{"every third read refused", 0x400, 0x401, func(read int) bool { return read%3 == 0 }},
		{"only the first read works", 0x400, 0x401, func(read int) bool { return read > 1 }},
		{"every read refused", 0x400, 0x401, func(int) bool { return true }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newSafeModeRouter(t)
			r.fill(tt.last, "old")
			r.mu.Lock()
			r.recorded = tt.next - 1
			reads := 0
			r.answer = func(_, command string) string {
				if command == "/system/history/print" {
					if reads++; tt.refuse(reads) {
						return "failure: busy"
					}
				}
				return ""
			}
			r.mu.Unlock()
			c := r.client()
			errs := inOneGroup(c, safeModeAdds(c, append(slices.Repeat([]string{"fine changes 9"}, 13), "block new")...)...)
			wantSafeModeError(t, errs[13], "the router undid it")
			failed := 0
			for _, err := range errs {
				if err != nil {
					failed++
				}
			}
			if got := r.comments(); slices.Contains(got, "block new") || len(got) != 14-failed {
				t.Errorf("%d items %v, errors %v", len(got), got, errs)
			}
			r.mu.Lock()
			most := r.most
			r.mu.Unlock()
			if most > 100 {
				t.Errorf("%d changes in one group", most)
			}
			r.clean()
		})
	}
}

// RouterOS keeps the changes of a Safe Mode that it turned off. If the check passes they are good, and no error may
// take them out of the state. Those of others count, too, also at the last moment.
func TestSafeModeTurnedOffHarmless(t *testing.T) {
	t.Parallel()
	for _, late := range []bool{false, true} {
		r := newSafeModeRouter(t)
		comment := "harmless changes 150"
		if late {
			comment = "harmless"
			r.answer = func(_, command string) string {
				if command == "/safe-mode/release" {
					r.undo, r.enabled = nil, false
				}
				return ""
			}
		}
		c := r.client()
		c.times.hold = 10 * time.Second // the spare connection shows it at once
		start := time.Now()
		if err := safeModeAdd(c, comment)[0]; err != nil || time.Since(start) > 5*time.Second {
			t.Errorf("late %v: %v after %v", late, err, time.Since(start))
		}
		if len(r.comments()) != 1 {
			t.Errorf("late %v: items %v, commands %v", late, r.comments(), r.commands())
		}
		r.clean()
	}
}

// Somebody else takes Safe Mode after RouterOS has turned that of the provider off. The change stays, and the provider
// neither waits for the end of the other one nor ends it.
func TestSafeModeTurnedOffAndTaken(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	c.times.hold = 10 * time.Second
	prints := 0
	r.answer = func(_, command string) string {
		if command == "/safe-mode/print" {
			if prints++; prints == 1 {
				r.undo, r.enabled = nil, false
			} else if prints == 2 {
				r.stale, r.holder, r.enabled = r.holder, "*999", true
			}
		}
		if command == "/safe-mode/take" && r.holder != "" {
			return "not now"
		}
		return ""
	}
	start := time.Now()
	if err := safeModeAdd(c, "harmless")[0]; err != nil || time.Since(start) > 5*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	if r.held() != "*999" || len(r.comments()) != 1 {
		t.Errorf("held by %q, items %v", r.held(), r.comments())
	}
}

// Another session of the same user undoes the changes while the provider looks. The state is then the same as after more
// than 100 changes, until the undo has ended. The change must not be in the state.
func TestSafeModeUndoneByOther(t *testing.T) {
	t.Parallel()
	for _, at := range []string{"/safe-mode/print", "/safe-mode/release"} {
		for _, comment := range []string{"harmless", "block new"} {
			t.Run(at[1:]+" "+comment, func(t *testing.T) {
				t.Parallel()
				r := newSafeModeRouter(t)
				once := false
				r.answer = func(_, command string) string {
					if command == at && !once {
						once = true
						r.unrollByOther()
					}
					return ""
				}
				if at == "/safe-mode/release" && comment == "block new" {
					t.Skip("the provider does not release a change that fails the check")
				}
				c := r.client()
				c.times.timeout, c.times.margin, c.times.dial = 5*time.Second, 3*time.Second, 2*time.Second
				wantSafeModeError(t, safeModeAdd(c, comment)[0], "somebody else ended")
				if got := r.comments(); len(got) != 0 {
					t.Error("items", got)
				}
				r.clean()
			})
		}
	}
}

// A connection for which RouterOS refuses the release after an undo is closed: it would hold Safe Mode, and every later
// change would fail.
func TestSafeModeRefusedReleaseAfterUndo(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	refused := false
	r.answer = func(_, command string) string {
		switch {
		case command == safeModeFilter+"/add" && !refused:
			return "lost"
		case command == "/safe-mode/release" && !refused:
			refused = true
			return "action timed out - try again"
		}
		return ""
	}
	c := r.client()
	wantSafeModeError(t, safeModeAdd(c, "change")[0], "the router undid it")
	r.clean()
	if err := safeModeAdd(c, "next")[0]; err != nil {
		t.Error("the next change:", err)
	}
}

// The read before a write is stuck, not the write: more time for the write would not help.
func TestSafeModeStuckLook(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.items = []MikrotikItem{{".id": "*1", "path": safeModeFilter, "comment": "old"}}
	r.answer = func(_, command string) string {
		if command == safeModeFilter+"/print" {
			return "hang"
		}
		return ""
	}
	c := r.client()
	c.timeout = 20 * time.Second
	err := c.SendRequest(crudUpdate, &URL{Path: safeModeFilter}, MikrotikItem{".id": "*1", "comment": "new"}, &MikrotikItem{})
	wantSafeModeError(t, err, "ended during the change", "undid it")
	if strings.Contains(err.Error(), "safe_mode_timeout") || slices.Contains(r.commands(), safeModeFilter+"/set new") {
		t.Errorf("%v, commands %v", err, r.commands())
	}
}

// The timeout of an address list entry counts down by itself, which is no change that the undo left.
func TestSafeModeTimeoutCountsDown(t *testing.T) {
	c := &safeModeClient{ApiClient: &ApiClient{}}
	for _, tt := range []struct {
		path, before string
		says         bool
	}{
		{safeModeList, "59m", false}, {"/ipv6/firewall/address-list", "59m", false},
		{safeModeList, "", true}, {"/ip/pool", "59m", true},
	} {
		r := newSafeModeRouter(t)
		r.items = []MikrotikItem{{".id": "*1", "path": tt.path, "timeout": "58m"}}
		c.times = r.client().times
		c.ctx, c.HostURL = context.Background(), r.address
		var err error
		if c.spare, err = c.connect(time.Second); err != nil {
			t.Fatal(err)
		}
		before := MikrotikItem{".id": "*1"}
		if tt.before != "" {
			before["timeout"] = tt.before
		}
		w := &safeModeWrite{method: crudUpdate, url: &URL{Path: tt.path}, item: MikrotikItem{".id": "*1", "timeout": "1h"}, before: &before}
		if got := c.keptByRouter(safeModeError{cause: true, undone: true}, w); (got != "") != tt.says {
			t.Errorf("%+v: %q", tt, got)
		}
	}
}

// Without an answer on the item after the undo, the error says nothing of what the router kept: that is not known.
func TestSafeModeKeptNotKnown(t *testing.T) {
	c := &safeModeClient{ApiClient: &ApiClient{}}
	w := &safeModeWrite{method: crudUpdate, url: &URL{Path: safeModeFilter}, item: MikrotikItem{".id": "*1", "comment": "new"},
		before: &MikrotikItem{".id": "*1", "comment": "old"}}
	if got := c.keptByRouter(safeModeError{cause: true, undone: true}, w); got != "" {
		t.Errorf("says %q", got)
	}
	w.noUndo = true
	if got := c.keptByRouter(safeModeError{cause: true, undone: true}, w); !strings.Contains(got, "may have no undo") {
		t.Errorf("without an undo: %q", got)
	}
}

// A stream of writes does not keep the first one waiting without end.
func TestSafeModeGroupEnds(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	c.times.timeout, c.times.settle, c.times.join = time.Minute, time.Second, 200*time.Millisecond
	first := make(chan error, 1)
	go func() { first <- safeModeAdd(c, "fine")[0] }()
	var wg sync.WaitGroup
	defer wg.Wait()
	for start := time.Now(); time.Since(start) < 10*time.Second; { // each comes before the settle time of the one before is over
		select {
		case err := <-first:
			if err != nil {
				t.Error(err)
			}
			return
		case <-time.After(250 * time.Millisecond):
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := safeModeAdd(c, "fine")[0]; err != nil {
					t.Error(err)
				}
			}()
		}
	}
	t.Error("the first write waits as long as others come")
}

// A login that the router refuses is not tried again, which could look like an attack.
func TestSafeModeRefusedLogin(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	tries := 0
	r.mu.Lock()
	r.answer = func(_, command string) string {
		if command == "/login" && len(r.items) > 0 {
			tries++
			return "invalid user name or password (6)"
		}
		return ""
	}
	r.mu.Unlock()
	wantSafeModeError(t, safeModeAdd(c, "change")[0], "could not connect to the router again", "invalid user name")
	r.mu.Lock()
	defer r.mu.Unlock()
	if tries != 1 {
		t.Errorf("%d logins that the router refused, want 1", tries)
	}
}

// A write has to end in time for the check, whatever the timeout of a request is, and the error says why.
func TestSafeModeSlowWrite(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.answer = func(_, command string) string {
		if command == safeModeFilter+"/add" {
			return "hang"
		}
		return ""
	}
	c := r.client()
	c.timeout = 20 * time.Second
	start := time.Now()
	wantSafeModeError(t, safeModeAdd(c, "slow")[0], "did not answer the change in the", "safe_mode_timeout", "undid it")
	if took := time.Since(start); took > c.timeout {
		t.Error("the write took", took)
	}
	r.clean()
}

// The error names the writes without secrets: the name of an SNMP community is one.
func TestSafeModeErrorMasksSecrets(t *testing.T) {
	w := &safeModeWrite{method: crudCreate, url: &URL{Path: "/snmp/community"}, item: MikrotikItem{"name": "hunter2", "comment": "c"}}
	if got := w.String(); strings.Contains(got, "hunter2") || !strings.Contains(got, `comment="c"`) {
		t.Error(got)
	}
}

// Callers wait after some errors of the router or the connection, because it may have carried the request out. After an
// undo there is nothing to wait for.
func TestSafeModeErrorIsFinal(t *testing.T) {
	for _, err := range []error{context.DeadlineExceeded, errors.New(`{"detail":"Session closed","error":400}`),
		errors.New("from RouterOS device: action timed out - try again, if error continues contact MikroTik support")} {
		if !noAnswer(err) {
			t.Error("callers do not wait after", err)
		}
		if noAnswer(newSafeModeError("%s", safeModeCause(err))) {
			t.Error("callers would wait after", safeModeCause(err))
		}
	}
}

// The connection of a check serves the next group, unless it is old or the router has ended it.
func TestSafeModeSpare(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		do   func(r *safeModeRouter, c *safeModeClient)
		more int // logins of the next group and its check
	}{
		{"good", func(*safeModeRouter, *safeModeClient) {}, 1},
		{"old", func(_ *safeModeRouter, c *safeModeClient) { c.spareSince = time.Now().Add(-2 * c.times.hold) }, 2},
		{"dead", func(r *safeModeRouter, c *safeModeClient) {
			r.mu.Lock()
			defer r.mu.Unlock()
			for session, conn := range r.sessions {
				if conn.RemoteAddr().String() == c.spare.conn.LocalAddr().String() {
					r.end(session)
				}
			}
		}, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newSafeModeRouter(t)
			c := r.client()
			c.times.hold = time.Minute // as long the spare one is not old
			logins := func() int { r.mu.Lock(); defer r.mu.Unlock(); return r.logins }
			if err := safeModeAdd(c, "first")[0]; err != nil {
				t.Fatal(err)
			}
			for c.busy() { // the group ends after the answer to its writes
				time.Sleep(time.Millisecond)
			}
			tt.do(r, c)
			before := logins()
			if err := safeModeAdd(c, "second")[0]; err != nil {
				t.Error(err)
			}
			if more := logins() - before; more != tt.more {
				t.Errorf("%d logins, want %d", more, tt.more)
			}
			for c.busy() {
				time.Sleep(time.Millisecond)
			}
			r.wait("two sessions are open: the client under it, and the spare one", func() bool { return len(r.sessions) == 2 })
			runtime.KeepAlive(c) // its connections are closed without it
		})
	}
}

func (c *safeModeClient) busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.group != nil
}

// Nothing is checked if the router refused every write: there is no change, and the check takes a second and more.
func TestSafeModeAllRefused(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	for _, err := range inOneGroup(c, safeModeAdds(c, "refused", "refused")...) {
		if err == nil || !strings.Contains(err.Error(), "already have") {
			t.Error(err)
		}
	}
	r.clean()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.logins != 2 { // the client under it, and the group
		t.Errorf("%d logins, want 2", r.logins)
	}
}

// The provider does not say that a change was undone when it cannot see that, and leaves the job, which may still act.
func TestSafeModeUndoNotSeen(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.slow = time.Hour // the undo is not to end while the provider looks
	r.answer = func(_, command string) string {
		switch {
		case command == safeModeFilter+"/add":
			return "lost"
		case command == "/safe-mode/take" && len(r.items) > 0:
			return "not now"
		case command == "/system/script/job/remove":
			return "not enough permissions"
		}
		return ""
	}
	c := r.client()
	c.times.hold = 300 * time.Millisecond
	err := safeModeAdd(c, "change")[0]
	wantSafeModeError(t, err, "cannot tell whether that has ended")
	if strings.Contains(err.Error(), "undid it") {
		t.Error("the provider cannot know that:", err)
	}
	if slices.Contains(r.commands(), "/safe-mode/release") {
		t.Error("commands", r.commands())
	}
}

// The same if Safe Mode stays held: by a session that the router does not end, or by somebody else.
func TestSafeModeStaysHeld(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.slow = time.Hour
	r.answer = func(_, command string) string {
		if command == safeModeFilter+"/add" {
			return "lost"
		}
		return ""
	}
	c := r.client()
	c.times.timeout, c.times.hold = time.Minute, 300*time.Millisecond // the job is not to end while the test looks
	wantSafeModeError(t, safeModeAdd(c, "change")[0], "cannot tell whether that has ended", "still held")
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.jobs) != 1 || len(r.items) != 1 {
		t.Errorf("jobs %v, items %v: the job has to stay until the undo has ended", r.jobs, r.items)
	}
}

// Somebody else makes more than 100 changes before the check: RouterOS keeps the change, and the error says so.
func TestSafeModeTurnedOff(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.afterWrite(func() { r.undo, r.enabled = nil, false })
	wantSafeModeError(t, safeModeAdd(r.client(), "block new")[0], "RouterOS has kept it", "100 changes")
	if len(r.comments()) != 1 || slices.Contains(r.commands(), "/safe-mode/unroll") {
		t.Errorf("items %v, commands %v", r.comments(), r.commands())
	}
	r.clean()
}

func TestSafeModeOfOthers(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	r.mu.Lock()
	r.holder, r.enabled = "*999", true
	r.mu.Unlock()
	c.times.hold = 300 * time.Millisecond
	for _, err := range safeModeAdd(c, "a", "b", "c") {
		wantSafeModeError(t, err, "nothing was written", `the user "somebody" (winbox)`)
	}
	if r.held() != "*999" || len(r.comments()) != 0 || slices.Contains(r.commands(), "/safe-mode/release") || slices.Contains(r.commands(), "/safe-mode/unroll") {
		t.Errorf("the Safe Mode of somebody else: %v, items %v, commands %v", r.held(), r.comments(), r.commands())
	}

	// It ends while the provider waits.
	c.times.hold = time.Minute
	time.AfterFunc(100*time.Millisecond, func() { r.mu.Lock(); r.release(); r.mu.Unlock() })
	if err := safeModeAdd(c, "a")[0]; err != nil {
		t.Error(err)
	}
	r.clean()
}

// A failure at any of the commands gives an error or keeps the change, and never one without the other.
func TestSafeModeFailures(t *testing.T) {
	t.Parallel()
	const add = "/ip/firewall/filter/add"
	for _, tt := range []struct {
		command, how string
		kept         bool
		message      string // "" for no error
	}{
		{"/safe-mode/take", "close", false, "nothing was written"},
		{"/safe-mode/take", "no such command prefix", false, "did not turn on Safe Mode: from RouterOS device: no such command"},
		{"/system/script/job/print", "close", false, "nothing was written"},
		{"/system/script/job/print", "not enough permissions", false, "did not start the job"},
		{"/execute", "close", false, "nothing was written"},
		{"/execute", "hang", false, "nothing was written"},
		{"/execute", "not enough permissions", false, "did not start the job"},
		{"/system/history/print", "not enough permissions", true, ""},
		{add, "close", false, "the router undid it"},
		{add, "lost", false, "the router undid it"},
		{add, "hang", false, "the router undid it"},
		{"/safe-mode/print", "close", false, "the router undid it"},
		{"/safe-mode/release", "close", false, "has kept it or not"},
		{"/safe-mode/release", "not enough permissions", false, "did not release Safe Mode"},
		{"/safe-mode/release", "lost", true, "has kept it or not"},
		{"/system/script/job/remove", "close", true, ""},
		{"/system/script/job/remove", "no such item (4)", true, ""},
	} {
		t.Run(tt.command[1:]+" "+tt.how, func(t *testing.T) {
			t.Parallel()
			r := newSafeModeRouter(t)
			c := r.client()
			first := ""
			r.answer = func(session, command string) string {
				if command != tt.command || first != "" && first != session {
					return ""
				}
				first = session // later ones work
				return tt.how
			}
			err := safeModeAdd(c, "change")[0]
			if tt.message == "" && err != nil {
				t.Error(err)
			} else if tt.message != "" {
				wantSafeModeError(t, err, tt.message)
			}
			r.wait("nobody holds Safe Mode", func() bool { return r.holder == "" }) // for the undo after the end of the connection
			if got := r.comments(); (len(got) == 1) != tt.kept {
				t.Errorf("items %v, kept should be %v", got, tt.kept)
			}
			r.mu.Lock()
			r.answer = nil
			r.mu.Unlock()
			if err := safeModeAdd(c, "next")[0]; err != nil {
				t.Error("the next change:", err)
			}
		})
	}
}

// Another session of the same user can end Safe Mode. The provider must not end one that is not its own any more.
func TestSafeModeEndedBySomebody(t *testing.T) {
	t.Parallel()
	for _, comment := range []string{"fine", "block new"} {
		r := newSafeModeRouter(t)
		r.afterWrite(func() { r.holder = "*999" }) // and has taken it for itself
		wantSafeModeError(t, safeModeAdd(r.client(), comment)[0], "somebody else ended", `not "terraform"`)
		if r.held() != "*999" {
			t.Error("the provider ended the Safe Mode of somebody else")
		}
	}
}

// The same at the last moment, after the provider has looked.
func TestSafeModeEndedBeforeRelease(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	r.answer = func(_, command string) string {
		if command == "/safe-mode/release" {
			r.release()
		}
		return ""
	}
	wantSafeModeError(t, safeModeAdd(r.client(), "fine")[0], "somebody else ended")
	r.clean()
}

// RouterOS keeps the changes over a restart.
func TestSafeModeRestart(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	c.times.timeout, c.times.margin = 5*time.Second, time.Second
	r.answer = func(_, command string) string {
		if command != "/safe-mode/print" || r.started.After(time.Now().Add(-time.Minute)) {
			return ""
		}
		time.Sleep(3 * time.Second)
		r.started, r.undo = time.Now(), nil
		return "close"
	}
	wantSafeModeError(t, safeModeAdd(c, "change")[0], "the router restarted")
	if len(r.comments()) != 1 {
		t.Error("items", r.comments())
	}
}

// A read that was cut off by a change of another resource gets its answer after the undo.
func TestSafeModeReadDuringBlock(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		wantSafeModeError(t, safeModeAdd(c, "block all")[0], "undid it")
	}()
	r.wait("it is cut off", func() bool { return r.blocked == "all" })
	if _, err := ReadItems(nil, "/system/identity", c); err != nil {
		t.Error("the read:", err)
	}
	wg.Wait()

	// Without a change there is nothing to wait for.
	r.mu.Lock()
	reads := 0
	r.answer = func(string, string) string { reads++; return "hang" }
	r.mu.Unlock()
	_, err := ReadItems(nil, "/system/identity", c)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil || reads != 1 {
		t.Errorf("a router that does not answer: %v after %d reads", err, reads)
	}
}

// RouterOS cannot undo changes of files and certificates, so they need no Safe Mode.
func TestSafeModeNotForFilesAndCertificates(t *testing.T) {
	t.Parallel()
	r := newSafeModeRouter(t)
	c := r.client()
	for _, path := range []string{"/file", "/certificate", "/certificate/scep-server"} {
		if _, err := CreateItem(context.Background(), MikrotikItem{"comment": "x"}, path, c); err != nil {
			t.Error(path, err)
		}
	}
	if slices.Contains(r.commands(), "/safe-mode/take") {
		t.Error("commands", r.commands())
	}
	if !safeModeUndoes("/files") || !safeModeUndoes("/ip/dns") {
		t.Error("another menu goes without Safe Mode")
	}
}

func TestSafeModeOption(t *testing.T) {
	for _, name := range []string{"ROS_SAFE_MODE", "ROS_SAFE_MODE_TIMEOUT"} {
		t.Setenv(name, "")
		_ = os.Unsetenv(name)
	}
	r := newSafeModeRouter(t)
	client := func(attrs map[string]interface{}) (Client, diag.Diagnostics) {
		attrs["routeros_version"] = "7.25.3"
		if attrs["hosturl"] == nil {
			attrs["hosturl"] = "api://" + r.address
		}
		return testNewClient(t, attrs)
	}
	if c, diags := client(map[string]interface{}{}); diags.HasError() || usesSafeMode(c) {
		t.Errorf("without the option: %T %v", c, diags)
	}
	c, diags := client(map[string]interface{}{"safe_mode": true, "bulk_read_refresh": true})
	if diags.HasError() || !usesSafeMode(c) || c.(*bulkReadClient).Client.(*safeModeClient).times.timeout != time.Minute {
		t.Errorf("with the option: %T %v", c, diags)
	}
	for _, hosturl := range []string{"http://127.0.0.1", "https://127.0.0.1", "127.0.0.1"} {
		if _, diags := client(map[string]interface{}{"safe_mode": true, "hosturl": hosturl}); !diags.HasError() ||
			!strings.Contains(diags[0].Summary, "use apis://") {
			t.Errorf("%s: %v", hosturl, diags)
		}
	}
	// A router that this run creates: its address is not known in the plan.
	if _, diags := client(map[string]interface{}{"safe_mode": true, "hosturl": ""}); diags.HasError() {
		t.Error("a hosturl that is not known yet:", diags)
	}
	t.Setenv("ROS_SAFE_MODE", "true")
	t.Setenv("ROS_SAFE_MODE_TIMEOUT", "120")
	c, diags = client(map[string]interface{}{})
	if safe, ok := c.(*safeModeClient); diags.HasError() || !ok || safe.times.timeout != 2*time.Minute {
		t.Errorf("from the environment: %T %v", c, diags)
	}
}

// The state keeps the values of the router when an update is undone, in the provider as Terraform gets it. Without
// safe_mode it has the planned ones, as before. If the case of the set fails, the SDK has changed: correct the
// documentation, too.
func TestSafeModeState(t *testing.T) {
	rule := func(port string) map[string]string {
		return map[string]string{"chain": "input", "action": "drop", "protocol": "tcp", "dst_port": port}
	}
	entry := func(comment string) map[string]string {
		return map[string]string{"list": "l", "address": "192.0.2.1", "comment": comment}
	}
	for _, tt := range []struct {
		name, path, attr string
		old, planned     map[string]string
		set              bool // the SDK takes the planned value of a set after every apply
	}{
		{"routeros_ip_firewall_addr_list", safeModeList, "comment", entry("old"), entry("planned"), false},
		{"routeros_ip_firewall_filter", safeModeFilter, "action", rule("1"),
			map[string]string{"chain": "input", "action": "accept", "protocol": "tcp", "dst_port": "1"}, false},
		{"routeros_ip_firewall_filter", safeModeFilter, "dst_port", rule("1"), rule("8728,8729"), true},
	} {
		for _, safe := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s %s safe mode %v", tt.name, tt.attr, safe), func(t *testing.T) {
				r := newSafeModeRouter(t)
				item := MikrotikItem{".id": "*1", "path": tt.path}
				for attr, v := range tt.old {
					item[strings.ReplaceAll(attr, "_", "-")] = v
				}
				r.items = []MikrotikItem{item}
				r.answer = func(_, command string) string {
					if command == tt.path+"/set" {
						return "close"
					}
					return ""
				}
				var c Client = r.client()
				if !safe {
					c = c.(*safeModeClient).ApiClient
				}
				p := Provider()
				p.SetMeta(c)
				run := &widenedRun{t: t, name: tt.name, server: schema.NewGRPCProviderServer(p)}
				object := func(id string, attrs map[string]string) *tfprotov5.DynamicValue {
					attrs = maps.Clone(attrs)
					if id != "" {
						attrs["id"] = id
					}
					return testObject(t, tt.name, attrs)
				}
				state, planned, config := object("*1", tt.old), object("*1", tt.planned), object("", tt.planned)
				plan, err := run.server.PlanResourceChange(t.Context(), &tfprotov5.PlanResourceChangeRequest{TypeName: tt.name,
					PriorState: state, ProposedNewState: planned, Config: config})
				if err != nil || len(plan.Diagnostics) > 0 {
					t.Fatal(err, plan.Diagnostics)
				}
				res, err := run.server.ApplyResourceChange(t.Context(), &tfprotov5.ApplyResourceChangeRequest{TypeName: tt.name,
					PriorState: state, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
				if err != nil || len(res.Diagnostics) == 0 {
					t.Fatal("no error from the update:", err)
				}
				want := planned
				if safe && !tt.set {
					want = state
				}
				if got, want := run.values(res.NewState)[tt.attr], run.values(want)[tt.attr]; !got.RawEquals(want) {
					t.Errorf("the state has %s %#v, want %#v", tt.attr, got, want)
				}
			})
		}
	}
}

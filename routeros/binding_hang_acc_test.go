package routeros

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Which writes make the DHCPv6 server of RouterOS hang at a later write of a binding? In run 51862162462 it was every
// second round of the lifecycle test: a round that passed left something behind, the next write of a binding hung, and
// RouterOS restarted the service ("service malfunction"), after which one round passed again. These tests send the
// requests of that round themselves, and leave out what is not needed. They fail on purpose, so that the log of the job
// has the answers. Not to be merged.

const (
	bindingMenu   = "/ipv6/dhcp-server/binding"
	bindingSilent = 8 * time.Second // a write takes some milliseconds
)

// bindingOp is one write. ref names the item in this test. Those with the same batch, one after the other, are sent at
// the same time where the case says so, as Terraform does.
type bindingOp struct {
	name, batch, verb, menu, ref string
	item                         MikrotikItem
}

func (o bindingOp) String() string {
	return strings.TrimSpace(fmt.Sprintf("%s %s %s %s", o.menu, o.verb, o.ref, strings.Join(words(o.item), " ")))
}

// bindingRound are the writes of one round of TestAccIpv6DhcpServerBindingTest_basic, in the order of its log.
func bindingRound() (ops []bindingOp) {
	batch := ""
	op := func(name, verb, menu, ref string, item MikrotikItem) {
		ops = append(ops, bindingOp{name, batch, verb, menu, ref, item})
	}
	needs := func(cycle string) {
		batch = cycle + " needs"
		op("pool", "add", "/ipv6/pool", "pool-a", MikrotikItem{"name": "lifecycle-a", "prefix": "2001:db8:a::/48", "prefix-length": "64"})
		op("option", "add", "/ipv6/dhcp-server/option", "option-a", MikrotikItem{"name": "lifecycle-a", "code": "65001", "value": "0x0a"})
		op("pool", "add", "/ipv6/pool", "pool-b", MikrotikItem{"name": "lifecycle-b", "prefix": "2001:db8:b::/48", "prefix-length": "128"})
		op("option", "add", "/ipv6/dhcp-server/option", "option-b", MikrotikItem{"name": "lifecycle-b", "code": "65002", "value": "0x0b"})
		op("queue", "add", "/queue/simple", "queue-a", MikrotikItem{"name": "lifecycle-a", "target": "2001:db8:a::/48"})
		op("queue", "add", "/queue/simple", "queue-b", MikrotikItem{"name": "lifecycle-b", "target": "2001:db8:b::/48"})
		op("bridge", "add", "/interface/bridge", "bridge-a", MikrotikItem{"name": "lifecycle-a"})
		op("bridge", "add", "/interface/bridge", "bridge-b", MikrotikItem{"name": "lifecycle-b"})
		if cycle == "first" {
			op("least binding", "add", bindingMenu, "least", MikrotikItem{"duid": "0x00030001020000000101", "iaid": "1"})
		}
		batch = cycle + " servers"
		op("server", "add", "/ipv6/dhcp-server", "server-a", MikrotikItem{"name": "lifecycle-a", "interface": "lifecycle-a", "prefix-pool": "lifecycle-a"})
		op("server", "add", "/ipv6/dhcp-server", "server-b", MikrotikItem{"name": "lifecycle-b", "interface": "lifecycle-b", "address-pool": "lifecycle-b"})
	}
	remove := func(cycle, binding string) {
		batch = cycle + " removed"
		op("option", "remove", "/ipv6/dhcp-server/option", "option-a", nil)
		op("server", "remove", "/ipv6/dhcp-server", "server-b", nil)
		op("option", "remove", "/ipv6/dhcp-server/option", "option-b", nil)
		op("queue", "remove", "/queue/simple", "queue-a", nil)
		op(binding+" binding", "remove", bindingMenu, binding, nil)
		op("server", "remove", "/ipv6/dhcp-server", "server-a", nil)
		op("queue", "remove", "/queue/simple", "queue-b", nil)
		batch = cycle + " pools removed"
		op("pool", "remove", "/ipv6/pool", "pool-a", nil)
		op("bridge", "remove", "/interface/bridge", "bridge-a", nil)
		op("pool", "remove", "/ipv6/pool", "pool-b", nil)
		op("bridge", "remove", "/interface/bridge", "bridge-b", nil)
	}
	one := MikrotikItem{
		"address": "2001:db8:a:1::/64", "address-lists": "lifecycle-a", "allow-dual-stack-queue": "yes", "comment": "lifecycle",
		"dhcp-option": "lifecycle-a", "disabled": "yes", "duid": "0x00030001020000000101", "ia-type": "pd", "iaid": "1",
		"insert-queue-before": "bottom", "life-time": "1d", "parent-queue": "lifecycle-a", "prefix-pool": "lifecycle-a",
		"queue-type": "pcq-upload-default", "rate-limit": "10M/20M", "server": "lifecycle-a",
	}
	two := MikrotikItem{
		"address": "2001:db8:b::1/128", "address-lists": "lifecycle-b,lifecycle-a", "allow-dual-stack-queue": "no",
		"comment": "lifecycle changed", "dhcp-option": "lifecycle-b,lifecycle-a", "disabled": "no", "duid": "0x00030001020000000102",
		"ia-type": "na", "iaid": "4294967295", "insert-queue-before": "first", "life-time": "2d", "parent-queue": "lifecycle-b",
		"prefix-pool": "lifecycle-b", "queue-type": "pcq-download-default", "rate-limit": "20M/40M", "server": "lifecycle-b",
	}
	needs("first")
	remove("first", "least")
	needs("second")
	batch = "created"
	op("full binding", "add", bindingMenu, "full", one)
	batch = "changed"
	op("change", "set", bindingMenu, "full", two)
	batch = "drift"
	op("drift", "set", bindingMenu, "full", MikrotikItem{"comment": "lifecycle"})
	batch = "other"
	op("other binding", "add", bindingMenu, "other", one)
	batch = "changed again"
	op("drift", "set", bindingMenu, "full", two)
	batch = "other removed"
	op("other binding", "remove", bindingMenu, "other", nil)
	batch = "left out"
	op("left out", "set", bindingMenu, "full", MikrotikItem{
		"!allow-dual-stack-queue": "", "!insert-queue-before": "", "!parent-queue": "", "!queue-type": "", "address": "2001:db8:b::1/128",
		"address-lists": "", "comment": "", "dhcp-option": "", "duid": "0x00030001020000000101", "ia-type": "pd", "iaid": "4294967295",
		"prefix-pool": "", "rate-limit": "", "server": "all",
	})
	remove("second", "full")
	return ops
}

// bindingWithout leaves out what has one of these names, and the arguments that need it.
func bindingWithout(ops []bindingOp, names ...string) (res []bindingOp) {
	uses := map[string][]string{
		"pool": {"prefix-pool", "address-pool"}, "option": {"dhcp-option"}, "queue": {"parent-queue", "!parent-queue"}, "server": {"server"},
	}
	for _, o := range ops {
		if slices.Contains(names, o.name) {
			continue
		}
		o.item = maps.Clone(o.item)
		for _, n := range names {
			for _, field := range uses[n] {
				if _, ok := o.item[field]; !ok || n == "server" && o.item[field] == "all" {
					continue
				}
				if o.menu == "/ipv6/dhcp-server" {
					o.item[field] = "static-only" // a server needs one of the two
				} else {
					delete(o.item, field)
				}
			}
		}
		res = append(res, o)
	}
	return res
}

// bindingRouter sends a write, and returns the ID of a new item.
type bindingRouter interface {
	send(o bindingOp, id string) (string, error)
	reset() // after a hang: whatever the test has left is removed
	name() string
}

type bindingCase struct {
	name     string
	ops      []bindingOp
	atOnce   bool          // the writes of a batch at the same time
	batchGap time.Duration // between two batches; Terraform takes some 300 ms
	pause    time.Duration // after each write
	wait     time.Duration // before the writes that show the hang
}

type bindingResult struct {
	hung    string // the write that had no answer
	refused string // a write that RouterOS did not take: the case says nothing
}

var errBindingHung = errors.New("no answer")

// timed sends a write. One that takes too long is a hang: it ends when RouterOS restarts the service.
func bindingTimed(r bindingRouter, o bindingOp, id string, silent time.Duration, note func(string, ...any)) (string, error) {
	type answer struct {
		id  string
		err error
	}
	began, got := time.Now(), make(chan answer, 1)
	go func() {
		id, err := r.send(o, id)
		got <- answer{id, err}
	}()
	select {
	case a := <-got:
		return a.id, a.err
	case <-time.After(silent):
	}
	a := <-got
	note("      %s: no answer for %s, and then: %v", o, time.Since(began).Round(time.Second), a.err)
	return "", errBindingHung
}

// bindingTry sends the writes of a case, and then the ones that show whether the service hangs.
func bindingTry(r bindingRouter, c bindingCase, silent time.Duration, note func(string, ...any)) (res bindingResult) {
	var mu sync.Mutex
	ids := map[string]string{}
	run := func(o bindingOp) {
		mu.Lock()
		id := ids[o.ref]
		mu.Unlock()
		if o.verb != "add" && id == "" {
			return // left out
		}
		id, err := bindingTimed(r, o, id, silent, note)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case errors.Is(err, errBindingHung):
			if res.hung == "" || o.menu == bindingMenu {
				res.hung = o.verb + " " + o.menu + " (" + o.batch + ")"
			}
		case err != nil && res.refused == "":
			res.refused = fmt.Sprintf("%s: %v", o, err)
		case err == nil && o.verb == "add":
			ids[o.ref] = id
		case err == nil && o.verb == "remove":
			delete(ids, o.ref)
		}
	}
	defer func() {
		if res.hung != "" || res.refused != "" || len(ids) > 0 {
			r.reset()
		}
	}()
	for i := 0; i < len(c.ops); {
		n := i + 1
		for c.atOnce && n < len(c.ops) && c.ops[n].batch == c.ops[i].batch {
			n++
		}
		if i > 0 && c.ops[i].batch != c.ops[i-1].batch {
			time.Sleep(c.batchGap)
		}
		var wait sync.WaitGroup
		for _, o := range c.ops[i:n] {
			wait.Go(func() { run(o) })
		}
		wait.Wait()
		if res.hung != "" || res.refused != "" {
			return res
		}
		time.Sleep(c.pause)
		i = n
	}
	time.Sleep(c.wait)
	for i := range 3 {
		batch := fmt.Sprintf("after it, %d", i+1)
		for _, o := range []bindingOp{
			{"", batch, "add", bindingMenu, "probe", MikrotikItem{"duid": "0x00030001020000000109", "iaid": "9"}},
			{"", batch, "set", bindingMenu, "probe", MikrotikItem{"address": "2001:db8:c::/64", "comment": "probe"}},
			{"", batch, "remove", bindingMenu, "probe", nil},
		} {
			if run(o); res.hung != "" || res.refused != "" {
				return res
			}
		}
	}
	return res
}

// bindingTries is how often a case hung.
func bindingTries(r bindingRouter, c bindingCase, tries int, silent time.Duration, note func(string, ...any)) (hung int) {
	where, refused := map[string]int{}, ""
	for range tries {
		res := bindingTry(r, c, silent, note)
		if res.hung != "" {
			hung++
			where[res.hung]++
		} else if res.refused != "" {
			refused = "; refused: " + res.refused
		}
	}
	note("== %s, %s: %d of %d hung %v%s", r.name(), c.name, hung, tries, where, refused)
	return hung
}

// bindingShrink leaves out one thing after the other, and keeps it out when RouterOS still hangs.
func bindingShrink(r bindingRouter, c bindingCase, tries int, end time.Time, silent time.Duration, note func(string, ...any)) bindingCase {
	try := func(what string, ops []bindingOp) bool {
		if len(ops) == 0 || time.Now().After(end) {
			return false
		}
		smaller := c
		smaller.ops = ops
		for i := range tries {
			res := bindingTry(r, smaller, silent, func(string, ...any) {})
			if res.refused != "" {
				note("  without %s: refused: %s", what, res.refused)
				return false
			}
			if res.hung != "" {
				note("  without %s: still hangs (try %d): %s", what, i+1, res.hung)
				c = smaller
				return true
			}
		}
		note("  without %s: %d tries, no hang: it is needed", what, tries)
		return false
	}
	// The large parts first.
	firstCycle := slices.DeleteFunc(slices.Clone(c.ops), func(o bindingOp) bool { return strings.HasPrefix(o.batch, "first ") })
	try("the first cycle", firstCycle)
	for _, name := range []string{"other binding", "drift", "change", "left out", "option", "queue", "pool", "server", "bridge"} {
		try(name, bindingWithout(c.ops, name))
	}
	// Then each write, from the last one, and each argument, until nothing more can go.
	for again := true; again && time.Now().Before(end); {
		again = false
		for i := len(c.ops) - 1; i >= 0; i-- {
			if i < len(c.ops) && try(fmt.Sprintf("%q (%s)", c.ops[i], c.ops[i].batch), slices.Delete(slices.Clone(c.ops), i, i+1)) {
				again = true
			}
		}
		for i := range c.ops {
			for _, field := range slices.Sorted(maps.Keys(c.ops[i].item)) {
				if c.ops[i].verb == "add" && (field == "duid" || field == "iaid" || field == KeyName) || len(c.ops[i].item) == 1 {
					continue
				}
				ops := slices.Clone(c.ops)
				ops[i].item = maps.Clone(ops[i].item)
				delete(ops[i].item, field)
				if try(fmt.Sprintf("%s in %s %s", field, ops[i].verb, ops[i].ref), ops) {
					again = true
				}
			}
		}
	}
	if time.Now().After(end) {
		note("  the time is over: it may get smaller")
	}
	return c
}

func bindingList(ops []bindingOp) string {
	var res []string
	for _, o := range ops {
		res = append(res, "    "+o.String())
	}
	return strings.Join(res, "\n")
}

// bindingLive is the router of the test, over the API or REST.
type bindingLive struct {
	q     *questions
	host  string
	rest  *http.Client // nil: the API
	mu    sync.Mutex
	api   *ApiClient
	close func()
}

func newBindingLive(q *questions, host string, rest bool) *bindingLive {
	r := &bindingLive{q: q, host: host}
	if rest {
		r.rest = &http.Client{Timeout: 100 * time.Second, Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // a test router
		}}
	}
	return r
}

func (r *bindingLive) name() string {
	if r.rest != nil {
		return "REST"
	}
	return "API"
}

func (r *bindingLive) send(o bindingOp, id string) (string, error) {
	if r.rest == nil {
		return r.sendAPI(o, id)
	}
	method, path, body := map[string]string{"add": http.MethodPut, "set": http.MethodPatch, "remove": http.MethodDelete}[o.verb], o.menu, []byte(nil)
	if o.verb != "add" {
		path += "/" + id
	}
	if o.verb != "remove" {
		body, _ = json.Marshal(o.item)
	}
	req, err := http.NewRequest(method, "https://"+reHost.FindStringSubmatch(r.host)[1]+":"+cmpOr(os.Getenv("ROS_TEST_REST_PORT"), "443")+"/rest"+path, strings.NewReader(string(body)))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(os.Getenv("ROS_USERNAME"), os.Getenv("ROS_PASSWORD"))
	req.Header.Set("Content-Type", "application/json")
	res, err := r.rest.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode >= 300 {
		return "", fmt.Errorf("%d %.300s %w", res.StatusCode, b, err)
	}
	item := map[string]string{}
	_ = json.Unmarshal(b, &item)
	return item[".id"], nil
}

func (r *bindingLive) sendAPI(o bindingOp, id string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.api == nil {
		c, closeClient, err := testRouterClient()
		if err != nil {
			return "", err
		}
		r.api, r.close = c.(*ApiClient), closeClient
	}
	cmd := []string{o.menu + "/" + o.verb}
	if o.verb != "add" {
		cmd = append(cmd, "=.id="+id)
	}
	reply, err := r.api.run(append(cmd, words(o.item)...))
	if err != nil {
		if strings.Contains(err.Error(), "timeout") {
			r.close()
			r.api = nil
		}
		return "", err
	}
	return reply.Done.Map["ret"], nil
}

func (r *bindingLive) reset() {
	r.q.leftovers()
	time.Sleep(time.Second)
}

// malfunctions are the services that RouterOS restarted, by its log.
func (q *questions) malfunctions() string {
	rows, problem := q.ask("/log")
	var res []string
	for _, row := range rows {
		if strings.Contains(row["message"], "malfunction") || strings.Contains(row["topics"], "critical") {
			res = append(res, row["time"]+" "+row["message"])
		}
	}
	return fmt.Sprintf("the log has %d such lines %s\n    %s", len(res), problem, strings.Join(res[max(0, len(res)-4):], "\n    "))
}

// bindingFullTest runs the test of the resource over REST in a process of its own, without these steps.
func (q *questions) bindingFullTest(host, skip string) (failed string, writes []string) {
	log := filepath.Join(q.t.TempDir(), "rest.log")
	ctx, cancel := context.WithTimeout(q.t.Context(), 6*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.v", "-test.count=1", "-test.timeout=5m", "-test.run="+restHangTest+"/^REST$")
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), "ROS_HOSTURL="+host, "ROS_TEST_REST_LOG="+log, envBindingSkip+"="+skip)
	out, err := cmd.CombinedOutput()
	if err != nil {
		failed = restHangLines(string(out), regexp.MustCompile(`Error: |^\s*--- FAIL: |panic`), 6)
	}
	b, _ := os.ReadFile(log)
	for line := range strings.Lines(string(b)) {
		if regexp.MustCompile(`> (PUT|PATCH|DELETE) |`+restHangUnanswered).MatchString(line) || strings.Contains(line, "< 5") {
			writes = append(writes, "    "+strings.TrimSpace(line))
		}
	}
	return failed, writes
}

const envBindingSkip = "ROS_TEST_BINDING_SKIP"

// Is it the test before that makes the next write hang, and which of its steps?
func TestAccBindingHangSteps(t *testing.T) {
	host := os.Getenv("ROS_HOSTURL") // askRouter changes it
	q := askRouter(t)
	q.t.Cleanup(q.leftovers)
	r := newBindingLive(q, host, false)
	bindingTries(r, bindingCase{name: "only the writes that show the hang"}, 5, bindingSilent, q.note)
	end := time.Now().Add(38 * time.Minute)
	for i, c := range []struct {
		skip string
		wait time.Duration
	}{
		{"", 0}, {"", time.Minute}, {"left out", 0}, {"drift", 0}, {"several", 0}, {"import,import by name", 0}, {"minimal", 0},
		{"update,left out", 0}, {"left out,drift,several", 0}, {"minimal,drift,several,import,import by name", 0},
	} {
		tries, hung, first := 0, 0, 0
		for ; tries < 3 && time.Now().Before(end); tries++ {
			failed, writes := q.bindingFullTest(host, c.skip)
			if i == 0 && tries == 0 {
				q.note("  the writes of one round:\n%s", strings.Join(writes, "\n"))
			}
			if failed != "" {
				first++
				q.note("  without %q, the test itself failed:\n%s", c.skip, failed)
				r.reset()
				continue
			}
			if res := bindingTry(r, bindingCase{wait: c.wait}, bindingSilent, q.note); res.hung != "" {
				hung++
			} else if res.refused != "" {
				q.note("  refused: %s", res.refused)
			}
		}
		q.note("== the full test without the steps %q, then %s: %d rounds, the next write hung after %d, the test itself failed %d times", c.skip, c.wait, tries, hung, first)
	}
	q.note("%s", q.malfunctions())
}

// The writes of the test without Terraform, over the API and REST, with pauses.
func TestAccBindingHangReplay(t *testing.T) {
	host := os.Getenv("ROS_HOSTURL")
	q := askRouter(t)
	q.t.Cleanup(q.leftovers)
	end := time.Now().Add(35 * time.Minute)
	const gap = 300 * time.Millisecond
	for _, rest := range []bool{true, false} {
		r := newBindingLive(q, host, rest)
		for _, c := range []bindingCase{
			{name: "nothing before"},
			{name: "as Terraform sends them", ops: bindingRound(), atOnce: rest, batchGap: gap},
			{name: "one after the other", ops: bindingRound()},
			{name: "100 ms after each write", ops: bindingRound(), pause: 100 * time.Millisecond},
			{name: "500 ms after each write", ops: bindingRound(), pause: 500 * time.Millisecond},
			{name: "one after the other, and then 60 s", ops: bindingRound(), wait: time.Minute},
		} {
			if time.Now().Before(end) {
				bindingTries(r, c, 4, bindingSilent, q.note)
			}
		}
	}
	q.note("%s", q.malfunctions())
}

func TestAccBindingHangShrinkAPI(t *testing.T)  { testBindingShrink(t, false) }
func TestAccBindingHangShrinkREST(t *testing.T) { testBindingShrink(t, true) }

func testBindingShrink(t *testing.T, rest bool) {
	host := os.Getenv("ROS_HOSTURL")
	q := askRouter(t)
	q.t.Cleanup(q.leftovers)
	r := newBindingLive(q, host, rest)
	end := time.Now().Add(32 * time.Minute)
	for _, c := range []bindingCase{
		{name: "one after the other", ops: bindingRound()},
		{name: "as Terraform sends them", ops: bindingRound(), atOnce: rest, batchGap: 300 * time.Millisecond},
	} {
		if bindingTries(r, c, 4, bindingSilent, q.note) < 3 {
			continue
		}
		c = bindingShrink(r, c, 3, end, bindingSilent, q.note)
		c.name = "the smallest case"
		q.note("the smallest case:\n%s", bindingList(c.ops))
		bindingTries(r, bindingCase{name: "nothing before"}, 6, bindingSilent, q.note)
		bindingTries(r, c, 6, bindingSilent, q.note)
		c.name, c.pause = "the smallest case, 500 ms after each write", 500*time.Millisecond
		bindingTries(r, c, 4, bindingSilent, q.note)
		c.name, c.pause, c.wait = "the smallest case, and then 60 s", 0, time.Minute
		bindingTries(r, c, 3, bindingSilent, q.note)
		q.note("%s", q.malfunctions())
		return
	}
	q.note("neither hung in 3 of 4 tries: nothing to shrink. %s", q.malfunctions())
}

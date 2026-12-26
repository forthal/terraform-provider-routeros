package routeros

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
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

// What of the last step of TestAccIpv6DhcpServerBindingTest_basic makes the DHCPv6 server of RouterOS hang? In run
// 51878807776 the next write hung after 22 of 45 rounds with the step "left out", which clears the fields of a binding,
// and after a minute it never did. That step does two things: its write clears fields, and as the binding then has
// server=all, Terraform removes the servers at the same time as the binding, and not after it. These tests take the two
// apart. Each has a router of its own and ends after some 12 minutes. They fail on purpose. Not to be merged.

const (
	bindingShortTime   = 12 * time.Minute
	bindingShortRounds = 10
	bindingShortHangs  = 2 // enough to say that a case hangs
)

// bindingShort is one question. The writes of setup are sent once, until a hang; those of ops and end in each round, with
// the write that shows the hang after ops and after end.
type bindingShort struct {
	name            string
	setup, ops, end []bindingOp
	atOnce          bool // the writes of a batch at the same time, with a pause between two batches, as Terraform does
}

type bindingRun struct {
	r       bindingRouter
	c       bindingShort
	gap     time.Duration
	ids     map[string]string
	problem string // what RouterOS refused
	hung    string // the write that had no answer
}

func (b *bindingRun) send(ops []bindingOp) bool {
	for i := 0; i < len(ops); {
		n := i + 1
		for b.c.atOnce && n < len(ops) && ops[n].batch == ops[i].batch {
			n++
		}
		if b.c.atOnce && i > 0 {
			time.Sleep(b.gap)
		}
		var mu sync.Mutex
		var wait sync.WaitGroup
		for _, o := range ops[i:n] {
			mu.Lock()
			id := b.ids[o.ref]
			mu.Unlock()
			wait.Go(func() {
				id, err := b.r.send(o, id)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case errors.Is(err, errBindingHung):
					if b.hung == "" || o.menu == bindingMenu {
						b.hung = o.String()
					}
				case err != nil && b.problem == "":
					b.problem = fmt.Sprintf("%s: %v", o, err)
				case err == nil && o.verb == "add":
					b.ids[o.ref] = id
				}
			})
		}
		wait.Wait()
		if b.hung != "" || b.problem != "" {
			return false
		}
		i = n
	}
	return true
}

func bindingShows() (ops []bindingOp) {
	for range 3 {
		ops = append(ops,
			bindingOp{verb: "add", menu: bindingMenu, ref: "probe", item: MikrotikItem{"duid": "0x00030001020000000109", "iaid": "9"}},
			bindingOp{verb: "set", menu: bindingMenu, ref: "probe", item: MikrotikItem{"address": "2001:db8:c::/64", "comment": "probe"}},
			bindingOp{verb: "remove", menu: bindingMenu, ref: "probe"})
	}
	return ops
}

// bindingAsk says how often a case hung, and at which write.
func bindingAsk(r bindingRouter, c bindingShort, gap time.Duration, end time.Time, note func(string, ...any)) (rounds, hung int) {
	ready := false
	ids, where, problem := map[string]string{}, []string{}, ""
	for rounds < bindingShortRounds && hung < bindingShortHangs && problem == "" && time.Now().Before(end) {
		b := &bindingRun{r: r, c: c, gap: gap, ids: ids}
		at := "the setup"
		ok := ready || b.send(c.setup)
		if ready = ok; ok {
			rounds++
			for _, part := range []struct {
				name string
				ops  []bindingOp
			}{{"the writes asked about", c.ops}, {"the next write", bindingShows()}, {"the end of the round", c.end}, {"the write after the end", bindingShows()}} {
				if at = part.name; !b.send(part.ops) {
					break
				}
			}
		}
		if b.hung != "" {
			hung++
			where = append(where, fmt.Sprintf("round %d, %s: %s", rounds, at, b.hung))
		}
		problem = b.problem
		if b.hung != "" || b.problem != "" {
			r.reset()
			ids, ready = map[string]string{}, false
		}
	}
	// What this case has left must not count for the next one.
	r.reset()
	note("== %s: %d of %d rounds hung", c.name, hung, rounds)
	for _, w := range where {
		note("     %.330s", w)
	}
	if problem != "" {
		note("     RouterOS refused, so the case says nothing more: %s", problem)
	}
	if rounds < bindingShortRounds && hung < bindingShortHangs && problem == "" {
		note("     the time was over")
	}
	return rounds, hung
}

// bindingQuick is the router over REST, without the wait of a minute for each request that hangs.
type bindingQuick struct {
	*bindingLive
}

func newBindingQuick(q *questions, host string, silent time.Duration) *bindingQuick {
	r := newBindingLive(q, host, true)
	r.rest = &http.Client{Timeout: silent, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // a test router
	}}
	return &bindingQuick{bindingLive: r}
}

func (r *bindingQuick) send(o bindingOp, id string) (string, error) {
	id, err := r.bindingLive.send(o, id)
	if err != nil {
		for _, sign := range []string{"Client.Timeout", "deadline exceeded", "action timed out", "Session closed"} {
			if strings.Contains(err.Error(), sign) {
				return "", fmt.Errorf("%w: %.200s", errBindingHung, err)
			}
		}
	}
	return id, err
}

// reset waits until RouterOS takes a binding again, and removes what is left.
func (r *bindingQuick) reset() {
	began := time.Now()
	for time.Since(began) < 90*time.Second {
		if _, problem := r.q.ask(bindingMenu); problem == "" {
			o := bindingShows()[0]
			if id, err := r.send(o, ""); err == nil {
				o.verb, o.item = "remove", nil
				if _, err := r.send(o, id); err == nil {
					break
				}
			}
		}
		time.Sleep(time.Second)
	}
	if took := time.Since(began); took > 3*time.Second {
		r.q.note("     (RouterOS took a binding again after %s more)", took.Round(time.Second))
	}
	r.q.leftovers()
}

// bindingParts are the writes of the full round by their batches, without those of the first cycle.
func bindingParts() (needs, one, two, leftOut, removed []bindingOp) {
	for _, o := range bindingRound() {
		switch o.batch {
		case "second needs", "second servers":
			needs = append(needs, o)
		case "created":
			one = append(one, o)
		case "changed":
			two = append(two, o)
		case "left out":
			leftOut = append(leftOut, o)
		case "second removed", "second pools removed":
			removed = append(removed, o)
		}
	}
	return needs, one, two, leftOut, removed
}

// bindingClears are the cases with one field of the step "left out" each, and with all of them.
func bindingClears(fields ...string) (cases []bindingShort) {
	needs, one, two, leftOut, _ := bindingParts()
	gone := []bindingOp{{batch: "binding removed", verb: "remove", menu: bindingMenu, ref: "full"}}
	add := func(name string, item MikrotikItem) {
		change := leftOut[0]
		change.item = item
		cases = append(cases, bindingShort{name: name, setup: needs, ops: slices.Concat(one, two, []bindingOp{change}), end: gone})
	}
	add("nothing cleared, only another comment", MikrotikItem{"comment": "another"})
	add("all of the step at once", leftOut[0].item)
	for _, f := range fields {
		v, ok := leftOut[0].item[f]
		if !ok {
			panic("the step does not send " + f)
		}
		add(fmt.Sprintf("only %s=%q", f, v), MikrotikItem{f: v})
	}
	return cases
}

func bindingAskAll(t *testing.T, cases func() []bindingShort, first func(q *questions, r bindingRouter)) {
	host := os.Getenv("ROS_HOSTURL") // askRouter changes it
	q := askRouter(t)
	q.t.Cleanup(q.leftovers)
	r, end := newBindingQuick(q, host, bindingSilent), time.Now().Add(bindingShortTime)
	if first != nil {
		first(q, r)
	}
	for _, c := range cases() {
		if time.Now().After(end) {
			q.note("== %s: no time left", c.name)
			continue
		}
		bindingAsk(r, c, 300*time.Millisecond, end, q.note)
	}
	q.note("%s", q.malfunctions())
}

var (
	reBindingFailure = regexp.MustCompile(`Error: |^\s*--- FAIL: |panic`)

	bindingFieldsA = []string{"server", "rate-limit", "ia-type", "duid", "prefix-pool", "address-lists"}
	bindingFieldsB = []string{"!parent-queue", "!queue-type", "!insert-queue-before", "!allow-dual-stack-queue", "dhcp-option", "comment"}
)

// One field at a time, and then a write at once. The first test also says what RouterOS changes next to the binding.
func TestAccBindingShortFieldsA(t *testing.T) {
	bindingAskAll(t, func() []bindingShort { return bindingClears(bindingFieldsA...) }, bindingAround)
}

func TestAccBindingShortFieldsB(t *testing.T) {
	bindingAskAll(t, func() []bindingShort { return bindingClears(bindingFieldsB...) }, nil)
}

// bindingAround reads what a binding can have around it, before and after the step "left out".
func bindingAround(q *questions, r bindingRouter) {
	needs, one, two, leftOut, _ := bindingParts()
	b := &bindingRun{r: r, ids: map[string]string{}}
	look := func(when string) {
		q.note("-- %s", when)
		for _, menu := range []string{bindingMenu, "/ipv6/dhcp-server", "/queue/simple", "/queue/tree", "/ipv6/firewall/address-list", "/ipv6/pool", "/ipv6/pool/used", "/ipv6/route"} {
			rows, problem := q.ask(menu)
			if len(rows) == 0 {
				q.note("   %s: nothing %s", menu, problem)
			}
			for _, row := range rows {
				var fields []string
				for _, k := range slices.Sorted(maps.Keys(row)) {
					if row[k] != "" {
						fields = append(fields, k+"="+row[k])
					}
				}
				q.note("   %s: %.700s", menu, strings.Join(fields, " "))
			}
		}
	}
	for _, step := range []struct {
		when string
		ops  []bindingOp
	}{{"all fields are set", slices.Concat(needs, one, two)}, {"after the step \"left out\"", leftOut}} {
		if !b.send(step.ops) {
			q.note("   hung %q, refused %q", b.hung, b.problem)
			break
		}
		look(step.when)
	}
	r.reset()
}

// bindingRemoves are the ways in which the binding and its servers go away.
func bindingRemoves() []bindingShort {
	needs, one, two, leftOut, removed := bindingParts()
	isBinding := func(o bindingOp) bool { return o.menu == bindingMenu }
	alone := func(batch string, ops []bindingOp) (res []bindingOp) {
		for _, o := range ops {
			if isBinding(o) {
				o.batch = batch
				res = append(res, o)
			}
		}
		return res
	}
	rest := slices.DeleteFunc(slices.Clone(removed), isBinding)
	bindingFirst := slices.Concat(alone("the binding first", removed), rest)
	// All else of the first batch, and then the binding.
	servers := slices.Clone(rest)
	i := slices.IndexFunc(servers, func(o bindingOp) bool { return o.batch != removed[0].batch })
	bindingLast := slices.Insert(servers, i, alone("the binding after the servers", removed)...)
	other := func(batch, name string, item MikrotikItem) []bindingOp {
		return []bindingOp{{name: name, batch: batch, verb: "add", menu: bindingMenu, ref: "full", item: item}}
	}
	all := slices.Concat(needs, one, two, leftOut)
	return []bindingShort{
		{name: "left out, all removed at once, as Terraform does", ops: slices.Concat(all, removed), atOnce: true},
		{name: "left out, the binding removed before the servers", ops: slices.Concat(all, bindingFirst), atOnce: true},
		{name: "left out, the binding removed after the servers", ops: slices.Concat(all, bindingLast), atOnce: true},
		{name: "nothing left out, the binding removed before its server, as Terraform does", ops: slices.Concat(needs, one, two, bindingFirst), atOnce: true},
		{name: "a new binding of all servers with an address, all removed at once", ops: slices.Concat(needs,
			other("created", "binding", MikrotikItem{"duid": "0x00030001020000000101", "iaid": "1", "address": "2001:db8:b::1/128"}), removed), atOnce: true},
		{name: "a new binding of all servers without an address, all removed at once", ops: slices.Concat(needs,
			other("created", "binding", MikrotikItem{"duid": "0x00030001020000000101", "iaid": "1"}), removed), atOnce: true},
	}
}

func TestAccBindingShortRemoves(t *testing.T) { bindingAskAll(t, bindingRemoves, nil) }

// The test of the resource as it is, and a write after a pause: how long is long enough?
func TestAccBindingShortPause(t *testing.T) {
	host := os.Getenv("ROS_HOSTURL") // askRouter changes it
	q := askRouter(t)
	q.t.Cleanup(q.leftovers)
	r, end := newBindingQuick(q, host, bindingSilent), time.Now().Add(bindingShortTime)
	for _, wait := range []time.Duration{0, 5 * time.Second, 15 * time.Second, 30 * time.Second} {
		most := bindingShortHangs
		if wait == 0 {
			most = 1 // 5 of 9 in the last run
		}
		rounds, inside, after, other := 0, 0, 0, ""
		for rounds < bindingShortRounds && inside+after < most && time.Now().Before(end) {
			rounds++
			hung, failed := q.bindingTestOnce(host, restHangTest+"/^REST$")
			switch {
			case hung != "":
				inside++
				q.note("     round %d hung in the test: %.200s", rounds, hung)
			case failed != "":
				other = failed
			default:
				time.Sleep(wait)
				b := &bindingRun{r: r, ids: map[string]string{}}
				if !b.send(bindingShows()) {
					after++
					q.note("     round %d hung after the pause: %.200s %s", rounds, b.hung, b.problem)
				}
				if b.hung == "" && b.problem == "" {
					continue
				}
			}
			r.reset()
		}
		q.note("== the full test, and then %s: %d rounds, %d hung in the test, %d at the next write", wait, rounds, inside, after)
		if other != "" {
			q.note("     the test also failed for another reason:\n%s", other)
		}
		r.reset()
	}
	q.note("%s", q.malfunctions())
}

// bindingTestOnce runs the test of the resource over REST in a process of its own, and stops it when a request hangs.
func (q *questions) bindingTestOnce(host, run string) (hung, failed string) {
	log := filepath.Join(q.t.TempDir(), "rest.log")
	ctx, cancel := context.WithTimeout(q.t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.v", "-test.count=1", "-test.timeout=2m", "-test.run="+run)
	cmd.WaitDelay = 3 * time.Second
	cmd.Env = append(os.Environ(), "ROS_HOSTURL="+host, "ROS_TEST_REST_LOG="+log)
	finished, watched := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(watched)
		for {
			select {
			case <-finished:
				return
			case <-time.After(200 * time.Millisecond):
			}
			b, _ := os.ReadFile(log)
			for line := range strings.Lines(string(b)) {
				if strings.Contains(line, restHangUnanswered) {
					hung = strings.TrimSpace(line)
					cancel()
					return
				}
			}
		}
	}()
	out, err := cmd.CombinedOutput()
	close(finished)
	<-watched
	switch {
	case hung != "":
	case bytes.Contains(out, []byte("action timed out")):
		hung = "RouterOS: action timed out"
	case err != nil:
		failed = restHangLines(string(out), reBindingFailure, 6)
	}
	return hung, failed
}

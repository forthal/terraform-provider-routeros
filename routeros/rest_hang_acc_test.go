package routeros

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// What hangs REST in TestAccIpv6DhcpServerBindingTest_basic (run 51845461897, 7.24.8 and 7.26rc4): the limit of
// sessions of the service, as each provider keeps its idle connections open, or something else. The tests fail on
// purpose, so that the log of the job has the answers. Not to be merged.

// restHangNeighbours are the tests that ran on the same router, in one process, in the run that hung.
var restHangNeighbours = []string{
	"TestAccUnsetCompletions", "TestAccHiddenSecretsFromRelease", "TestAccNewItems", "TestAccInterfaceBridgeNatTest_apart3",
	"TestAccInterfaceBridgeNatTest_apart6", "TestAccInterfaceBridgeNatTest_apart9", "TestAccInterfaceBridgeNatTest_apart11",
	"TestAccIpv6DhcpServerBindingTest_basic", "TestAccIpv6FirewallRawTest_apart3",
}

const restHangBinding = "TestAccIpv6DhcpServerBindingTest_basic"

var (
	restHangRounds = 40
	restHangTime   = 20 * time.Minute
)

func TestAccRestHangNeighbours(t *testing.T) { restHangLoop(t, restHangNeighbours) }

func TestAccRestHangAlone(t *testing.T) { restHangLoop(t, []string{restHangBinding}) }

func TestAccRestHangClosed(t *testing.T) {
	restHangLoop(t, restHangNeighbours, "ROS_TEST_CLOSE_IDLE=1")
}

// rows are the items of a menu, over the API.
func (q *questions) rows(menu string, words ...string) []map[string]string {
	reply, err := q.api.run(append([]string{menu + "/print"}, words...))
	if err != nil {
		return []map[string]string{{"error": err.Error()}}
	}
	res := []map[string]string{}
	for _, re := range reply.Re {
		res = append(res, re.Map)
	}
	return res
}

// sessions counts the connections to www-ssl that RouterOS lists, and its users by the way they came.
func (q *questions) sessions() (services int, users string) {
	for _, s := range q.rows("/ip/service") {
		if s["name"] == "www-ssl" && (s["remote"] != "" || s["connection"] == "true") {
			services++
		}
	}
	via := map[string]int{}
	for _, u := range q.rows("/user/active") {
		via[u["via"]]++
	}
	return services, strings.TrimPrefix(fmt.Sprint(via), "map")
}

func (q *questions) service() {
	for _, s := range q.rows("/ip/service") {
		if s["name"] == "www-ssl" && s["remote"] == "" && s["connection"] != "true" {
			q.note("  www-ssl: %v", s)
		}
	}
}

// restHangLoop runs the tests again and again, each round in one process, as the job did.
func restHangLoop(t *testing.T, tests []string, env ...string) {
	host := os.Getenv("ROS_HOSTURL") // askRouter changes it
	q := askRouter(t)
	q.service()
	began := time.Now()
	hangs, rounds, other := 0, 0, 0
	for rounds < restHangRounds && time.Since(began) < restHangTime && hangs < 3 {
		rounds++
		from := time.Now()
		most, users := 0, ""
		stop, watched := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(watched)
			for {
				select {
				case <-stop:
					return
				case <-time.After(500 * time.Millisecond):
				}
				if n, u := q.sessions(); n >= most {
					most, users = n, u
				}
			}
		}()
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.v", "-test.count=1", "-test.timeout=7m",
			"-test.run=^("+strings.Join(tests, "|")+")$")
		cmd.WaitDelay = 5 * time.Second
		cmd.Env = append(append(os.Environ(), "ROS_HOSTURL="+host), env...)
		b, _ := cmd.CombinedOutput()
		cancel()
		close(stop)
		<-watched
		out := string(b)
		hung := strings.Contains(out, "awaiting headers") || strings.Contains(out, "Session closed")
		green := regexp.MustCompile(`(?m)^--- PASS: ` + restHangBinding + ` `).MatchString(out)
		if rounds == 1 || hung || !green {
			q.note("  round %d: %s, hung: %v, the binding passed: %v, most sessions: %d, users %s", rounds, time.Since(from).Round(time.Second), hung, green, most, users)
		}
		if !hung && !green {
			if other++; other == 1 {
				q.note("%s", restHangLines(out, regexp.MustCompile(`Error|panic|FAIL: `+restHangBinding), 12))
			}
		}
		if hung {
			hangs++
			q.note("%s", restHangLines(out, regexp.MustCompile(`awaiting headers|Session closed|^\s*--- FAIL: `+restHangBinding), 14))
			for _, r := range q.rows("/system/resource") {
				q.note("  uptime %s, cpu-load %s, free-memory %s", r["uptime"], r["cpu-load"], r["free-memory"])
			}
			n, u := q.sessions()
			q.note("  now %d sessions, users %s", n, u)
			log := q.rows("/log")
			for _, l := range log[max(0, len(log)-12):] {
				q.note("  log: %s %s %s", l["time"], l["topics"], l["message"])
			}
		}
		if hung || !green {
			q.leftovers()
		}
	}
	q.note("-- %d rounds in %s: %d hung, %d failed for another reason", rounds, time.Since(began).Round(time.Second), hangs, other)
}

// leftovers removes what a round that failed has left: the next one uses the same names.
func (q *questions) leftovers() {
	for _, menu := range []string{
		"/ipv6/dhcp-server/binding", "/ipv6/dhcp-server", "/ipv6/dhcp-server/option", "/queue/simple", "/ipv6/pool", "/interface/bridge/nat",
		"/ipv6/firewall/raw", "/interface/list/member", "/interface/vlan", "/interface/bridge", "/interface/list", "/ppp/secret", "/interface/gre",
		"/interface/wifi/configuration", "/interface/wireguard", "/user", "/user/group",
	} {
		for _, item := range q.rows(menu) {
			for _, field := range []string{"name", "comment", "chain", "duid"} {
				if regexp.MustCompile(`^(lifecycle|t035|t075|0x000300010200000)`).MatchString(item[field]) {
					q.remove(menu, item[".id"])
					break
				}
			}
		}
	}
}

func restHangLines(out string, re *regexp.Regexp, most int) string {
	res := []string{}
	for line := range strings.Lines(out) {
		if line = strings.TrimSpace(line); re.MatchString(line) && !slices.Contains(res, "    "+line) && len(res) < most {
			res = append(res, "    "+line)
		}
	}
	return strings.Join(res, "\n")
}

// Idle connections, more and more of them, and one request next to them. Then the same with a higher limit.
func TestAccRestSessionLimit(t *testing.T) {
	q := askRouter(t)
	testSetTransportEnv(t, "REST")
	url := os.Getenv("ROS_HOSTURL") + "/rest/system/identity"
	get := func(c *http.Client) string {
		began := time.Now()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.SetBasicAuth(os.Getenv("ROS_USERNAME"), os.Getenv("ROS_PASSWORD"))
		res, err := c.Do(req)
		took := func() string { return time.Since(began).Round(10 * time.Millisecond).String() }
		if err != nil {
			return took() + " " + err.Error()
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != http.StatusOK {
			return fmt.Sprintf("%s %s %s %v", took(), res.Status, strings.TrimSpace(string(body)), err)
		}
		return took()
	}
	client := func(timeout time.Duration) *http.Client {
		return &http.Client{Timeout: timeout, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // a test router
	}
	var idle []*http.Client
	closeAll := func() {
		for _, c := range idle {
			c.CloseIdleConnections()
		}
		idle = nil
		time.Sleep(3 * time.Second)
	}
	defer closeAll()
	fill := func(counts ...int) {
		for _, n := range counts {
			for len(idle) < n {
				c := client(10 * time.Second)
				if answer := get(c); strings.Contains(answer, " ") {
					q.note("  connection %d: %s", len(idle)+1, answer)
					idle = append(idle, c)
					break
				}
				idle = append(idle, c)
			}
			one := client(75 * time.Second)
			answer := get(one)
			one.CloseIdleConnections()
			sessions, users := q.sessions()
			q.note("  %d idle connections: one more request took %s; RouterOS lists %d, users %s", len(idle), answer, sessions, users)
		}
	}
	q.service()
	q.note("-- idle connections")
	fill(1, 10, 18, 19, 20, 21, 30)
	q.note("-- how long RouterOS keeps an idle one")
	began := time.Now()
	for time.Since(began) < 90*time.Second {
		n, _ := q.sessions()
		if n == 0 {
			break
		}
		time.Sleep(5 * time.Second)
	}
	n, users := q.sessions()
	q.note("  after %s RouterOS lists %d, users %s", time.Since(began).Round(time.Second), n, users)
	closeAll()

	q.note("-- requests at the same time, each on a connection of its own")
	for _, n := range []int{10, 19, 20, 21, 30, 40} {
		var wait sync.WaitGroup
		var mu sync.Mutex
		slow, longest := map[string]int{}, time.Duration(0)
		for range n {
			wait.Go(func() {
				c, from := client(75*time.Second), time.Now()
				answer := get(c)
				c.CloseIdleConnections()
				mu.Lock()
				defer mu.Unlock()
				longest = max(longest, time.Since(from))
				if _, problem, bad := strings.Cut(answer, " "); bad {
					slow[problem]++
				}
			})
		}
		wait.Wait()
		q.note("  %d requests: the longest %s, problems %v", n, longest.Round(10*time.Millisecond), slow)
	}

	limit := ""
	for _, s := range q.rows("/ip/service") {
		if s["name"] == "www-ssl" && s["max-sessions"] != "" {
			limit = s["max-sessions"]
		}
	}
	if _, err := strconv.Atoi(limit); err != nil {
		q.note("-- no max-sessions to change: %q", limit)
		return
	}
	set := func(v string) {
		if _, err := q.api.run([]string{"/ip/service/set", "=numbers=www-ssl", "=max-sessions=" + v}); err != nil {
			q.note("  max-sessions=%s: %v", v, err)
		}
	}
	defer set(limit)
	q.note("-- idle connections with max-sessions=100")
	set("100")
	time.Sleep(2 * time.Second)
	fill(19, 21, 40)
}

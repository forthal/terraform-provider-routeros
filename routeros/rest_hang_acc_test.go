package routeros

import (
	"bytes"
	"context"
	"crypto/tls"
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

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// What hangs REST in TestAccIpv6DhcpServerBindingTest_basic (runs 51845461897 and 51854168134, all three releases): for
// 60 s no request gets an answer, and then those that are open get "Session closed". The tests fail on purpose, so that
// the log of the job has the answers. Not to be merged.

const (
	restHangTest = "^TestAccIpv6DhcpServerBindingTest_basic$"
	envRestHang  = "ROS_TEST_REST_HANG"
)

// The test as it is, again and again, each time in a process of its own.
func TestAccRestHangAlone(t *testing.T) {
	restHangAsk(t, []restHangCase{{name: "API and then REST", run: restHangTest}}, 30, 18*time.Minute, 3)
}

// The same without the part over the API that uses the same names just before.
func TestAccRestHangRestOnly(t *testing.T) {
	restHangAsk(t, []restHangCase{{name: "REST only", run: restHangTest + "/^REST$"}}, 30, 18*time.Minute, 3)
}

// The same with a new connection for each request.
func TestAccRestHangClosed(t *testing.T) {
	restHangAsk(t, []restHangCase{{name: "API and then REST, no connection used again", run: restHangTest, env: []string{"ROS_TEST_CLOSE_IDLE=1"}}}, 30, 18*time.Minute, 3)
}

// The configuration of the test, with less and less in it.
func TestAccRestHangParts(t *testing.T) {
	var cases []restHangCase
	for _, without := range []string{"", "queue", "option", "server", "pool", "queue option server pool bridge", "binding", "first", "changes"} {
		name := "everything"
		if without != "" {
			name = "without " + without
		}
		cases = append(cases, restHangCase{name: name, run: "^TestAccRestHangPart$", env: []string{envRestHang + "=" + cmpOr(without, "-")}})
	}
	restHangAsk(t, cases, 8, 30*time.Minute, 1)
}

func cmpOr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

type restHangCase struct {
	name, run string
	env       []string
}

// restHangAsk runs each case until it hung so many times, and says what the router does during a hang.
func restHangAsk(t *testing.T, cases []restHangCase, rounds int, limit time.Duration, hangs int) {
	host := os.Getenv("ROS_HOSTURL") // askRouter changes it
	q := askRouter(t)
	q.t.Cleanup(q.leftovers)
	end := time.Now().Add(limit)
	for i, c := range cases {
		// Each case gets its part of the time that is left.
		stop := time.Now().Add(time.Until(end) / time.Duration(len(cases)-i))
		began, done, hung, other := time.Now(), 0, 0, 0
		for done < rounds && hung < hangs && (done == 0 || time.Now().Before(stop)) {
			done++
			log := filepath.Join(t.TempDir(), "rest.log")
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.v", "-test.count=1", "-test.timeout=5m", "-test.run="+c.run)
			cmd.WaitDelay = 5 * time.Second
			cmd.Env = append(append(os.Environ(), "ROS_HOSTURL="+host, "ROS_TEST_REST_LOG="+log), c.env...)
			finished, watched := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(watched)
				for {
					select {
					case <-finished:
						return
					case <-time.After(300 * time.Millisecond):
					}
					if b, _ := os.ReadFile(log); bytes.Contains(b, []byte(restHangUnanswered)) {
						q.during(c.name, host)
						return
					}
				}
			}()
			out, err := cmd.CombinedOutput()
			cancel()
			close(finished)
			<-watched
			b, _ := os.ReadFile(log)
			switch requests := strings.Split(strings.TrimSpace(string(b)), "\n"); {
			case bytes.Contains(b, []byte(restHangUnanswered)):
				hung++
				q.note("  round %d of %q hung. The requests until then:\n%s", done, c.name, restHangRequests(requests))
				q.note("%s", restHangLines(string(out), regexp.MustCompile(`Error: |^\s*--- FAIL: `), 14))
				q.note("  after it, over the API: %s", q.count("/ipv6/dhcp-server/binding"))
			case err != nil:
				if other++; other == 1 {
					q.note("  round %d of %q failed for another reason:\n%s", done, c.name, restHangLines(string(out), regexp.MustCompile(`Error|panic|FAIL|step`), 12))
				}
			}
			if err != nil {
				q.leftovers()
			}
		}
		q.note("== %s: %d rounds in %s, %d hung, %d failed for another reason", c.name, done, time.Since(began).Round(time.Second), hung, other)
	}
}

// restHangRequests are the last requests before the first one without an answer, and all that is after it.
func restHangRequests(lines []string) string {
	first := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, restHangUnanswered) })
	from := max(0, first-70)
	res := lines[from:min(len(lines), first+40)]
	for i, l := range res {
		if len(l) > 420 {
			l = l[:420] + "…"
		}
		res[i] = "    " + l
	}
	return strings.Join(res, "\n")
}

func restHangLines(out string, re *regexp.Regexp, most int) string {
	res := []string{}
	for line := range strings.Lines(out) {
		if line = "    " + strings.TrimSpace(line); re.MatchString(line) && !slices.Contains(res, line) && len(res) < most {
			res = append(res, line)
		}
	}
	return strings.Join(res, "\n")
}

// ask reads a menu over a connection of its own, as the API may hang, too.
func (q *questions) ask(menu string) (rows []map[string]string, problem string) {
	type answer struct {
		rows []map[string]string
		err  error
	}
	began, got := time.Now(), make(chan answer, 1)
	go func() {
		c, closeClient, err := testRouterClient()
		if err != nil {
			got <- answer{nil, err}
			return
		}
		defer closeClient()
		reply, err := c.(*ApiClient).run([]string{menu + "/print"})
		if err != nil {
			got <- answer{nil, err}
			return
		}
		a := answer{}
		for _, re := range reply.Re {
			a.rows = append(a.rows, re.Map)
		}
		got <- a
	}()
	select {
	case a := <-got:
		if a.err != nil {
			problem = a.err.Error()
		}
		return a.rows, problem
	case <-time.After(6 * time.Second):
		return nil, fmt.Sprintf("no answer over the API after %s", time.Since(began).Round(time.Second))
	}
}

func (q *questions) count(menu string) string {
	rows, problem := q.ask(menu)
	return fmt.Sprintf("%s has %d items %s", menu, len(rows), problem)
}

// during says what the router does while REST does not answer: at once, and 20 s later.
func (q *questions) during(name, host string) {
	for i := range 2 {
		if i > 0 {
			time.Sleep(20 * time.Second)
		}
		menus := []string{
			"/system/resource", "/system/resource/cpu", "/ip/service", "/user/active", "/system/script/job", "/ipv6/dhcp-server/binding",
			"/ipv6/dhcp-server", "/ipv6/pool", "/interface/bridge", "/queue/simple", "/log",
		}
		res := make([]string, len(menus)+2)
		var wait sync.WaitGroup
		for i, menu := range menus {
			wait.Go(func() {
				rows, problem := q.ask(menu)
				if problem != "" {
					res[i] = fmt.Sprintf("    %s: %s", menu, problem)
				}
				if menu == "/log" {
					rows = rows[max(0, len(rows)-15):]
				}
				for _, row := range rows {
					if menu == "/ip/service" && !strings.HasPrefix(row["name"], "www") {
						continue
					}
					var words []string
					for _, k := range slices.Sorted(maps.Keys(row)) {
						if row[k] != "" && !strings.Contains(k, "password") {
							words = append(words, k+"="+row[k])
						}
					}
					res[i] += fmt.Sprintf("    %s: %.300s\n", menu, strings.Join(words, " "))
				}
				res[i] = strings.TrimSuffix(res[i], "\n")
			})
		}
		for i, path := range []string{"/system/identity", "/ipv6/dhcp-server/binding"} {
			wait.Go(func() {
				res[len(menus)+i] = "    a new REST client, " + path + ": " + restHangGet(host, path, 10*time.Second)
			})
		}
		wait.Wait()
		q.note("  %s: the router while %q hangs (%d):\n%s", time.Now().UTC().Format("15:04:05"), name, i+1, strings.Join(slices.DeleteFunc(res, func(s string) bool { return s == "" }), "\n"))
	}
}

func restHangRequest(host, method, path, body string, c *http.Client) (string, error) {
	req, err := http.NewRequest(method, "https://"+reHost.FindStringSubmatch(host)[1]+":"+cmpOr(os.Getenv("ROS_TEST_REST_PORT"), "443")+"/rest"+path, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(os.Getenv("ROS_USERNAME"), os.Getenv("ROS_PASSWORD"))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	return fmt.Sprintf("%d %.120s", res.StatusCode, b), err
}

func restHangClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // a test router
}

func restHangGet(host, path string, timeout time.Duration) string {
	c, began := restHangClient(timeout), time.Now()
	defer c.CloseIdleConnections()
	answer, err := restHangRequest(host, http.MethodGet, path, "", c)
	if err != nil {
		answer = err.Error()
	}
	return fmt.Sprintf("%s after %s", answer, time.Since(began).Round(10*time.Millisecond))
}

// leftovers removes what a round that failed has left: the next one uses the same names.
func (q *questions) leftovers() {
	time.Sleep(time.Second)
	for _, menu := range []string{
		"/ipv6/dhcp-server/binding", "/ipv6/dhcp-server", "/ipv6/dhcp-server/option", "/queue/simple", "/ipv6/pool", "/interface/bridge",
	} {
		rows, _ := q.ask(menu)
		for _, item := range rows {
			if strings.HasPrefix(item["name"], "lifecycle") || strings.HasPrefix(item["duid"], "0x000300010200000001") {
				q.remove(menu, item[".id"])
			}
		}
	}
}

// TestAccRestHangPart is one round of TestAccRestHangParts: over the API and then REST, a binding with what it needs
// only, created and removed, and then one with all fields, created and changed.
func TestAccRestHangPart(t *testing.T) {
	without := strings.Fields(os.Getenv(envRestHang))
	if len(without) == 0 {
		t.Skip("a part of TestAccRestHangParts")
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			has := func(part string) bool { return !slices.Contains(without, part) }
			run := func(bindings ...string) {
				var steps []resource.TestStep
				for _, binding := range bindings {
					steps = append(steps, resource.TestStep{Config: restHangConfig(has, binding)})
				}
				resource.Test(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: steps})
			}
			if has("first") {
				run("least")
			}
			if has("changes") {
				run("one", "two")
			}
		})
	}
}

func restHangConfig(has func(string) bool, binding string) string {
	config := "provider \"routeros\" {\n  insecure = true\n}\n"
	add := func(needs, hcl string) {
		for _, part := range strings.Fields(needs) {
			if !has(part) {
				return
			}
		}
		config += hcl + "\n"
	}
	for i, n := range []string{"a", "b"} {
		add("bridge", fmt.Sprintf("resource \"routeros_interface_bridge\" %q {\n  name = \"lifecycle-%s\"\n}", n, n))
		add("pool", fmt.Sprintf("resource \"routeros_ipv6_pool\" %q {\n  name = \"lifecycle-%s\"\n  prefix = \"2001:db8:%s::/48\"\n  prefix_length = %d\n}", n, n, n, []int{64, 128}[i]))
		pool := fmt.Sprintf("  %s = \"static-only\"\n", []string{"prefix_pool", "address_pool"}[i])
		if has("pool") {
			pool = fmt.Sprintf("  %s = routeros_ipv6_pool.%s.name\n", []string{"prefix_pool", "address_pool"}[i], n)
		}
		add("bridge server", fmt.Sprintf("resource \"routeros_ipv6_dhcp_server\" %q {\n  name = \"lifecycle-%s\"\n  interface = routeros_interface_bridge.%s.name\n%s}", n, n, n, pool))
		add("option", fmt.Sprintf("resource \"routeros_ipv6_dhcp_server_option\" %q {\n  name = \"lifecycle-%s\"\n  code = %d\n  value = \"0x0%s\"\n}", n, n, 65001+i, n))
		add("queue", fmt.Sprintf("resource \"routeros_queue_simple\" %q {\n  name = \"lifecycle-%s\"\n  target = [\"2001:db8:%s::/48\"]\n}", n, n, n))
	}
	if !has("binding") {
		return config
	}
	if binding == "least" {
		return config + "resource \"routeros_ipv6_dhcp_server_binding\" \"test\" {\n  duid = \"0x00030001020000000101\"\n  iaid = 1\n}\n"
	}
	second := binding == "two"
	pick := func(a, b string) string {
		if second {
			return b
		}
		return a
	}
	n := pick("a", "b")
	config += "resource \"routeros_ipv6_dhcp_server_binding\" \"test\" {\n" +
		"  duid = " + pick(`"0x00030001020000000101"`, `"0x00030001020000000102"`) + "\n" +
		"  iaid = " + pick("1", "4294967295") + "\n" +
		"  address = " + pick(`"2001:db8:a:1::/64"`, `"2001:db8:b::1/128"`) + "\n" +
		"  ia_type = " + pick(`"pd"`, `"na"`) + "\n" +
		"  address_lists = " + pick(`["lifecycle-a"]`, `["lifecycle-a", "lifecycle-b"]`) + "\n" +
		"  allow_dual_stack_queue = " + pick("true", "false") + "\n" +
		"  comment = " + pick(`"lifecycle"`, `"lifecycle changed"`) + "\n" +
		"  disabled = " + pick("true", "false") + "\n" +
		"  insert_queue_before = " + pick(`"bottom"`, `"first"`) + "\n" +
		"  life_time = " + pick(`"1d"`, `"2d"`) + "\n" +
		"  queue_type = " + pick(`"pcq-upload-default"`, `"pcq-download-default"`) + "\n" +
		"  rate_limit = " + pick(`"10M/20M"`, `"20M/40M"`) + "\n"
	if has("option") {
		config += "  dhcp_option = " + pick("[routeros_ipv6_dhcp_server_option.a.name]", "[routeros_ipv6_dhcp_server_option.a.name, routeros_ipv6_dhcp_server_option.b.name]") + "\n"
	}
	if has("queue") {
		config += "  parent_queue = routeros_queue_simple." + n + ".name\n"
	}
	if has("pool") {
		config += "  prefix_pool = routeros_ipv6_pool." + n + ".name\n"
	}
	if has("server") && has("bridge") {
		config += "  server = routeros_ipv6_dhcp_server." + n + ".name\n"
	}
	return config + "}\n"
}

// Does one request that takes long hold up the others, and how many idle connections does RouterOS take?
func TestAccRestHangSession(t *testing.T) {
	host := os.Getenv("ROS_HOSTURL")
	q := askRouter(t)
	rows, problem := q.ask("/ip/service")
	for _, s := range rows {
		if s["name"] == "www-ssl" {
			q.note("  %v", s)
		}
	}
	q.note("-- one request that takes 20 s, and others next to it %s", problem)
	slow := make(chan string, 1)
	go func() {
		began := time.Now()
		answer, err := restHangRequest(host, http.MethodPost, "/execute", `{"script":":delay 20s; :put done","as-string":"yes"}`, restHangClient(50*time.Second))
		slow <- fmt.Sprintf("%s %v after %s", answer, err, time.Since(began).Round(time.Millisecond))
	}()
	time.Sleep(2 * time.Second)
	q.note("  a new client: %s", restHangGet(host, "/system/identity", 30*time.Second))
	q.note("  another one, after it: %s", restHangGet(host, "/ipv6/dhcp-server/binding", 30*time.Second))
	q.note("  the slow one: %s", <-slow)

	q.note("-- a request that takes more than 60 s, and what the others get when it ends")
	go func() {
		began := time.Now()
		answer, err := restHangRequest(host, http.MethodPost, "/execute", `{"script":":delay 80s; :put done","as-string":"yes"}`, restHangClient(100*time.Second))
		slow <- fmt.Sprintf("%s %v after %s", answer, err, time.Since(began).Round(time.Millisecond))
	}()
	for _, wait := range []time.Duration{time.Second, 57 * time.Second, 500 * time.Millisecond, 500 * time.Millisecond, time.Second} {
		time.Sleep(wait)
		q.note("  %s a new client: %s", time.Now().UTC().Format("15:04:05.0"), restHangGet(host, "/system/identity", 30*time.Second))
	}
	q.note("  %s the slow one: %s", time.Now().UTC().Format("15:04:05.0"), <-slow)

	q.note("-- idle connections")
	var idle []*http.Client
	defer func() {
		for _, c := range idle {
			c.CloseIdleConnections()
		}
	}()
	for _, n := range []int{10, 19, 20, 21, 30, 50} {
		for len(idle) < n {
			c := restHangClient(15 * time.Second)
			idle = append(idle, c)
			if answer, err := restHangRequest(host, http.MethodGet, "/system/identity", "", c); err != nil || !strings.HasPrefix(answer, "200") {
				q.note("  connection %d: %s %v", len(idle), answer, err)
				break
			}
		}
		active, _ := q.ask("/user/active")
		q.note("  %d idle connections, %d users that RouterOS lists: one more request %s", len(idle), len(active), restHangGet(host, "/system/identity", 65*time.Second))
	}
}

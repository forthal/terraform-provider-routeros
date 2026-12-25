package routeros

import (
	"crypto/rand"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	safeModeList = "/ip/firewall/address-list"
	safeModeMark = "safe-mode-test" // the list and the comment of what these tests add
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
	for path, field := range map[string]string{safeModeList: "list", "/ip/firewall/filter": "comment"} {
		items, err := ReadItemsFiltered([]string{field + "=" + safeModeMark}, path, rest)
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
	// The command that asks has its session as its parent, a job has none.
	reply, err := s.do(c.timeout, "/system/script/job/print", "=.proplist=.id,parent", "?type=command")
	if err != nil {
		t.Fatal(err)
	}
	for _, re := range reply.Re {
		if re.Map["parent"] == "" {
			t.Errorf("a job is left: %v", re.Map)
		}
	}
}

// A rule that cuts off the provider is undone, together with what was written at the same time, and none of it is in
// the state. The same configuration without the mistake then works.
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
			resource.Test(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:      config(more, `"8728", "8729"`),
						ExpectError: regexp.MustCompile(`(?s)Safe\s+Mode:.*the\s+router\s+undid\s+it.*5\s+changes\s+shared\s+the\s+check`),
					},
					{
						PreConfig: func() {
							rules, err := ReadItemsFiltered([]string{"comment=" + safeModeMark}, "/ip/firewall/filter", rest)
							if n := safeModeCount(t, rest); err != nil || n != 0 || len(*rules) != 0 {
								t.Errorf("on the router after the undo: %d entries, rules %v, %v", n, rules, err)
							}
						},
						Config: config(more, `"1"`),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction("routeros_ip_firewall_filter.test", plancheck.ResourceActionCreate),
							plancheck.ExpectResourceAction("routeros_ip_firewall_addr_list.test[0]", plancheck.ResourceActionCreate),
						}},
						Check: func(*terraform.State) error {
							if n := safeModeCount(t, rest); n != 4 {
								return fmt.Errorf("%d entries on the router, want 4", n)
							}
							checkSafeModeFree(t, safe())
							return nil
						},
					},
				},
			})
		})
	}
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
			waitSafeMode(t, rest, 0, 5*time.Second)
		})
	}

	t.Run("ended by the same user", func(t *testing.T) {
		time.AfterFunc(700*time.Millisecond, func() {
			if _, err := c.run([]string{"/safe-mode/release"}); err != nil {
				t.Error(err)
			}
		})
		_, err := CreateItem(t.Context(), safeModeEntry(3), safeModeList, c)
		wantSafeModeError(t, err, "somebody else ended")
	})
	checkSafeModeFree(t, c)
}

// The changes of a provider that is killed are undone, and its job does not touch the Safe Mode of the next one.
func TestAccSafeModeKilled(t *testing.T) {
	rest, safe := testSafeModeRouter(t)
	c := safe()
	c.times.timeout = 4 * time.Second
	killed, err := c.open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateItem(t.Context(), safeModeEntry(1), safeModeList, killed); err != nil {
		t.Fatal(err)
	}
	_ = killed.Close()
	waitSafeMode(t, rest, 0, 3*time.Second)

	next, err := c.take()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = next.Close() }()
	if _, err := CreateItem(t.Context(), safeModeEntry(2), safeModeList, next); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(killed.deadline.Add(2 * time.Second)))
	if state, err := next.state(c.timeout); err != nil || !state.current || safeModeCount(t, rest) != 1 {
		t.Errorf("the Safe Mode of the next run: %+v %v, %d entries", state, err, safeModeCount(t, rest))
	}

	// The job does undo while the session is there.
	_ = next.Close()
	waitSafeMode(t, rest, 0, 3*time.Second)
	if next, err = c.open(); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateItem(t.Context(), safeModeEntry(3), safeModeList, next); err != nil {
		t.Fatal(err)
	}
	waitSafeMode(t, rest, 1, time.Second)
	waitSafeMode(t, rest, 0, 7*time.Second)
}

// What the provider relies on, and what ADR-0006 measured on one release only.
func TestAccSafeModeOfRouterOS(t *testing.T) {
	rest, safe := testSafeModeRouter(t)
	c := safe()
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
		c.removeJob(s, s.job)
	})

	// The check would pass too early if a rule took longer to work.
	t.Run("delay of a rule", func(t *testing.T) {
		var slowest time.Duration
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
					slowest = max(slowest, try.Sub(start))
					break
				}
				_ = fresh.Close()
				if time.Since(start) > 5*time.Second {
					t.Fatal("the rule does not work after 5 seconds")
				}
			}
			unroll(t, s)
			_ = s.Close()
		}
		t.Logf("a rule works up to %v after the answer", slowest)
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

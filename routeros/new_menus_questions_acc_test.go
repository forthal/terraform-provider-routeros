package routeros

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Questions about the new menus that only RouterOS can answer. The tests fail on
// purpose, so that the log of the job has the answers. Not to be merged.

// questions talks to the router over the API and keeps what it answers.
type questions struct {
	t      *testing.T
	api    *ApiClient
	mu     sync.Mutex
	start  time.Time
	report []string
}

func askRouter(t *testing.T) *questions {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	q := &questions{t: t, api: c.(*ApiClient), start: time.Now()}
	t.Cleanup(func() { t.Errorf("not a failure, but the answers of RouterOS:\n%s", strings.Join(q.report, "\n")) })
	return q
}

func (q *questions) note(format string, args ...any) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.report = append(q.report, fmt.Sprintf(format, args...))
}

func words(item MikrotikItem) (res []string) {
	for _, k := range slices.Sorted(maps.Keys(item)) {
		if strings.HasPrefix(k, "!") {
			res = append(res, "="+k+"=")
		} else {
			res = append(res, "="+k+"="+item[k])
		}
	}
	return res
}

// add creates an item, and has it removed after the test.
func (q *questions) add(menu string, item MikrotikItem) string {
	reply, err := q.api.run(append([]string{menu + "/add"}, words(item)...))
	if err != nil {
		q.note("%s add %v: %v", menu, item, err)
		return ""
	}
	id := reply.Done.Map["ret"]
	q.t.Cleanup(func() { q.remove(menu, id) })
	return id
}

func (q *questions) remove(menu, id string) {
	if id != "" {
		_, _ = q.api.run([]string{menu + "/remove", "=.id=" + id})
	}
}

// show notes the fields of an item, "-" for one that the reply lacks.
func (q *questions) show(what, menu, id string, fields ...string) {
	reply, err := q.api.run([]string{menu + "/print", "?.id=" + id})
	if err != nil || len(reply.Re) != 1 {
		q.note("  %s: %v, %v", what, reply, err)
		return
	}
	var res []string
	for _, f := range fields {
		v, ok := reply.Re[0].Map[f]
		if !ok {
			v = "-"
		}
		res = append(res, f+"="+v)
	}
	q.note("  %s: %s", what, strings.Join(res, " "))
}

func (q *questions) set(menu, id string, item MikrotikItem, fields ...string) {
	what := strings.Join(words(item), " ")
	if _, err := q.api.run(append([]string{menu + "/set", "=.id=" + id}, words(item)...)); err != nil {
		q.note("  set %s: %v", what, err)
	}
	q.show("after "+what, menu, id, fields...)
}

func TestAccNewMenusAnswers(t *testing.T) {
	q := askRouter(t)
	const nat, binding = "/interface/bridge/nat", "/ipv6/dhcp-server/binding"

	q.note("-- single addresses without a mask")
	for _, menu := range []string{nat, "/interface/bridge/filter"} {
		for _, not := range []string{"", "!"} {
			for _, item := range []MikrotikItem{
				{"mac-protocol": "ip", "src-address": not + "192.0.2.1", "dst-address": not + "192.0.2.2"},
				{"mac-protocol": "arp", "arp-src-address": not + "192.0.2.1", "arp-dst-address": not + "192.0.2.2"},
				{"mac-protocol": "ipv6", "src-address6": not + "2001:db8::1", "dst-address6": not + "2001:DB8:0::2"},
				{"mac-protocol": "ipv6", "src-address6": not + "2001:db8::1/128", "dst-address6": not + "2001:db8::/32"},
				{"mac-protocol": "ip", "src-address": not + "192.0.2.77/24", "dst-address": not + "192.0.2.0/255.255.255.0"},
			} {
				fields := slices.Sorted(maps.Keys(item))
				item = maps.Clone(item)
				item["chain"], item["action"] = "t068", "accept"
				if id := q.add(menu, item); id != "" {
					q.show(menu+" "+strings.Join(words(item), " "), menu, id, fields...)
				}
			}
		}
	}

	q.note("-- the argument of an action of bridge nat, and another action")
	for _, a := range []struct{ chain, action, field, value, protocol string }{
		{"srcnat", "src-nat", "to-src-mac-address", "02:00:00:00:00:01", "ip"},
		{"dstnat", "dst-nat", "to-dst-mac-address", "02:00:00:00:00:01", "ip"},
		{"dstnat", "arp-reply", "to-arp-reply-mac-address", "02:00:00:00:00:01", "arp"},
		{"srcnat", "set-priority", "new-priority", "3", "ip"},
		{"srcnat", "mark-packet", "new-packet-mark", "t068", "ip"},
		{"srcnat", "jump", "jump-target", "t068", "ip"},
	} {
		without := MikrotikItem{"chain": a.chain, "action": a.action, "mac-protocol": a.protocol, "disabled": "yes"}
		if id := q.add(nat, without); id != "" {
			q.show("add without "+a.field, nat, id, "action", a.field, "passthrough")
		}
		with := maps.Clone(without)
		with[a.field] = a.value
		id := q.add(nat, with)
		if id == "" {
			continue
		}
		q.show(a.action, nat, id, a.field, "passthrough")
		q.set(nat, id, MikrotikItem{a.field: ""}, a.field)
		q.set(nat, id, MikrotikItem{"!" + a.field: ""}, a.field)
		q.set(nat, id, MikrotikItem{a.field: "00:00:00:00:00:00"}, a.field)
		q.set(nat, id, MikrotikItem{a.field: a.value}, a.field)
		q.set(nat, id, MikrotikItem{"action": "accept", a.field: ""}, "action", a.field)
		q.set(nat, id, MikrotikItem{"action": "accept", "!" + a.field: ""}, "action", a.field)
		q.set(nat, id, MikrotikItem{"action": "accept"}, "action", a.field)
		q.set(nat, id, MikrotikItem{"action": a.action}, "action", a.field)
	}
	for _, menu := range []string{nat, "/interface/bridge/filter"} {
		chain := map[string]string{nat: "srcnat"}[menu]
		if chain == "" {
			chain = "forward"
		}
		for action, item := range map[string]MikrotikItem{"mark-packet": {"new-packet-mark": "t068"}, "set-priority": {"new-priority": "3"}} {
			item["chain"], item["action"], item["disabled"], item["passthrough"] = chain, action, "yes", "no"
			if id := q.add(menu, item); id != "" {
				q.show(menu+" "+action+" passthrough=no", menu, id, "passthrough")
				q.set(menu, id, MikrotikItem{"!passthrough": ""}, "passthrough")
				q.set(menu, id, MikrotikItem{"passthrough": "yes"}, "passthrough")
			}
		}
	}

	q.note("-- a binding of the DHCPv6 server")
	q.add("/ipv6/pool", MikrotikItem{"name": "t068", "prefix": "2001:db8:a::/48", "prefix-length": "64"})
	number := 1
	bind := func(item MikrotikItem) string {
		item = maps.Clone(item)
		item["iaid"], item["disabled"] = fmt.Sprint(number), "yes"
		if item["duid"] == "" {
			item["duid"] = "0x00030001020000000101"
		}
		number++
		id := q.add(binding, item)
		if id != "" {
			q.show("add "+strings.Join(words(item), " "), binding, id, "duid", "address", "prefix-pool", "ia-type")
		}
		return id
	}
	for _, duid := range []string{"0x0003000102000000abcd", "0x0003000102000000ABCD", "0003000102000000ABCD", "0X0003000102000000ABCD"} {
		bind(MikrotikItem{"duid": duid})
	}
	for _, item := range []MikrotikItem{
		{"address": "2001:db8:a::1", "ia-type": "na"}, {"address": "2001:DB8:A:0::1/128", "ia-type": "na"},
		{"address": "2001:db8:a:1::/64", "ia-type": "pd"}, {"address": "2001:db8:a:1::1", "ia-type": "pd"},
		{"ia-type": "na"}, {"ia-type": "pd"}, {"ia-type": "na", "prefix-pool": "t068"}, {"ia-type": "pd", "prefix-pool": "t068"},
		{"address": "2001:db8:a:1::/64", "prefix-pool": "t068"},
	} {
		id := bind(item)
		if id == "" {
			continue
		}
		fields := []string{"address", "prefix-pool", "ia-type"}
		for _, change := range []MikrotikItem{
			{"address": "", "prefix-pool": "t068"}, {"address": "::/0", "prefix-pool": "t068"}, {"address": "::/128", "prefix-pool": "t068"},
			{"address": "::/0"}, {"address": "::/128"}, {"!address": ""}, {"ia-type": "na", "address": "::/128"}, {"ia-type": "pd", "address": "::/0"},
		} {
			q.set(binding, id, change, fields...)
		}
		q.remove(binding, id)
	}

	q.note("-- what a new item has")
	bridge := q.add("/interface/bridge", MikrotikItem{"name": "t068-alert"})
	if bridge != "" {
		if id := q.add("/ip/dhcp-server/alert", MikrotikItem{"interface": "t068-alert"}); id != "" {
			q.show("alert without disabled", "/ip/dhcp-server/alert", id, "disabled")
			q.set("/ip/dhcp-server/alert", id, MikrotikItem{"disabled": "no"}, "disabled")
			q.set("/ip/dhcp-server/alert", id, MikrotikItem{"disabled": "yes"}, "disabled")
		}
	}
	if id := q.add("/system/ntp/client/servers", MikrotikItem{"address": "192.0.2.1"}); id != "" {
		q.show("NTP server", "/system/ntp/client/servers", id, "min-poll", "max-poll", "iburst", "disabled")
		for _, change := range []MikrotikItem{{"min-poll": "10"}, {"min-poll": "11"}, {"min-poll": "12", "max-poll": "12"}, {"min-poll": "3"}} {
			q.set("/system/ntp/client/servers", id, change, "min-poll", "max-poll")
		}
	}
	// The comment of a key is written, and no reply had it.
	if id := q.add("/system/ntp/key", MikrotikItem{"key-id": "168", "key-val": "t068", "comment": "t068 comment"}); id != "" {
		q.show("NTP number", "/system/ntp/key", id, "comment", "disabled")
		for _, command := range [][]string{
			{"/system/ntp/key/print", "=.proplist=.id,comment"},
			{"/system/ntp/key/print", "?comment=t068 comment", "=.proplist=.id"},
			{"/system/ntp/key/print", "=detail=", "=.proplist=.id,comment"},
			{"/execute", "=script=/system ntp key export", "=as-string="},
			{"/execute", "=script=:put [/system ntp key get [find key-id=168] comment]", "=as-string="},
		} {
			reply, err := q.api.run(command)
			if err != nil {
				q.note("  %v: %v", command[1:], err)
				continue
			}
			for _, re := range reply.Re {
				q.note("  %v: %v", command[1:], re.Map)
			}
			q.note("  %v: done %v", command[1:], reply.Done.Map)
		}
	}
}

// TestAccBindingOverREST finds out what makes REST hang: on 7.24.8 and 7.26rc4 every
// request after or next to a write of a binding took 60 seconds, and over the API none.
func TestAccBindingOverREST(t *testing.T) {
	q := askRouter(t)
	testSetTransportEnv(t, "REST")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	rest := c.(*RestClient)
	rest.Client = &http.Client{Transport: rest.Client.Transport, Timeout: 15 * time.Second}

	const binding = "/ipv6/dhcp-server/binding"
	deadline := time.Now().Add(20 * time.Minute)
	stamp := func() string { return time.Since(q.start).Round(10 * time.Millisecond).String() }
	// request returns whether REST answered in time, also with a refusal.
	request := func(method crudMethod, menu string, item MikrotikItem) (id string, answered bool) {
		began, at := time.Now(), stamp()
		path := menu
		if id := item[".id"]; id != "" && (method == crudUpdate || method == crudDelete) {
			path += "/" + id
			item = maps.Clone(item)
			delete(item, ".id")
			if len(item) == 0 {
				item = nil
			}
		}
		var res []MikrotikItem
		err := rest.SendRequest(method, &URL{Path: path}, item, &res)
		took := time.Since(began)
		if err != nil || took > 3*time.Second {
			q.note("  %s %s %s: %s, %v", at, restMethodName[method], menu, took.Round(time.Millisecond), err)
		}
		if err == nil && len(res) == 1 {
			id = res[0][".id"]
		}
		return id, err == nil || !sessionEnded(err)
	}
	// stuck looks at the router while REST does not answer, and waits until it does.
	stuck := func() {
		began := time.Now()
		reply, err := q.api.run([]string{binding + "/print", "=count-only="})
		q.note("  %s the API: %v bindings, %v, after %s", stamp(), reply, err, time.Since(began).Round(time.Millisecond))
		for time.Since(began) < 3*time.Minute {
			first := time.Now()
			if _, ok := request(crudRead, "/system/identity", nil); ok {
				q.note("  %s REST is back, after %s (this request: %s)", stamp(), time.Since(began).Round(time.Second), time.Since(first).Round(time.Millisecond))
				return
			}
		}
		q.note("  %s REST is not back after 3 minutes", stamp())
	}
	clean := func(menus ...string) {
		for _, menu := range menus {
			reply, err := q.api.run([]string{menu + "/print", "=.proplist=.id,name,duid"})
			if err != nil {
				continue
			}
			for _, re := range reply.Re {
				if strings.HasPrefix(re.Map["name"], "t068") || strings.HasPrefix(strings.ToLower(re.Map["duid"]), "0x0003000102000000") {
					q.remove(menu, re.Map[".id"])
				}
			}
		}
	}
	objects := []string{binding, "/ipv6/dhcp-server", "/ipv6/dhcp-server/option", "/queue/simple", "/ipv6/pool", "/interface/bridge"}
	t.Cleanup(func() { clean(objects...) })

	// try runs a case until REST hangs, times at most.
	hung := map[string]bool{}
	try := func(name string, times int, run func() bool) {
		if time.Now().After(deadline) {
			q.note("-- %s: no time left", name)
			return
		}
		q.note("-- %s", name)
		for i := range times {
			if !run() {
				q.note("  hung in round %d of %d", i+1, times)
				hung[name] = true
				stuck()
				return
			}
		}
		q.note("  %d rounds without a hang", times)
	}
	minimal := MikrotikItem{"duid": "0x00030001020000000101", "iaid": "1"}
	addAndRemove := func(menu string, item MikrotikItem) bool {
		id, ok := request(crudCreate, menu, item)
		if ok && id != "" {
			_, ok = request(crudDelete, menu, MikrotikItem{".id": id})
		}
		return ok
	}
	needs := func(letter string) map[string]MikrotikItem {
		n := map[string]string{"a": "1", "b": "2"}[letter]
		return map[string]MikrotikItem{
			"/interface/bridge":        {"name": "t068-bridge-" + letter},
			"/ipv6/pool":               {"name": "t068-pool-" + letter, "prefix": "2001:db8:" + letter + "::/48", "prefix-length": "64"},
			"/ipv6/dhcp-server/option": {"name": "t068-option-" + letter, "code": "6500" + n, "value": "0x0" + letter},
			"/queue/simple":            {"name": "t068-queue-" + letter, "target": "2001:db8:" + letter + "::/48"},
		}
	}
	// together sends the requests at the same time, as Terraform does.
	together := func(withBinding bool) func() bool {
		return func() bool {
			var wait sync.WaitGroup
			var mu sync.Mutex
			all := true
			send := func(menu string, item MikrotikItem) {
				wait.Go(func() {
					if _, ok := request(crudCreate, menu, item); !ok {
						mu.Lock()
						all = false
						mu.Unlock()
					}
				})
			}
			for _, letter := range []string{"a", "b"} {
				for menu, item := range needs(letter) {
					send(menu, item)
				}
			}
			if withBinding {
				send(binding, minimal)
			}
			wait.Wait()
			if all {
				clean(objects...)
			}
			return all
		}
	}

	try("a binding alone, added and removed", 20, func() bool { return addAndRemove(binding, minimal) })
	try("bridges, pools, options and queues at the same time, no binding", 10, together(false))
	clean(objects...)
	try("the same with a binding", 10, together(true))
	clean(objects...)

	// Now one change of an existing binding, with all that it can name.
	for _, letter := range []string{"a", "b"} {
		for _, menu := range []string{"/interface/bridge", "/ipv6/pool", "/ipv6/dhcp-server/option", "/queue/simple"} {
			q.add(menu, needs(letter)[menu])
		}
		q.add("/ipv6/dhcp-server", MikrotikItem{"name": "t068-server-" + letter, "interface": "t068-bridge-" + letter, "prefix-pool": "t068-pool-" + letter})
	}
	full := MikrotikItem{
		"address": "2001:db8:a:1::/64", "address-lists": "lifecycle-a", "allow-dual-stack-queue": "yes", "comment": "t068",
		"dhcp-option": "t068-option-a", "disabled": "yes", "ia-type": "pd", "insert-queue-before": "bottom", "life-time": "1d",
		"parent-queue": "t068-queue-a", "prefix-pool": "t068-pool-a", "queue-type": "pcq-upload-default", "rate-limit": "10M/20M",
		"server": "t068-server-a",
	}
	second := MikrotikItem{
		"address": "2001:db8:b::1/128", "address-lists": "lifecycle-a,lifecycle-b", "allow-dual-stack-queue": "no", "comment": "t068 changed",
		"dhcp-option": "t068-option-a,t068-option-b", "disabled": "no", "ia-type": "na", "insert-queue-before": "first", "life-time": "2d",
		"parent-queue": "t068-queue-b", "prefix-pool": "t068-pool-b", "queue-type": "pcq-download-default", "rate-limit": "20M/40M",
		"server": "t068-server-b",
	}
	// change adds a binding over the API, and changes it over REST, field by field or at once.
	change := func(updates ...MikrotikItem) func() bool {
		return func() bool {
			reply, err := q.api.run(append([]string{binding + "/add"}, words(minimal)...))
			if err != nil {
				q.note("  add: %v", err)
				return true
			}
			id := reply.Done.Map["ret"]
			defer q.remove(binding, id)
			for _, update := range updates {
				update = maps.Clone(update)
				update[".id"] = id
				if _, ok := request(crudUpdate, binding, update); !ok {
					return false
				}
				if _, ok := request(crudRead, binding, nil); !ok {
					return false
				}
			}
			return true
		}
	}
	try("all fields at once", 10, change(full))
	try("all fields at once, and then their second values", 10, change(full, second))
	groups := map[string][]string{
		"the queue":   {"allow-dual-stack-queue", "insert-queue-before", "parent-queue", "queue-type", "rate-limit"},
		"dhcp-option": {"dhcp-option"},
		"the address": {"address", "ia-type", "prefix-pool"},
		"server":      {"server"},
		"disabled=no": {"disabled"},
	}
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		f, s := maps.Clone(full), maps.Clone(second)
		only1, only2 := MikrotikItem{}, MikrotikItem{}
		for _, field := range groups[name] {
			only1[field], only2[field] = full[field], second[field]
			delete(f, field)
			delete(s, field)
		}
		try("only "+name, 10, change(only1, only2))
		try("all fields without "+name, 10, change(f, s))
	}
	if len(hung) == 0 {
		q.note("-- nothing hung")
	}
}

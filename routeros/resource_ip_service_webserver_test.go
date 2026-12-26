package routeros

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	sdk "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// What is left of index = no when the same write turns WebFig or the graphs on: nothing, on 7.24.8, 7.25.3 and 7.26rc4.
// index = no in a later write stays, and the page stays on when WebFig goes off. The provider sends all of its attributes
// in one write, in any order over the API, so each write is done some times. The parts of the REST API are never written.
func TestAccIpServiceWebserverIndex(t *testing.T) {
	testRequireCHR(t, "it turns parts of the web server on and off")
	testWithClients(t, func(t *testing.T, _ Client) {
		for _, over := range []string{"plain", "secure"} {
			index, webfig, graphs := "index-"+over, "webfig-"+over, "graphs-"+over
			testRestoreItem(t, webserverPath, nil, webfig, graphs, index) // index last: the others turn it on
			// after writes the items one after the other, and tells what there is of index then.
			after := func(items ...MikrotikItem) string {
				t.Helper()
				seen := map[string]bool{}
				for range 10 {
					for _, item := range items {
						if err := testSet(webserverPath, maps.Clone(item)); err != nil {
							return "refused: " + clearError(err)
						}
					}
					now, err := testReadItem(webserverPath, nil)
					if err != nil {
						t.Fatal(err)
					}
					seen[now[index]] = true
				}
				return strings.Join(slices.Sorted(maps.Keys(seen)), " or ")
			}
			off, on := MikrotikItem{index: "no", webfig: "no", graphs: "no"}, MikrotikItem{index: "yes", webfig: "yes", graphs: "yes"}
			var answers []string
			for _, tt := range []struct {
				name  string
				items []MikrotikItem
			}{
				{"all off, then index=no webfig=yes", []MikrotikItem{off, {index: "no", webfig: "yes"}}},
				{"all off, then index=no graphs=yes", []MikrotikItem{off, {index: "no", graphs: "yes"}}},
				{"all off, then index=no webfig=yes graphs=no", []MikrotikItem{off, {index: "no", webfig: "yes", graphs: "no"}}},
				{"all on, then index=no webfig=yes", []MikrotikItem{on, {index: "no", webfig: "yes"}}},
				{"index=no webfig=yes, and then index=no", []MikrotikItem{off, {index: "no", webfig: "yes"}, {index: "no"}}},
				{"index=no webfig=yes, and then webfig=no", []MikrotikItem{off, {index: "no", webfig: "yes"}, {webfig: "no"}}},
			} {
				answers = append(answers, tt.name+": index="+after(tt.items...))
			}
			t.Run(over, func(t *testing.T) { testAnswer(t, "%s", strings.Join(answers, "; ")) })
		}
	})
}

// The start page with WebFig or the graphs on: a plan that turns it off is refused, one that is off only on the router
// stays off, and the page stays on when they go off, until the configuration turns it off.
func TestAccIpServiceWebserverIndexStays(t *testing.T) {
	testRequireCHR(t, "it turns parts of the web server on and off")
	refused := regexp.MustCompile(`has\s+no\s+effect\s+while\s+WebFig`)
	testWithClients(t, func(t *testing.T, _ Client) {
		for _, over := range []string{"plain", "secure"} {
			for _, by := range []string{"webfig", "graphs"} {
				t.Run(over+" "+by, func(t *testing.T) {
					testRestoreItem(t, webserverPath, nil, "webfig-"+over, "graphs-"+over, "index-"+over)
					set := func(index, others string) func() {
						return func() {
							for _, item := range []MikrotikItem{{"webfig-" + over: others, "graphs-" + over: others}, {"index-" + over: index}} {
								if err := testSet(webserverPath, item); err != nil {
									t.Fatal(err)
								}
							}
						}
					}
					config := func(args ...string) string {
						return providerConfig + fmt.Sprintf("resource \"routeros_ip_service_webserver\" \"test\" {\n  %s\n}\n",
							strings.ReplaceAll(strings.Join(args, "\n  "), "*", over))
					}
					onRouter := func(index, part bool) resource.TestCheckFunc {
						return func(*terraform.State) error {
							item, err := testReadItem(webserverPath, nil)
							if err == nil && (BoolFromMikrotikJSON(item["index-"+over]) != index || BoolFromMikrotikJSON(item[by+"-"+over]) != part) {
								err = fmt.Errorf("index-%s=%s and %s-%[1]s=%[4]s, want %[5]v and %[6]v", over, item["index-"+over], by, item[by+"-"+over], index, part)
							}
							return err
						}
					}
					run := func(name string, steps ...resource.TestStep) {
						t.Run(name, func(t *testing.T) {
							resource.Test(t, resource.TestCase{
								PreCheck:                 func() { testAccPreCheck(t) },
								ProtoV5ProviderFactories: testAccProviderFactories,
								Steps:                    steps,
							})
						})
					}
					const off = "index_* = false"
					run("refused",
						resource.TestStep{PreConfig: set("yes", "no"), Config: config(off, by+"_* = true"), ExpectError: refused},
						resource.TestStep{PreConfig: set("yes", "yes"), Config: config(off), ExpectError: refused},
						resource.TestStep{PreConfig: set("yes", "no"), Config: config(off, by+"_* = false"), Check: onRouter(false, false)},
						resource.TestStep{Config: config(off, by+"_* = true"), ExpectError: refused},
						resource.TestStep{Config: config(off, by+"_* = false"), Check: onRouter(false, false)})
					run("only on the router",
						resource.TestStep{PreConfig: set("no", "no"), Config: config(by + "_* = true"), Check: onRouter(false, true)},
						resource.TestStep{Config: config(by + "_* = false"), Check: onRouter(false, false)},
						resource.TestStep{Config: config(by + "_* = true"), Check: onRouter(false, true)})
					run("on, and left on",
						resource.TestStep{PreConfig: set("yes", "no"), Config: config(by + "_* = true"), Check: onRouter(true, true)},
						resource.TestStep{Config: config(by + "_* = false"), Check: onRouter(true, false)},
						resource.TestStep{Config: config(by+"_* = false", off), Check: onRouter(false, false)})
				})
			}
		}
	})
}

// What the description says of a line that is removed: the plan shows it, the part is on again, and the others stay.
func TestRemovedWebserverParts(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpServiceWebserver})
	have := f.menus["/ip/service/webserver"][0]
	parts := func(want string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if got := have["webfig-plain"] + " " + have["graphs-plain"] + " " + have["index-plain"]; got != want {
			t.Errorf("webfig-plain, graphs-plain and index-plain are %s, want %s", got, want)
		}
	}
	have.set(MikrotikItem{"webfig-plain": "yes", "graphs-plain": "yes", "index-plain": "yes"})
	web := func(off ...string) string {
		return fmt.Sprintf("resource \"routeros_ip_service_webserver\" \"test\" {\n  %s = false\n}\n", strings.Join(off, " = false\n  "))
	}
	tf := testTerraform{t, t.TempDir()}
	const apply = "apply -auto-approve"
	tf.contains(tf.run(NewProviderServer, web("webfig_plain", "graphs_plain"), apply), "1 added")
	parts("no no yes")
	tf.contains(tf.run(NewProviderServer, web("graphs_plain"), apply), "webfig_plain = false -> null", "!graphs_plain = false ->", "1 changed")
	parts("yes no yes")
	tf.contains(tf.run(NewProviderServer, web("graphs_plain"), "plan"), "No changes")
	tf.contains(tf.run(NewProviderServer, web("graphs_plain"), "destroy -auto-approve"), "1 destroyed")
	parts("yes no yes")
}

// The start page that somebody turned off by hand stays off when WebFig comes on, and one that is on stays on.
func TestWebserverIndexStays(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpServiceWebserver})
	have := f.menus[webserverPath][0]
	tf := testTerraform{t, t.TempDir()}
	for _, index := range []string{"no", "yes"} {
		for _, by := range []string{"webfig_plain", "graphs_plain", "webfig_secure", "graphs_secure"} {
			field := "index-" + strings.Split(by, "_")[1]
			for _, on := range []string{"false", "true"} {
				if on == "false" {
					f.mu.Lock()
					have.set(MikrotikItem{field: index, SnakeToKebab(by): "yes"})
					f.mu.Unlock()
				}
				config := fmt.Sprintf("resource \"routeros_ip_service_webserver\" \"test\" {\n  %s = %s\n}\n", by, on)
				tf.contains(tf.run(NewProviderServer, config, "apply -auto-approve"), "Apply complete")
				tf.contains(tf.run(NewProviderServer, config, "plan"), "No changes")
				f.mu.Lock()
				if have[field] != index {
					t.Errorf("%s = %s: %s is %s, want %s", by, on, field, have[field], index)
				}
				f.mu.Unlock()
			}
			tf.contains(tf.run(NewProviderServer, "", "apply -auto-approve"), "1 destroyed")
		}
	}
}

// The start page cannot be off while WebFig or the graphs are on, by the configuration, on the router, or because their
// line goes.
func TestWebserverIndexRefused(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpServiceWebserver})
	have := f.menus[webserverPath][0]
	byHand := func(item MikrotikItem) {
		f.mu.Lock()
		defer f.mu.Unlock()
		have.set(item)
	}
	byHand(MikrotikItem{"index-plain": "yes", "webfig-plain": "no", "graphs-plain": "no", "index-secure": "yes", "webfig-secure": "yes", "graphs-secure": "yes"})
	web := func(args ...string) string {
		return fmt.Sprintf("resource \"routeros_ip_service_webserver\" \"test\" {\n  %s\n}\n", strings.Join(args, "\n  "))
	}
	tf := testTerraform{t, t.TempDir()}
	run := func(command, config string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), want...)
	}
	const plan, refused, apply, address = "plan", "!plan", "apply -auto-approve", "routeros_ip_service_webserver.test"
	const index, off = "index_plain = false", "Remove index_plain, or set webfig_plain = false and graphs_plain = false."

	run(plan, web(index), "1 to add")
	run(refused, web(index, "webfig_plain = true"), "again: webfig_plain is true. "+off, "!index_secure")
	run(refused, web(index, "webfig_plain = true", "graphs_plain = true"), "webfig_plain is true, and graphs_plain is true. "+off)
	byHand(MikrotikItem{"graphs-plain": "yes"})
	run(refused, web(index, "webfig_plain = false"), "again: graphs_plain is on, on the router. "+off)
	run(refused, web("index_secure = false", index, "webfig_plain = false", "graphs_plain = false"),
		"webfig_secure is on, on the router, and graphs_secure is on, on the router. Remove index_secure", "!index_plain = false has")
	byHand(MikrotikItem{"graphs-plain": "no"})
	run(apply, web(index, "webfig_plain = false", "graphs_plain = false"), "1 added")
	run(refused, web(index, "graphs_plain = false"), "webfig_plain comes on, as its line was removed")
	run(plan, web("graphs_plain = false"), "index_plain = false -> null", "1 to change")

	// What the plan does not know yet, the apply does.
	unknown := func(args ...string) string {
		return "resource \"terraform_data\" \"it\" {\n  input = false\n}\n" + web(args...)
	}
	run(plan, unknown(index, "graphs_plain = false", "webfig_plain = !terraform_data.it.output"), "1 to add, 1 to change")
	run("!"+apply, unknown(index, "graphs_plain = false", "webfig_plain = !terraform_data.it.output"), "webfig_plain is true. "+off)
	run("state rm terraform_data.it", web(index, "webfig_plain = false", "graphs_plain = false"))
	run(plan, unknown("index_plain = terraform_data.it.output", "graphs_plain = false", "webfig_plain = true"), "1 to add, 1 to change")

	run("state rm "+address, web(index, "graphs_plain = false"))
	run("import "+address+" .", web(index, "graphs_plain = false"))
	run(refused, web(index, "graphs_plain = false"), "is missing after an import")
	f.mu.Lock()
	defer f.mu.Unlock()
	if have["index-plain"] != "no" || have["webfig-plain"] != "no" {
		t.Errorf("the router has %v", have)
	}
}

// The second write, which turns the start page off again: it is also done when the answer to the first one is lost, and
// says so when it fails. There is none for a page that is on.
func TestWebserverIndexOffAgain(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpServiceWebserver})
	have := f.menus[webserverPath][0]
	tf := testTerraform{t, t.TempDir()}
	const config = "resource \"routeros_ip_service_webserver\" \"test\" {\n  webfig_plain = true\n}\n"
	var writes []string
	lost, unread := false, false
	f.broken = func(method, _ string, sent MikrotikItem) bool {
		if method == http.MethodGet {
			f.down = unread
			return false
		}
		writes = append(writes, fmt.Sprint(map[string]string(sent)))
		f.down = lost && sent["webfig-plain"] != ""
		if f.down {
			have.set(MikrotikItem{"webfig-plain": "yes", "index-plain": "yes"})
		}
		return false
	}
	const first, second = "map[webfig-plain:yes]", "map[index-plain:no]"
	try := func(name, index, command, left string, want []string, says ...string) {
		t.Helper()
		f.mu.Lock()
		have.set(MikrotikItem{"index-plain": index, "webfig-plain": "no"})
		writes = nil
		f.mu.Unlock()
		tf.dir = t.TempDir()
		tf.contains(tf.run(NewProviderServer, config, command), says...)
		f.mu.Lock()
		defer f.mu.Unlock()
		if !slices.Equal(writes, want) || have["index-plain"] != left {
			t.Errorf("%s: wrote %v and left index-plain=%s, want %v and %s", name, writes, have["index-plain"], want, left)
		}
	}
	const apply = "apply -auto-approve"
	try("on", "yes", apply, "yes", []string{first}, "1 added")
	try("off", "no", apply, "no", []string{first, second}, "1 added")
	tf.contains(tf.run(NewProviderServer, config, "state show routeros_ip_service_webserver.test"), "webfig_plain", "!index_plain")

	// WebFig goes off, which needs one write, and then its line goes, which turns it on.
	with := func(line string) string {
		return "resource \"routeros_ip_service_webserver\" \"test\" {\n  " + line + "\n}\n"
	}
	for _, step := range []struct {
		lines string
		want  []string
	}{
		{"webfig_plain = false\n  graphs_plain = false", []string{"map[graphs-plain:no webfig-plain:no]"}},
		{"graphs_plain = false", []string{"map[graphs-plain:no webfig-plain:yes]", second}},
	} {
		f.mu.Lock()
		writes = nil
		f.mu.Unlock()
		tf.contains(tf.run(NewProviderServer, with(step.lines), apply), "1 changed")
		f.mu.Lock()
		if !slices.Equal(writes, step.want) || have["index-plain"] != "no" {
			t.Errorf("%s: wrote %v and left index-plain=%s, want %v and no", step.lines, writes, have["index-plain"], step.want)
		}
		f.mu.Unlock()
	}

	lost = true
	try("the first answer is lost", "no", "!"+apply, "no", []string{first, second}, "interrupted", "!turning it off again failed")
	lost = false
	unread = true
	try("the router is not read", "no", "!"+apply, "no", nil, "nothing was written", "interrupted")
	unread = false
	f.refuses["index-plain=no"] = "failure: refused"
	try("the second write is refused", "no", "!"+apply, "yes", []string{first, second}, "turning it off again failed", webserverPath)
	const guarded = "resource \"routeros_ip_service_webserver\" \"test\" {\n  webfig_plain = true\n  lifecycle {\n    prevent_destroy = true\n  }\n}\n"
	tf.contains(tf.run(NewProviderServer, guarded, "plan"), "1 to add, 0 to change, 0 to destroy", "!tainted")
	lost = true
	try("both writes fail", "no", "!"+apply, "yes", []string{first, second}, "interrupted", "turning it off again failed")
	lost = false

	// A resource that was there before stays in the state.
	delete(f.refuses, "index-plain=no")
	tf.contains(tf.run(NewProviderServer, with("webfig_plain = false"), apply), "1 added")
	f.mu.Lock()
	have.set(MikrotikItem{"index-plain": "no"})
	f.refuses["index-plain=no"] = "failure: refused"
	f.mu.Unlock()
	tf.contains(tf.run(NewProviderServer, config, "!"+apply), "turning it off again failed")
	tf.contains(tf.run(NewProviderServer, config, "state list"), "routeros_ip_service_webserver.test")
	delete(f.refuses, "index-plain=no")

	testFakeAPI(t, f)
	try("off, over the API", "no", apply, "no", []string{first, second}, "1 added")
}

// A second write that fails leaves out of the state only what the apply created.
func TestWebserverIndexFailedState(t *testing.T) {
	staticTestSetVersion(t)
	for _, id := range []string{"", "ip.service.webserver"} {
		c := &refusingClient{staticTestClient: staticTestClient{items: []MikrotikItem{{"index-plain": "false", "webfig-plain": "false"}}},
			refuses: func(n int, _ MikrotikItem) bool { return n == 2 }}
		r, values := ResourceIpServiceWebserver(), map[string]cty.Value{"webfig_plain": cty.True}
		state := &sdk.InstanceState{ID: id}
		diff, err := staticTestDiff(r, state, values)
		if err != nil || diff == nil {
			t.Fatalf("diff %v, error %v", diff, err)
		}
		diff.RawConfig = staticTestConfig(r, values)
		after, diags := r.Apply(t.Context(), state, diff, c)
		if !diags.HasError() || len(c.writes) != 2 {
			t.Fatalf("%v after %v", diags, c.writes)
		}
		if after == nil && id != "" || after != nil && after.ID != id {
			t.Errorf("the state had the ID %q, and is now %v", id, after)
		}
	}
}

// The warning before the first apply after an import does not ask for a line that the plan refuses.
func TestWebserverImportAdvice(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpServiceWebserver})
	have := f.menus[webserverPath][0]
	const unknown = "resource \"terraform_data\" \"it\" {\n  input = false\n}\n"
	const write = "into the configuration before the apply"
	const out = "But leave out "
	for name, tt := range map[string]struct {
		onRouter MikrotikItem // besides index-plain, which is off
		config   []string
		says     []string
		follows  []string // the lines that the warning asks for
	}{
		"WebFig on in the configuration": {MikrotikItem{"webfig-plain": "yes", "graphs-plain": "no"}, []string{"webfig_plain = true"},
			[]string{"clients: graphs_plain, index_plain. ", "Write graphs_plain " + write, out + "index_plain:"}, []string{"graphs_plain = false"}},
		"WebFig not known yet": {MikrotikItem{"webfig-plain": "no", "graphs-plain": "no"}, []string{"webfig_plain = !terraform_data.it.output"},
			[]string{"clients: graphs_plain, index_plain. ", "Write graphs_plain " + write, out + "index_plain:"}, []string{"graphs_plain = false"}},
		"WebFig on only on the router": {MikrotikItem{"webfig-plain": "yes", "graphs-plain": "no"}, []string{"graphs_plain = false"},
			[]string{"clients: index_plain. ", "!Write", out + "index_plain:"}, nil},
		"all off, and not in the configuration": {MikrotikItem{"webfig-plain": "no", "graphs-plain": "no"}, []string{"crl_plain = true"},
			[]string{"clients: graphs_plain, index_plain, webfig_plain. ", "Write them " + write, "!" + out},
			[]string{"graphs_plain = false", "index_plain = false", "webfig_plain = false"}},
		"all off, and in the configuration": {MikrotikItem{"webfig-plain": "no", "graphs-plain": "no"}, []string{"webfig_plain = false", "graphs_plain = false"},
			[]string{"clients: index_plain. ", "Write them " + write, "!" + out}, []string{"index_plain = false"}},
	} {
		have.set(MikrotikItem{"index-plain": "no"})
		have.set(tt.onRouter)
		tf := testTerraform{t, t.TempDir()}
		config := func(lines ...string) string {
			return unknown + "resource \"routeros_ip_service_webserver\" \"test\" {\n  " + strings.Join(slices.Concat(tt.config, lines), "\n  ") + "\n}\n"
		}
		tf.run(NewProviderServer, config(), "import routeros_ip_service_webserver.test .")
		out := tf.run(NewProviderServer, config(), "plan")
		tf.contains(out, tt.says...)
		if tf.contains(tf.run(NewProviderServer, config(tt.follows...), "plan"), "!Error", "!no effect"); t.Failed() {
			t.Fatalf("%s:\n%s", name, out)
		}
	}
}

// refusingClient refuses some writes.
type refusingClient struct {
	staticTestClient
	refuses func(n int, item MikrotikItem) bool // the write with this number, from 1
	refusal error
}

func (c *refusingClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if err := c.staticTestClient.SendRequest(method, url, item, result); err != nil || method == crudRead || !c.refuses(len(c.writes), item) {
		return err
	}
	return cmp.Or(c.refusal, errors.New("failure: refused"))
}

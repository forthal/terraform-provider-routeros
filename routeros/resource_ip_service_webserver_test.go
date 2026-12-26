package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const webserverPath = "/ip/service/webserver"

// What is left of index = no when the same write turns WebFig or the graphs on. The probe has the rest: index = no alone
// stays, also with WebFig on, and WebFig or the graphs alone turn it on. The provider sends all of its attributes in one
// write, in any order over the API, so each write is done some times. The parts of the REST API are never written.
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

// The start page is off in the configuration, or only on the router, and WebFig or the graphs are on: it stays off, and
// the next plan is empty. It fails if RouterOS turns the page on all the same.
func TestAccIpServiceWebserverIndexStays(t *testing.T) {
	testRequireCHR(t, "it turns parts of the web server on and off")
	config := func(over string, args ...string) string {
		return providerConfig + fmt.Sprintf("resource \"routeros_ip_service_webserver\" \"test\" {\n  %s\n}\n",
			strings.ReplaceAll(strings.Join(args, "\n  "), "*", over))
	}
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
					off := func(*terraform.State) error {
						item, err := testReadItem(webserverPath, nil)
						if err == nil && (BoolFromMikrotikJSON(item["index-"+over]) || !BoolFromMikrotikJSON(item[by+"-"+over])) {
							err = fmt.Errorf("index-%s=%s and %s-%[1]s=%[4]s, want no and yes", over, item["index-"+over], by, item[by+"-"+over])
						}
						return err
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
					run("created", resource.TestStep{PreConfig: set("yes", "no"), Config: config(over, "index_* = false", by+"_* = true"), Check: off})
					run("changed",
						resource.TestStep{PreConfig: set("yes", "no"), Config: config(over, "index_* = false", by+"_* = false")},
						resource.TestStep{Config: config(over, "index_* = false", by+"_* = true"), Check: off})
					run("only on the router",
						resource.TestStep{PreConfig: set("no", "no"), Config: config(over, by+"_* = false")},
						resource.TestStep{Config: config(over, by+"_* = true"), Check: off})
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

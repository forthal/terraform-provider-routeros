package routeros

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// A false, 0, "" or [] in the configuration is a value, although the SDK takes
// it for none: it is written also where the state does not have the attribute,
// and the router another value. One run of Terraform has a resource of each kind:
// a run for each of them took a third of the time of all unit tests.
func TestZeroValues(t *testing.T) {
	type zero struct {
		resource, path, args string
		id                   string       // for the import, "" is that of the first item
		item                 MikrotikItem // what is imported
		change               string       // args with another change
		zero, field          string
		sent, other, cleared string // on the router: the zero value, one set by hand, and after the removal
	}
	network := zero{resource: "routeros_ip_dhcp_server_network", path: "/ip/dhcp-server/network", args: `address = "192.0.2.0/24"`,
		item:   MikrotikItem{".id": "*A1", "address": "192.0.2.0/24"},
		change: "address = \"192.0.2.0/24\"\ncomment = \"a\""}
	text, list := network, network
	text.zero, text.field, text.other = `domain = ""`, "domain", "example.com"
	list.zero, list.field, list.other = `dns_server = []`, "dns-server", "192.0.2.53"
	list.args, list.item, list.change = `address = "198.51.100.0/24"`, MikrotikItem{".id": "*A2", "address": "198.51.100.0/24"},
		"address = \"198.51.100.0/24\"\ncomment = \"a\""
	kinds := map[string]zero{
		// For a login without the policy sensitive.
		"hidden secret": {resource: "routeros_radius", path: "/radius", args: `address = "192.0.2.1"`, zero: `secret = ""`, field: "secret", other: hiddenSecret},
		"bool": {resource: "routeros_ip_upnp", path: "/ip/upnp", args: "enabled = true", id: "ip.upnp", item: MikrotikItem{"enabled": "yes"}, change: "enabled = false",
			zero: "show_dummy_rule = false", field: "show-dummy-rule", sent: "no", other: "yes", cleared: "yes"},
		"number": {resource: "routeros_queue_simple", path: "/queue/simple", args: "name = \"a\"\ntarget = [\"192.0.2.1/32\"]",
			item:   MikrotikItem{".id": "*A1", "name": "a", "target": "192.0.2.1/32"},
			change: "name = \"b\"\ntarget = [\"192.0.2.1/32\"]", zero: "total_limit_at = 0", field: "total-limit-at", sent: "0", other: "1000000", cleared: "0"},
		"text": text, "list": list,
		// Their updates leave out what the configuration does not have.
		"text of a controller": {resource: "routeros_zerotier_controller", path: "/zerotier/controller", args: "name = \"a\"\ninstance = \"zt1\"",
			item:   MikrotikItem{".id": "*A1", "name": "a", "instance": "zt1"},
			change: "name = \"b\"\ninstance = \"zt1\"", zero: `comment = ""`, field: "comment", other: "by hand"},
		"text of a queue type": {resource: "routeros_queue_type", path: "/queue/type", args: "name = \"a\"\nkind = \"cake\"",
			item:   MikrotikItem{".id": "*A1", "name": "a", "kind": "cake"},
			change: "name = \"b\"\nkind = \"cake\"", zero: `cake_overhead_scheme = ""`, field: "cake-overhead-scheme", other: "ethernet"},
		// The way the SDK shows a block did not change.
		"in a block": {resource: "routeros_routing_bgp_connection", path: "/routing/bgp/connection",
			args: "name = \"a\"\ninstance = \"b\"\nas = \"65000\"\nlocal {\n  role = \"ebgp\"\n}\nremote {\n  address = \"192.0.2.1\"\n}",
			zero: "output {\n  keep_sent_attributes = false\n}", field: "output.keep-sent-attributes", sent: "no", other: "yes"},
	}
	// The steps: what the plan does with the configuration, and what the router has then.
	type step struct {
		config string // args, change, zero, change+zero
		byHand string // before the step: other, sent, or "gone" for a value that the router does not have
		by     string // "release", "import"
		action plancheck.ResourceActionType
		want   string // sent, other, cleared
	}
	const noop, update, create = plancheck.ResourceActionNoop, plancheck.ResourceActionUpdate, plancheck.ResourceActionCreate
	ways := map[string][]step{
		"added": {
			{config: "args", action: create}, {config: "args", byHand: "other", action: noop, want: "other"},
			{config: "zero", action: update, want: "sent"}, {config: "zero", action: noop, want: "sent"},
			{config: "zero", byHand: "other", action: update, want: "sent"},
			{config: "args", action: update, want: "cleared"}, {config: "args", action: noop, want: "cleared"},
			{config: "args", byHand: "other", action: noop, want: "other"},
		},
		"from the start": {
			{config: "zero", action: create, want: "sent"}, {config: "zero", action: noop, want: "sent"},
			{config: "zero", byHand: "other", action: update, want: "sent"}, {config: "args", action: update, want: "cleared"},
		},
		"after a release": {
			{config: "args", by: "release", action: create}, {config: "zero", byHand: "other", action: update, want: "sent"},
			{config: "zero", action: noop, want: "sent"}, {config: "zero", byHand: "other", action: update, want: "sent"},
		},
		"after a release, not on the router": {
			// The release has sent it, so the state has it, whatever the router reports.
			{config: "zero", by: "release", action: create}, {config: "zero", byHand: "gone", action: noop},
			{config: "change+zero", action: update, want: "sent"}, {config: "change+zero", action: noop, want: "sent"},
			{config: "change+zero", byHand: "other", action: update, want: "sent"},
		},
		"created by a release": {
			{config: "zero", by: "release", action: create, want: "sent"}, {config: "zero", action: noop, want: "sent"},
		},
		"created by a release, not reported": {
			{config: "zero", by: "release", action: create, want: "sent"}, {config: "zero", action: noop, want: "sent"},
		},
		"added with a release": {
			{config: "args", by: "release", action: create}, {config: "zero", by: "release", byHand: "sent", action: noop},
			{config: "zero", action: noop, want: "sent"},
		},
		// The release never sends it: this is the write that is missing.
		"added with a release, not reported": {
			{config: "args", by: "release", action: create}, {config: "zero", by: "release", action: noop},
			{config: "zero", action: update, want: "sent"}, {config: "zero", action: noop, want: "sent"},
		},
		"imported, not reported": {
			{config: "zero", byHand: "gone", by: "import"},
			{config: "zero", action: update, want: "sent"}, {config: "zero", action: noop, want: "sent"},
		},
		"imported": {
			{config: "zero", byHand: "other", by: "import"},
			{config: "zero", action: update, want: "sent"}, {config: "zero", action: noop, want: "sent"},
		},
		"hidden": {
			{config: "args", action: create}, {config: "zero", byHand: "other", action: update, want: "sent"}, {config: "zero", action: noop, want: "sent"},
		},
		// RouterOS leaves out many a no.
		"not reported": {
			{config: "args", action: create}, {config: "zero", byHand: "other", action: update, want: "sent"},
			{config: "zero", action: noop, want: "sent"}, {config: "change+zero", action: update, want: "sent"},
			{config: "change+zero", action: noop, want: "sent"}, {config: "change+zero", byHand: "other", action: update, want: "sent"},
			{config: "change", action: update, want: "cleared"}, {config: "change", action: noop, want: "cleared"},
		},
	}
	if name := os.Getenv(envFakeProcess); name != "" {
		transport, way, _ := strings.Cut(name, "/")
		f := testFakeRouter(t, &lifecycleRun{})
		f.hides = map[string]string{}
		tested := []string{}
		for kind, k := range kinds {
			if (kind == "in a block" && way != "from the start") || (kind == "hidden secret") != (way == "hidden") {
				continue
			}
			tested = append(tested, kind)
			if k.id != "" {
				f.settings[k.path], f.menus[k.path] = true, []MikrotikItem{{}}
			}
			if strings.HasPrefix(way, "imported") {
				if k.id != "" {
					f.menus[k.path] = nil
				}
				f.menus[k.path] = append(f.menus[k.path], k.item)
			}
			if strings.HasSuffix(way, "not reported") {
				f.hides[k.field] = k.sent
			}
		}
		slices.Sort(tested)
		if transport == "API" {
			testFakeAPI(t, f)
		}
		address := func(kind string) string { return kinds[kind].resource + "." + strings.ReplaceAll(kind, " ", "_") }
		onRouter := func(kind, value string) string {
			k := kinds[kind]
			return map[string]string{"sent": k.sent, "other": k.other, "cleared": k.cleared}[value]
		}
		// The item of a kind: two of them have the same menu.
		item := func(kind string) MikrotikItem {
			k := kinds[kind]
			for _, item := range f.menus[k.path] {
				if item["address"] == k.item["address"] || k.path != network.path {
					return item
				}
			}
			return nil
		}
		steps := []resource.TestStep{}
		for i, w := range ways[way] {
			s := resource.TestStep{Config: providerConfig, ProtoV5ProviderFactories: testAccProviderFactories}
			for _, kind := range tested {
				k := kinds[kind]
				args := map[string]string{"args": k.args, "zero": k.args + "\n" + k.zero, "change": k.change, "change+zero": k.change + "\n" + k.zero}[w.config]
				s.Config += fmt.Sprintf("\nresource %q %q {\n%s\n}\n", k.resource, strings.ReplaceAll(kind, " ", "_"), args)
				s.ConfigPlanChecks.PreApply = append(s.ConfigPlanChecks.PreApply, plancheck.ExpectResourceAction(address(kind), w.action))
			}
			if w.byHand != "" {
				s.PreConfig = func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					for _, kind := range tested {
						if delete(item(kind), kinds[kind].field); w.byHand != "gone" {
							item(kind)[kinds[kind].field] = onRouter(kind, w.byHand)
						}
					}
				}
			}
			if w.by == "import" {
				s.ConfigPlanChecks = resource.ConfigPlanChecks{}
				s.ImportState, s.ImportStatePersist = true, true
				for _, kind := range tested {
					s.ResourceName = address(kind)
					s.ImportStateIdFunc = func(*terraform.State) (string, error) { return cmp.Or(kinds[kind].id, item(kind)[".id"]), nil }
					steps = append(steps, s)
				}
				continue
			}
			if w.by == "release" {
				s.ProtoV5ProviderFactories = protoFactories{"routeros": func() (tfprotov5.ProviderServer, error) { return released(), nil }}
			}
			s.Check = func(*terraform.State) error {
				f.mu.Lock()
				defer f.mu.Unlock()
				var errs []error
				for _, kind := range tested {
					field := kinds[kind].field
					if got, ok := item(kind)[field]; w.want != "" && got != onRouter(kind, w.want) {
						errs = append(errs, fmt.Errorf("step %d, %s: %s on the router is %q (%v), want %q", i+1, kind, field, got, ok, onRouter(kind, w.want)))
					}
				}
				return errors.Join(errs...)
			}
			steps = append(steps, s)
		}
		resource.UnitTest(t, resource.TestCase{Steps: steps})
		return
	}
	if os.Getenv("TF_ACC") != "" || testing.Short() {
		t.Skip("runs Terraform against a fake router")
	}
	for _, transport := range testNames {
		for way := range ways {
			name := transport + "/" + way
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				if out, err := testFakeProcess(t, name); err != nil {
					t.Errorf("%v\n%s", err, out)
				}
			})
		}
	}
}

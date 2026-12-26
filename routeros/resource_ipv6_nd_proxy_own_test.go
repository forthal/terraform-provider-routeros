package routeros

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const ndProxyMessage = "failure: could not get interface index for device"

// ndProxyTestClient is a router with one proxy, which it does not remove while its interface is gone.
type ndProxyTestClient struct {
	transport   TransportType
	item        MikrotikItem // nil: gone
	refuseWrite error
	refuseAll   error // of every removal
	writes      []string
}

func (c *ndProxyTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *ndProxyTestClient) GetTransport() TransportType  { return c.transport }
func (c *ndProxyTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	switch method {
	case crudRead:
		if res, ok := result.(*[]MikrotikItem); ok && c.item != nil {
			*res = []MikrotikItem{c.item}
		}
		return nil
	case crudUpdate:
		c.writes = append(c.writes, fmt.Sprintf("set interface=%s disabled=%s", item["interface"], item["disabled"]))
		if c.refuseWrite != nil {
			return c.refuseWrite
		}
		c.item["interface"], c.item["disabled"] = item["interface"], "true"
		return nil
	case crudDelete:
		c.writes = append(c.writes, "remove")
		if c.refuseAll != nil {
			return c.refuseAll
		}
		if strings.HasPrefix(c.item["interface"], "*") {
			return errors.New("from RouterOS device: " + ndProxyMessage)
		}
		c.item = nil
		return nil
	}
	return fmt.Errorf("method %v of %s", method, url.Path)
}

// Only a proxy whose interface is gone gets another one, and only after RouterOS has refused the removal for that.
func TestDeleteNdProxy(t *testing.T) {
	staticTestSetVersion(t)
	const move = "set interface=lo disabled=yes"
	for name, tt := range map[string]struct {
		shown       string // the interface
		refuseWrite error
		refuseAll   error
		want        []string
		message     []string // what the errors say, if it fails
	}{
		"with its interface":    {shown: "bridge", want: []string{"remove"}},
		"the interface is gone": {shown: "*429", want: []string{"remove", move, "remove"}},
		"refused for something else": {shown: "*429", refuseAll: errors.New("not enough permissions"), want: []string{"remove"},
			message: []string{"not enough permissions"}},
		"refused, and the interface has a name": {shown: "bridge", refuseAll: errors.New(ndProxyMessage), want: []string{"remove"},
			message: []string{ndProxyMessage}},
		"RouterOS does not take the other interface": {shown: "*42B", refuseWrite: errors.New("input does not match any value of interface"),
			want: []string{"remove", move}, message: []string{"*42B", "2001:db8::1", "input does not match", "/ipv6/nd/proxy/set *7 interface=... disabled=yes"}},
		"refused with the other interface, too": {shown: "*429", refuseAll: errors.New(ndProxyMessage), want: []string{"remove", move, "remove"},
			message: []string{ndProxyMessage, "still on the router, turned off", "/ipv6/nd/proxy/remove *7", "until the configuration has disabled = false"}},
	} {
		for _, transport := range []TransportType{TransportREST, TransportAPI} {
			t.Run(name, func(t *testing.T) {
				r := ResourceIpv6NdProxy()
				c := &ndProxyTestClient{transport: transport, refuseWrite: tt.refuseWrite, refuseAll: tt.refuseAll,
					item: MikrotikItem{".id": "*7", "address": "2001:db8::1", "interface": tt.shown, "disabled": "false"}}
				d := r.TestResourceData()
				d.SetId("*7")
				diags := r.DeleteContext(t.Context(), d, c)
				if diags.HasError() != (tt.message != nil) || (d.Id() == "") != (tt.message == nil) {
					t.Fatalf("ID %q after %v", d.Id(), diags)
				}
				if strings.Join(c.writes, "; ") != strings.Join(tt.want, "; ") {
					t.Errorf("sent %q, want %q", c.writes, tt.want)
				}
				said := fmt.Sprint(diags)
				for _, text := range tt.message {
					if !strings.Contains(said, text) {
						t.Errorf("%q is not in %s", text, said)
					}
				}
			})
		}
	}
}

// With safe_mode each of the two writes has its own check, and one that is undone is undone alone: the proxy is as
// before the write, and stays in the state.
func TestDeleteNdProxySafeMode(t *testing.T) {
	staticTestSetVersion(t)
	const path = "/ipv6/nd/proxy"
	for name, tt := range map[string]struct {
		cutOffBy string // the write after which nobody can connect
		left     string // the interface and disabled of the proxy at the end
	}{
		"kept":                  {},
		"the change is undone":  {cutOffBy: "/set", left: "*429 false"},
		"the removal is undone": {cutOffBy: "/remove", left: "lo yes"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newSafeModeRouter(t)
			c := r.client()
			proxy := func() MikrotikItem { // with mu
				for _, item := range r.items {
					if item["path"] == path {
						return item
					}
				}
				return nil
			}
			r.mu.Lock()
			r.items = append(r.items, MikrotikItem{".id": "*7", "path": path, "address": "2001:db8::1", "interface": "*429", "disabled": "false"})
			cut := false
			r.answer = func(_, command string) string {
				switch {
				case command == path+"/remove" && strings.HasPrefix(proxy()["interface"], "*"):
					return ndProxyMessage
				case tt.cutOffBy != "" && command == path+tt.cutOffBy:
					cut = true
				case cut && command == "/system/history/print": // the provider has the answer to the write
					cut, r.block = false, "new"
				}
				return ""
			}
			r.mu.Unlock()
			res := ResourceIpv6NdProxy()
			d := res.TestResourceData()
			d.SetId("*7")
			diags := res.DeleteContext(t.Context(), d, c)
			if failed := tt.left != ""; diags.HasError() != failed || (d.Id() == "") == failed {
				t.Fatalf("ID %q after %v", d.Id(), diags)
			}
			r.mu.Lock()
			left := ""
			if item := proxy(); item != nil {
				left = item["interface"] + " " + item["disabled"]
			}
			r.mu.Unlock()
			if left != tt.left {
				t.Errorf("the router has %q, want %q", left, tt.left)
			}
			r.clean()
		})
	}
}

// A replacement and a destroy, each after the interface of the proxy is gone.
func TestNdProxyReplaced(t *testing.T) {
	const path, address = "/ipv6/nd/proxy", "routeros_ipv6_nd_proxy.test"
	if os.Getenv(envFakeProcess) == "" {
		testInFakeProcess(t)
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	f.keeps = func(menu string, item MikrotikItem) string {
		if menu == path && strings.HasPrefix(item["interface"], "*") {
			return ndProxyMessage
		}
		return ""
	}
	config := func(name string) string {
		return providerConfig + fmt.Sprintf("resource \"routeros_ipv6_nd_proxy\" \"test\" {\n  address = \"2001:db8::1\"\n  interface = %q\n}\n", name)
	}
	lose := func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.menus[path][0]["interface"] = "*429"
	}
	proxies := func(want ...string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			got := []string{}
			for _, item := range f.menus[path] {
				got = append(got, item["interface"]+" "+item["disabled"])
			}
			if strings.Join(got, ", ") != strings.Join(want, ", ") {
				return fmt.Errorf("the router has the proxies %q, want %q", got, want)
			}
			return nil
		}
	}
	testUnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: testAccProviderFactories,
		CheckDestroy:             proxies(),
		Steps: []resource.TestStep{
			{Config: config("a")},
			{
				PreConfig: lose, Config: config("b"), Taint: []string{address}, Check: proxies("b "),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace)}},
			},
			{PreConfig: lose, Config: config("b"), Destroy: true},
		},
	})
}

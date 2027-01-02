package routeros

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// cutOffRouter does what it is asked to, and cuts off its answers to one kind of request.
type cutOffRouter struct {
	fakeRouter
	method, path string // of the request, "" for none
	half         bool   // half of the answer arrives, not only the headers
	empty        bool   // the answer ends as it should, and has nothing in it
}

func (r *cutOffRouter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	cut := r.method == req.Method && strings.HasSuffix(req.URL.Path, r.path)
	if path, ok := strings.CutSuffix(req.URL.Path, "/generate-key"); ok {
		req.Method, req.URL.Path = http.MethodPut, path
	}
	rec := httptest.NewRecorder()
	r.fakeRouter.ServeHTTP(rec, req)
	body := rec.Body.Bytes()
	maps.Copy(w.Header(), rec.Header())
	if cut && r.empty {
		body = nil
	} else if cut && rec.Code != http.StatusNoContent {
		w.Header().Set("Content-Length", fmt.Sprint(len(body)+10))
		if !r.half {
			body = nil
		}
		body = body[:len(body)/2]
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(body)
}

func newCutOffRouter(t *testing.T, method, path string) (*cutOffRouter, *RestClient) {
	t.Helper()
	setTestRouterOSVersion(t, "7.25.3")
	r := &cutOffRouter{method: method, path: path, fakeRouter: fakeRouter{settings: map[string]bool{}, menus: map[string][]MikrotikItem{}}}
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	return r, &RestClient{ctx: t.Context(), HostURL: server.URL, Transport: TransportREST, Client: server.Client(), extra: &ExtraParams{}}
}

// The router has done what it answers with 2xx, also if the answer is cut off: Terraform must not lose an item it
// has created, nor replace one that is as it should be.
func TestRESTWriteAnswerCutOff(t *testing.T) {
	vlan := map[string]cty.Value{"name": cty.StringVal("vlan1"), "vlan_id": cty.NumberIntVal(20), "interface": cty.StringVal("bridge")}
	sign := ResourceSystemCertificate().CoreConfigSchema().ImpliedType().AttributeType("sign").ElementType()
	for _, tt := range []struct {
		name, method, path string
		resource           *schema.Resource
		config             map[string]cty.Value
		state              map[string]string // before the apply, nil for a create
		attribute, want    string            // after it
	}{
		{"create", http.MethodPut, "/interface/vlan", ResourceInterfaceVlan(), vlan, nil, "vlan_id", "20"},
		{"create of a table", http.MethodPut, "/routing/table", ResourceRoutingTable(),
			map[string]cty.Value{"name": cty.StringVal("isp"), "fib": cty.True}, nil, "name", "isp"},
		{"create of a file", http.MethodPut, "/file", ResourceFile(),
			map[string]cty.Value{"name": cty.StringVal("a.txt"), "contents": cty.StringVal("a")}, nil, "contents", "a"},
		{"generate-key", http.MethodPost, "/generate-key", ResourceIpIpsecKey(),
			map[string]cty.Value{"name": cty.StringVal("key"), "key_size": cty.NumberIntVal(2048)}, nil, "name", "key"},
		{"sign", http.MethodPost, "/sign", ResourceSystemCertificate(),
			map[string]cty.Value{"name": cty.StringVal("web"), "common_name": cty.StringVal("web.example"), "sign": cty.SetVal([]cty.Value{
				cty.ObjectVal(map[string]cty.Value{"ca": cty.NullVal(sign.AttributeType("ca")), "ca_crl_host": cty.NullVal(sign.AttributeType("ca_crl_host"))})})},
			nil, "fingerprint", "f1"},
		{"update", http.MethodPatch, "", ResourceInterfaceVlan(), vlan,
			map[string]string{"id": "*1", "name": "vlan1", "vlan_id": "10", "interface": "bridge"}, "vlan_id", "20"},
	} {
		for _, half := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/half=%v", tt.name, half), func(t *testing.T) {
				router, c := newCutOffRouter(t, tt.method, tt.path)
				router.half = half
				state := &terraform.InstanceState{Attributes: tt.state}
				if tt.state != nil {
					state.ID = "*1"
					router.menus["/interface/vlan"] = []MikrotikItem{{".id": "*1", "name": "vlan1", "vlan-id": "10", "interface": "bridge"}}
				}
				diff, err := staticTestDiff(tt.resource, state, tt.config)
				if err != nil {
					t.Fatal(err)
				}
				diff.RawConfig = staticTestConfig(tt.resource, tt.config)
				state, diags := tt.resource.Apply(t.Context(), state, diff, c)
				if diags.HasError() || state == nil || state.ID != "*1" || state.Attributes[tt.attribute] != tt.want {
					t.Fatalf("state %v, want the item *1 with %s = %s: %v", state, tt.attribute, tt.want, diags)
				}
				if tt.name == "update" && router.menus["/interface/vlan"][0]["vlan-id"] != "20" {
					t.Errorf("on the router: %v", router.menus)
				}
			})
		}
	}

	t.Run("delete", func(t *testing.T) {
		router, c := newCutOffRouter(t, http.MethodPost, "/certificate/remove")
		router.menus["/certificate"] = []MikrotikItem{{".id": "*1", "name": "web"}}
		r := ResourceSystemCertificate()
		d := r.Data(&terraform.InstanceState{ID: "*1", Attributes: map[string]string{"name": "web"}})
		if diags := r.DeleteContext(t.Context(), d, c); diags.HasError() || d.Id() != "" || len(router.menus["/certificate"]) != 0 {
			t.Errorf("id %q in the state, on the router: %v: %v", d.Id(), router.menus, diags)
		}
	})
	t.Run("a file for a command", func(t *testing.T) {
		_, c := newCutOffRouter(t, http.MethodPut, "/file")
		if id, diags := fileCreate(t.Context(), "a.pem", "a", c); diags.HasError() || id != "*1" {
			t.Errorf("id %q, want *1: %v", id, diags)
		}
	})
	// The resource must not take over an item that was there before.
	for path, tt := range map[string]struct {
		resource *schema.Resource
		config   map[string]cty.Value
	}{
		"/interface/vlan": {ResourceInterfaceVlan(), vlan},
		"/routing/table":  {ResourceRoutingTable(), map[string]cty.Value{"name": cty.StringVal("vlan1"), "fib": cty.True}},
		"/file":           {ResourceFile(), map[string]cty.Value{"name": cty.StringVal("vlan1"), "contents": cty.StringVal("a")}},
	} {
		// RouterOS refuses a second one with the name, or there are two of them now.
		for _, refused := range []bool{false, true} {
			t.Run(fmt.Sprintf("another one with the name in %s/refused=%v", path, refused), func(t *testing.T) {
				router, c := newCutOffRouter(t, http.MethodPut, path)
				router.menus[path] = []MikrotikItem{{".id": "*7", "name": "vlan1"}}
				if !refused {
					router.menus[path] = append(router.menus[path], MikrotikItem{".id": "*8", "name": "vlan1"})
					router.broken = func(method, _ string, _ MikrotikItem) bool { return method == http.MethodPut } // It has answered.
				}
				diff, err := staticTestDiff(tt.resource, &terraform.InstanceState{}, tt.config)
				if err != nil {
					t.Fatal(err)
				}
				diff.RawConfig = staticTestConfig(tt.resource, tt.config)
				state, diags := tt.resource.Apply(t.Context(), &terraform.InstanceState{}, diff, c)
				if !diags.HasError() || state != nil && state.ID != "" {
					t.Errorf("state %v, want an error and nothing in the state: %v", state, diags)
				}
				if path != "/file" {
					return
				}
				if id, diags := fileCreate(t.Context(), "vlan1", "a", c); !diags.HasError() || id != "" {
					t.Errorf("a file for a command: id %q, want an error: %v", id, diags)
				}
			})
		}
	}
	t.Run("an error", func(t *testing.T) {
		router, c := newCutOffRouter(t, http.MethodPut, "/interface/vlan")
		router.half, router.refuses = true, map[string]string{"comment": "no"}
		_, err := CreateItem(t.Context(), MikrotikItem{"name": "vlan1", "comment": ""}, "/interface/vlan", c)
		if err == nil || !strings.Contains(err.Error(), "400") {
			t.Errorf("error %v, want the response code", err)
		}
	})
}

// A read whose answer is cut off, or empty, does not say that the item is gone: the resource stays in the state.
func TestRESTReadAnswerCutOff(t *testing.T) {
	for _, tt := range []struct {
		name        string
		half, empty bool
	}{{"nothing after the headers", false, false}, {"half", true, false}, {"empty", false, true}} {
		t.Run(tt.name, func(t *testing.T) {
			router, c := newCutOffRouter(t, http.MethodGet, "/interface/vlan")
			router.half, router.empty = tt.half, tt.empty
			router.menus["/interface/vlan"] = []MikrotikItem{{".id": "*1", "name": "vlan1", "vlan-id": "10", "interface": "bridge"}}
			read := func() (string, diag.Diagnostics) {
				r := ResourceInterfaceVlan()
				d := r.Data(&terraform.InstanceState{ID: "*1", Attributes: map[string]string{"name": "vlan1"}})
				diags := r.ReadContext(t.Context(), d, c)
				return d.Id(), diags
			}
			if id, diags := read(); id != "*1" || !diags.HasError() {
				t.Errorf("id %q in the state, errors: %v", id, diags)
			}
			// What tries again after a lost connection does so here, too.
			if _, err := ReadItems(&ItemId{Id, "*1"}, "/interface/vlan", c); err == nil || !transportError(err) {
				t.Errorf("error %v", err)
			}

			router.method = ""
			router.menus = map[string][]MikrotikItem{}
			if id, diags := read(); id != "" || diags.HasError() {
				t.Errorf("id %q of an item that is gone in the state, errors: %v", id, diags)
			}
		})
	}

	// PrintItems reads with a POST.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body)
		w.Header().Set("Content-Length", "100")
		_, _ = io.Copy(w, bytes.NewBufferString(`[{".id":`))
	}))
	defer server.Close()
	c := &RestClient{ctx: t.Context(), HostURL: server.URL, Transport: TransportREST, Client: server.Client()}
	if items, err := PrintItems("/file", []string{"name=a"}, nil, c); err == nil || !transportError(err) {
		t.Errorf("print: %v, error %v", items, err)
	}
}

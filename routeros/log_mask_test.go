package routeros

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3"
	"github.com/go-routeros/routeros/v3/proto"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-log/tflogtest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// Every attribute the schemas mark as sensitive is hidden in the log, under its RouterOS name.
func TestLogMasksSensitiveAttributes(t *testing.T) {
	staticTestSetVersion(t)
	count := 0
	for name, r := range Provider().ResourcesMap {
		path := r.Schema[MetaResourcePath].Default.(string)
		if !strings.HasPrefix(path, "/") {
			continue // never sent to the router
		}
		routerOSName := routerOSField(r)
		var walk func(prefix string, s map[string]*schema.Schema)
		walk = func(prefix string, s map[string]*schema.Schema) {
			for attribute, attr := range s {
				if block, ok := attr.Elem.(*schema.Resource); ok {
					walk(prefix+attribute+".", block.Schema)
				}
				if !attr.Sensitive {
					continue
				}
				if prefix == "import." && strings.HasSuffix(attribute, "_file_content") {
					continue // sent as the contents of a file
				}
				if copiedText["resource "+name+"."+prefix+attribute] != "" {
					continue // the log shows the text it repeats, too
				}
				count++
				field := routerOSName(prefix + attribute)
				if attr.Type == schema.TypeMap {
					field += ".passphrase" // the settings of a map are fields of their own
				}
				if !secretField(path, field) {
					t.Errorf("%s: %s of %s is sensitive, and the log shows it", name, field, path)
				}
			}
		}
		walk("", r.Schema)
	}
	if count < 50 {
		t.Errorf("only %d sensitive attributes found", count)
	}
}

// routerOSField returns the function that turns an attribute of the resource into the field of RouterOS.
func routerOSField(r *schema.Resource) func(attribute string) string {
	names := map[string]string{}
	for k, v := range AttributeDrift(RouterOSVersion, r.Schema[MetaResourcePath].Default.(string)) {
		names[k] = v
	}
	if ts, ok := r.Schema[MetaTransformSet]; ok {
		for k, v := range loadTransformSet(ts.Default.(string), false) {
			names[k] = v
		}
	}
	return func(attribute string) string {
		if n, ok := names[attribute]; ok {
			attribute = n
		}
		return SnakeToKebab(attribute)
	}
}

func TestSecretField(t *testing.T) {
	for _, tt := range []struct {
		path, field string
		want        bool
	}{
		{"/interface/wifi", "security.passphrase", true},
		{"/interface/wifi/network", "security.passphrase", true},
		{"/interface/wifi/network", "!security.eap-password", true},
		{"/file/set", "contents", true},
		{"/container/envs/*1", "value", true},
		{"/container/envs", "key", false},
		{"/container/*1", "env", true},
		{"/container", "env-current", true},
		{"/container", "envlist", false},
		{"/zerotier", "identity", true},
		{"/zerotier", "identity.public", false},
		{"/interface/dot1x/client", "identity", false},
		{"/snmp/community", "name", true},
		{"/snmp", "trap-community", true},
		{"/snmp", "contact", false},
		{"/user-manager/user", "attributes", true},
		{"/user-manager/user/group", "attributes", true},
		{"/user-manager/user", "name", false},
		{"/user-manager/advanced", "paypal-signature", true},
		{"/interface/l2tp-ether", "send-cookie", true},
		{"/interface/l2tp-ether/*1", "peer-cookie", true},
		{"/interface/l2tp-ether", "cookie-length", false},
		{"/ip/ipsec/identity", "key", false}, // the name of a key
		{"/ip/ipsec/key/psk/print", "key", true},
		{"/disk", "encryption-key", true},
		{"/ip/ipsec/installed-sa", "enc-key", true},
		{"/iot/lora/servers", "key", true},
		{"/iot/bluetooth/peripheral-devices", "mtik-key", true},
		{"/cmr/alert", "action.http-headers", true},
		{"/system/script/environment/print", "value", true},
		{"/system/script", "source", false},
		{"/user/ssh-keys", "key", true},
		{"/ip/dhcp-server/option", "value", false},
		{"/interface/wireguard", "public-key", false},
		{"/interface/wifi/network", "security.multi-passphrase-group", false},
		{"/interface/wifi/security", "group-key-update", false},
		{"/interface/wifi/aaa", "password-format", false},
		{"/certificate", "key-size", false},
		{"/user/settings", "minimum-password-length", false},
	} {
		if got := secretField(tt.path, tt.field); got != tt.want {
			t.Errorf("secretField(%q, %q) = %v, want %v", tt.path, tt.field, got, tt.want)
		}
	}
}

func TestMaskJSON(t *testing.T) {
	for in, want := range map[string]string{
		`{"name":"a","password":"p\"q\\"}`:              `{"name":"a","password":"(sensitive)"}`,
		`[{"password" : "x","comment":"c"},{"a":"b"}]`:  `[{"password" : "(sensitive)","comment":"c"},{"a":"b"}]`,
		`{"password":""}`:                               `{"password":""}`,
		`{"password":"a\_b","name":"not valid \_JSON"}`: `{"password":"(sensitive)","name":"not valid \_JSON"}`,
		`{"comment":"\"password\":\"x","secret":"y"}`:   `{"comment":"\"password\":\"x","secret":"(sensitive)"}`,
		`{".query":["name=a"],"ret":"7"}`:               `{".query":["name=a"],"ret":"7"}`,
		``:                                              ``,
	} {
		if got := maskJSON("/user", []byte(in)); got != want {
			t.Errorf("maskJSON(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestMaskAPI(t *testing.T) {
	words := []string{"/ppp/secret/set", "=.id=*1", "=password=pa=ss word", "=!secret=", "?name=a", "=comment=password=x",
		"?=password=x", "?password=x", "?>password=x", "password=x", "?-password", "?#|"}
	want := "/ppp/secret/set =.id=*1 =password=(sensitive) =!secret= ?name=a =comment=password=x " +
		"?=password=(sensitive) ?password=(sensitive) ?>password=(sensitive) password=(sensitive) ?-password ?#|"
	if got := strings.Join(maskWords("/ppp/secret", words), " "); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	reply := &routeros.Reply{
		Re:   []*proto.Sentence{{Word: "!re", List: []proto.Pair{{Key: "name", Value: "a"}, {Key: "password", Value: "p4ss"}}}},
		Done: &proto.Sentence{Word: "!done", List: []proto.Pair{{Key: "ret", Value: "*1"}}},
	}
	got := maskReply("/ppp/secret", reply)
	if strings.Contains(got, "p4ss") || got != strings.ReplaceAll(reply.String(), "p4ss", maskedValue) {
		t.Errorf("got %s, want %s without the password", got, reply)
	}
	if reply.Re[0].List[1].Value != "p4ss" {
		t.Error("the reply itself was changed")
	}
}

// The log of a whole REST request, with the secret in the request, the reply and an error.
func TestRestLogHasNoSecret(t *testing.T) {
	t.Setenv("TF_LOG", "DEBUG")
	for status, reply := range map[int]string{
		http.StatusOK:         `{"name":"a","password":"p4ss"}`,
		http.StatusBadRequest: `{"password":"p4ss","detail":"d","error":400}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if body, _ := io.ReadAll(r.Body); string(body) != `{"password":"p4ss"}` {
				t.Errorf("the request itself was changed: %s", body)
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(reply))
		}))
		var log bytes.Buffer
		c := &RestClient{ctx: tflogtest.RootLogger(context.Background(), &log), HostURL: srv.URL,
			Transport: TransportREST, Client: srv.Client()}
		res := MikrotikItem{}
		err := c.SendRequest(crudUpdate, &URL{Path: "/ppp/secret/*1"}, MikrotikItem{"password": "p4ss"}, &res)
		srv.Close()
		if status == http.StatusOK && (err != nil || res["password"] != "p4ss") {
			t.Errorf("reply %v, error %v", res, err)
		}
		if strings.Contains(log.String(), "p4ss") || strings.Count(log.String(), maskedValue) != 2 {
			t.Errorf("status %d: the log is\n%s", status, log.String())
		}
	}
}

// RouterOS can repeat the value that it refuses, and the error is still the one of RouterOS.
func TestErrorHasNoSecret(t *testing.T) {
	refused := &routeros.DeviceError{Sentence: &proto.Sentence{Map: map[string]string{"message": `bad "p4 \"ss" for a`}}}
	err := maskError("/ppp/secret", MikrotikItem{"password": `p4 "ss`, "name": "bad"}, refused)
	if got := err.Error(); strings.Contains(got, "p4") || !strings.Contains(got, `bad "(sensitive)" for a`) {
		t.Errorf("the error is %s", got)
	}
	if device := new(routeros.DeviceError); !errors.As(err, &device) {
		t.Error("the error of RouterOS is gone")
	}
	for name, item := range map[string]MikrotikItem{"no secret": {"name": "bad "}, "a short one": {"password": "bad"}, "an empty one": {"password": ""}} {
		if got := maskError("/ppp/secret", item, refused); got != error(refused) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// One secret can begin with another one, in any order.
func TestHideSecrets(t *testing.T) {
	for _, secrets := range [][]string{{"abcd", "abcd1234"}, {"abcd1234", "abcd"}} {
		if got := hideSecrets("bad abcd1234, abcd and abc", append(secrets, "abc", "sens")...); got != "bad (sensitive), (sensitive) and abc" {
			t.Errorf("%v: %s", secrets, got)
		}
	}
}

// The error of a whole API request that repeats the secret.
func TestApiErrorHasNoSecret(t *testing.T) {
	local, remote := net.Pipe()
	defer func() { _ = local.Close() }()
	go func() {
		defer func() { _ = remote.Close() }()
		if _, err := proto.NewReader(remote).ReadSentence(); err != nil {
			return
		}
		w := proto.NewWriter(remote)
		for _, words := range [][]string{{"!trap", "=message=invalid value p4ss for argument password"}, {"!done"}} {
			w.BeginSentence()
			for _, word := range words {
				w.WriteWord(word)
			}
			_ = w.EndSentence()
		}
	}()
	client, err := routeros.NewClient(local)
	if err != nil {
		t.Fatal(err)
	}
	c := &ApiClient{ctx: t.Context(), Transport: TransportAPI, client: client, conn: local, timeout: 10 * time.Second}
	err = c.SendRequest(crudUpdate, &URL{Path: "/ppp/secret"}, MikrotikItem{"password": "p4ss"}, &MikrotikItem{})
	if err == nil || !strings.Contains(err.Error(), "invalid value (sensitive) for argument password") {
		t.Errorf("the error is %v", err)
	}
}

// The query of a REST request is in its URL, which the log and the errors have, and the one of a print in the body.
func TestRestQueryHasNoSecret(t *testing.T) {
	t.Setenv("TF_LOG", "DEBUG")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Query().Get("password") != "p4 ss" {
			t.Errorf("the request itself was changed: %s", r.URL)
		}
		if body, _ := io.ReadAll(r.Body); r.Method == http.MethodPost && string(body) != `{".query":["name=a,b","password=p4 ss"]}` {
			t.Errorf("the request itself was changed: %s", body)
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"d","error":400,"message":"m"}`))
	}))
	var log bytes.Buffer
	c := &RestClient{ctx: tflogtest.RootLogger(context.Background(), &log), HostURL: srv.URL,
		Transport: TransportREST, Client: srv.Client()}
	const masked = "/rest/ppp/secret?name=a%2Cb&password=(sensitive)"
	filter := []string{"name=a,b", "password=p4 ss"}

	_, refused := ReadItemsFiltered(filter, "/ppp/secret", c)
	_, printed := PrintItems("/ppp/secret", filter, nil, c)
	srv.Close()
	_, unreachable := ReadItemsFiltered(filter, "/ppp/secret", c)

	for name, err := range map[string]error{"refused": refused, "unreachable": unreachable} {
		if err == nil || !strings.Contains(err.Error(), srv.URL+masked) {
			t.Errorf("%s: error %v, want one with %s", name, err, masked)
		}
	}
	if printed == nil || !transportError(unreachable) {
		t.Errorf("print: %v; the masked error is no transport error: %v", printed, unreachable)
	}
	// The log is JSON, so the quotes of the body are escaped in it.
	if got := log.String(); strings.Contains(got, "p4") || strings.Count(got, "(sensitive)") != 3 ||
		!strings.Contains(got, `{\".query\":[\"name=a,b\",\"password=(sensitive)\"]}`) {
		t.Errorf("the log is\n%s", got)
	}
}

// The log of a whole API request, with the secret in the request and the reply.
func TestApiLogHasNoSecret(t *testing.T) {
	t.Setenv("TF_LOG", "DEBUG")
	local, remote := net.Pipe()
	defer local.Close()
	received := make(chan string, 1)
	go func() {
		defer remote.Close()
		sen, err := proto.NewReader(remote).ReadSentence()
		if err != nil {
			received <- err.Error()
			return
		}
		received <- sen.Map["password"] + sen.Map["other"]
		w := proto.NewWriter(remote)
		for _, words := range [][]string{{"!re", "=.id=*1", "=password=p4ss"}, {"!done"}} {
			w.BeginSentence()
			for _, word := range words {
				w.WriteWord(word)
			}
			_ = w.EndSentence()
		}
	}()
	client, err := routeros.NewClient(local)
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	c := &ApiClient{ctx: tflogtest.RootLogger(context.Background(), &log), Transport: TransportAPI, client: client, conn: local,
		timeout: 10 * time.Second}
	res := MikrotikItem{}
	err = c.SendRequest(crudUpdate, &URL{Path: "/ppp/secret"}, MikrotikItem{"password": "p4ss", "other": writeOnlyPlaceholder}, &res)
	if got := <-received; err != nil || got != "p4ss" || res["password"] != "p4ss" {
		t.Errorf("sent %q, reply %v, error %v", got, res, err)
	}
	if strings.Contains(log.String(), "p4ss") || strings.Count(log.String(), maskedValue) != 2 {
		t.Errorf("the log is\n%s", log.String())
	}
}

func TestDebugBody(t *testing.T) {
	for _, tt := range []struct {
		name, value string
		want        bool
	}{
		{"", "", false},
		{"TF_LOG", "INFO", false},
		{"TF_LOG", "off", false},
		{"TF_LOG", "debug", true},
		{"TF_LOG", "TRACE", true},
		{"TF_LOG", "JSON", true},
		{"TF_LOG", "1", true}, // TRACE for Terraform
		{"TF_LOG_PROVIDER", "DEBUG", true},
		{"TF_LOG_PROVIDER_ROUTEROS", "DEBUG", true},
		{"TF_ACC_LOG_PATH", "/tmp/x", true},
	} {
		for _, name := range debugLogVars {
			t.Setenv(name, "")
		}
		if tt.name != "" {
			t.Setenv(tt.name, tt.value)
		}
		var log bytes.Buffer
		called := false
		debugBody(tflogtest.RootLogger(context.Background(), &log), "body: ", func() string {
			called = true
			return "x"
		})
		if called != tt.want || strings.Contains(log.String(), "body: x") != tt.want {
			t.Errorf("%s=%s: masked %v, log %q, want %v", tt.name, tt.value, called, log.String(), tt.want)
		}
	}
}

// A redirect: the error has the URL that failed, not the one of the request, and no secret of its query.
func TestRestErrorAfterRedirect(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, gone.URL+"/other?"+r.URL.RawQuery, http.StatusFound)
	}))
	defer srv.Close()
	c := &RestClient{ctx: context.Background(), HostURL: srv.URL, Transport: TransportREST, Client: srv.Client()}
	_, err := ReadItemsFiltered([]string{"password=p4ss"}, "/ppp/secret", c)
	if want := gone.URL + "/other?password=(sensitive)"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error %v, want one with %s", err, want)
	}
}

// A login in hosturl has no effect, and its password is in no log and no error.
func TestHostURLWithPassword(t *testing.T) {
	t.Setenv("TF_LOG", "DEBUG")
	prev, prevSet := RouterOSVersion, routerOSVersionSet
	t.Cleanup(func() { RouterOSVersion, routerOSVersionSet = prev, prevSet })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "u" || password != "x" {
			t.Errorf("login %s %s, want the one of username and password", user, password)
		}
		_, _ = w.Write([]byte(`{"version":"7.25.3 (stable)"}`))
	}))
	host := strings.TrimPrefix(srv.URL, "http://")
	configure := func(hosturl string) (Client, string, string) {
		d := schema.TestResourceDataRaw(t, Provider().Schema, map[string]interface{}{"hosturl": hosturl, "username": "u", "password": "x"})
		var log bytes.Buffer
		c, diags := NewClient(tflogtest.RootLogger(context.Background(), &log), d)
		client, _ := c.(Client)
		return client, fmt.Sprint(diags), log.String()
	}
	c, errs, log := configure("http://admin:p4ss@" + host)
	if c == nil {
		t.Fatal(errs)
	}
	srv.Close()
	_, err := ReadItems(nil, "/ip/address", c)
	if err == nil || strings.Contains(err.Error()+errs+log, "p4ss") || strings.Contains(err.Error(), "admin") {
		t.Errorf("error %v, diagnostics %s, log\n%s", err, errs, log)
	}
	// A login a URL does not allow like that: the message has nothing of it. Without one it has the URL.
	for _, scheme := range []string{"", "http://", "https://", "api://", "apis://"} {
		for _, password := range []string{"p4%zzss", "p4^ss", "p4/ss", "1/p4ss", "#p4ss", "1#p4ss", "?p4ss", "1?p4ss", "p4[ss", "[p4ss", "p4 ss", "p4://ss"} {
			c, errs, log := configure(scheme + "admin:" + password + "@" + host)
			if c != nil || strings.Contains(errs+log, "p4") || strings.Contains(errs+log, "admin") || !strings.Contains(errs, "leave the login out") {
				t.Errorf("%s with %s: diagnostics %s, log %s", scheme, password, errs, log)
			}
		}
	}
	for _, hosturl := range []string{"http://router%zz", "https://", "https:///rest"} {
		if c, errs, _ := configure(hosturl); c != nil || !strings.Contains(errs, "'"+hosturl+"'") {
			t.Errorf("%s: diagnostics %s", hosturl, errs)
		}
	}
	for hosturl, want := range map[string]string{
		"router": "https://router", "router:8443": "https://router:8443", "192.0.2.1:8443": "https://192.0.2.1:8443",
		"[2001:db8::1]:8443": "https://[2001:db8::1]:8443", "http://router/a%40b": "http://router/a%40b",
		"apis://admin:p4ss@router": "apis://router", "admin:p4@ss@router": "https://router",
	} {
		if u, err := parseHostURL(hosturl); err != nil || u.String() != want {
			t.Errorf("%s: %v (%v), want %s", hosturl, u, err, want)
		}
	}
}

// The router is created in the same run, so its hosturl is not known in the plan. With routeros_version the
// provider makes no connection, and must not fail.
func TestUnknownHostURL(t *testing.T) {
	prev, prevSet := RouterOSVersion, routerOSVersionSet
	t.Cleanup(func() { RouterOSVersion, routerOSVersionSet = prev, prevSet })
	p := Provider()
	block := schema.InternalMap(p.Schema).CoreConfigSchema()
	values := map[string]cty.Value{}
	for name, ty := range block.ImpliedType().AttributeTypes() {
		values[name] = cty.NullVal(ty)
	}
	values["hosturl"] = cty.UnknownVal(cty.String)
	values["username"], values["password"] = cty.StringVal("u"), cty.StringVal("x")
	values["routeros_version"] = cty.StringVal("7.25.3")
	if diags := p.Configure(context.Background(), terraform.NewResourceConfigShimmed(cty.ObjectVal(values), block)); diags.HasError() {
		t.Error(diags)
	}
	if p.Meta() == nil {
		t.Error("no client")
	}
}

// The messages about an import and about a field the schema does not have.
func TestMessagesHaveNoSecret(t *testing.T) {
	staticTestSetVersion(t)
	secret := func(id string) MikrotikItem { return MikrotikItem{".id": id, "name": "a", "password": "p4ss"} }
	r := ResourcePPPSecret()
	for id, want := range map[string]string{"password=p4ss": "password=(sensitive)", "name=a": "name=a"} {
		for _, items := range [][]MikrotikItem{nil, {secret("*1"), secret("*2")}} {
			d := r.Data(nil)
			d.SetId(id)
			_, err := r.Importer.StateContext(context.Background(), d, &staticTestClient{transport: TransportREST, items: items})
			if err == nil || !strings.HasSuffix(err.Error(), want) {
				t.Errorf("import of %s with %d items: %v, want %s", id, len(items), err, want)
			}
		}
	}
	// Menus with dynamic items have an import of their own.
	dynamic := secret("*1")
	dynamic["dynamic"] = "true"
	for want, items := range map[string][]MikrotikItem{"no ": nil, "is dynamic": {dynamic}, "2 ": {secret("*1"), secret("*2")}} {
		d := r.Data(nil)
		d.SetId("password=p4ss")
		_, err := importStatic(r.Schema)(context.Background(), d, &staticTestClient{transport: TransportREST, items: items})
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "password=(sensitive)") || strings.Contains(err.Error(), "p4ss") {
			t.Errorf("import with %d items: %v", len(items), err)
		}
	}
	err := checkFoundItems([]MikrotikItem{{"name": "p4ss2"}}, "/snmp/community", "name", "p4ss")
	if err == nil || strings.Contains(err.Error(), "p4ss") {
		t.Errorf("another item found: %v", err)
	}

	t.Setenv("ROS_STRICT_SCHEMA", "")
	item := MikrotikItem{".id": "*1", "name": "a", "new-password": "p4ss", "new-field": "v4lue"}
	d := r.Data(nil)
	lost := MikrotikResourceDataToTerraform(item, r.Schema, d)
	ds := DatasourceIPAddresses()
	lost = append(lost, MikrotikResourceDataToTerraformDatasource(&[]MikrotikItem{item}, "addresses", ds.Schema, ds.Data(nil))...)
	if got := fmt.Sprint(lost); strings.Contains(got, "p4ss") || strings.Count(got, "(sensitive)") != 2 || strings.Count(got, "v4lue") != 2 {
		t.Errorf("warnings: %s", got)
	}
}

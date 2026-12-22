package routeros

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3"
	"github.com/go-routeros/routeros/v3/proto"
	"github.com/hashicorp/terraform-plugin-log/tflogtest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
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
		names := AttributeDrift(RouterOSVersion, path)
		if names == nil {
			names = map[string]string{}
		}
		if ts, ok := r.Schema[MetaTransformSet]; ok {
			for k, v := range loadTransformSet(ts.Default.(string), false) {
				names[k] = v
			}
		}
		var walk func(prefix string, s map[string]*schema.Schema)
		walk = func(prefix string, s map[string]*schema.Schema) {
			for attribute, attr := range s {
				if block, ok := attr.Elem.(*schema.Resource); ok {
					walk(prefix+attribute+".", block.Schema)
				}
				if !attr.Sensitive {
					continue
				}
				count++
				field := prefix + attribute
				if n, ok := names[field]; ok {
					field = n
				}
				if field = SnakeToKebab(field); !secretField(path, field) {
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

func TestSecretField(t *testing.T) {
	for _, tt := range []struct {
		path, field string
		want        bool
	}{
		{"/interface/wifi", "security.passphrase", true},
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
		{"/ip/ipsec/identity", "key", false}, // the name of a key
		{"/ip/ipsec/key/psk/print", "key", true},
		{"/user/ssh-keys", "key", true},
		{"/ip/dhcp-server/option", "value", false},
		{"/interface/wireguard", "public-key", false},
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
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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

// The query of a REST request is in its URL, which the log and the errors have, and the one of a print in the body.
func TestRestQueryHasNoSecret(t *testing.T) {
	t.Setenv("TF_LOG", "DEBUG")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Query().Get("password") != "p4 ss" {
			t.Errorf("the request itself was changed: %s", r.URL)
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
		received <- sen.Map["password"]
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
	err = c.SendRequest(crudUpdate, &URL{Path: "/ppp/secret"}, MikrotikItem{"password": "p4ss"}, &res)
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

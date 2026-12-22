package routeros

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	words := []string{"/ppp/secret/set", "=.id=*1", "=password=pa=ss word", "=!secret=", "?name=a", "=comment=password=x"}
	want := "/ppp/secret/set =.id=*1 =password=(sensitive) =!secret= ?name=a =comment=password=x"
	if got := maskWords("/ppp/secret", words); got != want {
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

package routeros

import (
	"reflect"
	"testing"
)

func TestApiCommandPath(t *testing.T) {
	ok := map[string]string{
		"/interface":                     "/interface",
		"/interface/":                    "/interface",
		"/interface/print":               "/interface",
		"/ip/firewall/address-list":      "/ip/firewall/address-list",
		"/ipv6/firewall/address-list/":   "/ipv6/firewall/address-list",
		"/interface/6to4":                "/interface/6to4",
		"/routing/ospf/neighbor/print/":  "/routing/ospf/neighbor",
		"/ip/dhcp-server/lease":          "/ip/dhcp-server/lease",
		"/system/resource":               "/system/resource",
		"/ip/hotspot/walled-garden/ip":   "/ip/hotspot/walled-garden/ip",
		"/interface/wireless/print/":     "/interface/wireless",
		"/certificate/scep-server/print": "/certificate/scep-server",
	}
	for in, want := range ok {
		got, err := apiCommandPath(in)
		if err != nil || got != want {
			t.Errorf("apiCommandPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}

	bad := []string{
		"",
		"/",
		"/print",
		"interface",
		"ip/address",
		"/ip address",
		"/ip/address print",
		"/ip/address/print/print",
		"/ip//address",
		"/IP/address",
		"/ip/address?type=x",
		"/ip/address/=disabled=yes",
		"/ip/address/-x",
		"/ip/address;/system/reboot",
	}
	for _, in := range bad {
		if got, err := apiCommandPath(in); err == nil {
			t.Errorf("apiCommandPath(%q) = %q, want an error", in, got)
		}
	}
}

func TestApiCommandWords(t *testing.T) {
	query, args, err := apiCommandWords([]interface{}{
		"count-only", "?list=blocklist", "=detail=", ".proplist=name,address", "?#|", "?-comment", "=from=*1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"list=blocklist", "#|", "-comment"}; !reflect.DeepEqual(query, want) {
		t.Errorf("query = %q, want %q", query, want)
	}
	want := MikrotikItem{"count-only": "", "detail": "", ".proplist": "name,address", "from": "*1"}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("args = %v, want %v", args, want)
	}

	query, args, err = apiCommandWords(nil)
	if err != nil || len(query) != 0 || len(args) != 0 {
		t.Errorf("apiCommandWords(nil) = %q, %v, %v; want nothing", query, args, err)
	}

	bad := [][]interface{}{
		{"?"},
		{""},
		{"="},
		{"file=x"},
		{"=file=x"},
		{"append"},
		{"follow"},
		{"follow-only"},
		{"interval=1s"},
		{".tag=1"},
		{"=.id=*1"},
		{"Count-only"},
		{"count only"},
		{"!done"},
		{"/system/reboot"},
		{"detail", "detail"},
	}
	for _, words := range bad {
		if q, a, err := apiCommandWords(words); err == nil {
			t.Errorf("apiCommandWords(%q) = %q, %v; want an error", words, q, a)
		}
	}
}

func TestRestRequestBody(t *testing.T) {
	b, err := restRequestBody(MikrotikItem{"name": "x"})
	if err != nil || string(b) != `{"name":"x"}` {
		t.Errorf("restRequestBody without .query = %s, %v", b, err)
	}

	b, err = restRequestBody(MikrotikItem{"count-only": "", restQueryKey: `["type=ether","#|"]`})
	if want := `{".query":["type=ether","#|"],"count-only":""}`; err != nil || string(b) != want {
		t.Errorf("restRequestBody = %s, %v; want %s", b, err, want)
	}

	if b, err = restRequestBody(MikrotikItem{restQueryKey: "type=ether"}); err == nil {
		t.Errorf("restRequestBody with a string .query = %s, want an error", b)
	}
}

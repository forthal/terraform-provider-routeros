package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeREST keeps items per menu and records the writes.
type fakeREST struct {
	mu     sync.Mutex
	board  string
	items  map[string][]map[string]string
	writes []string
}

func (f *fakeREST) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, p, _ := r.BasicAuth(); u != "tester" || p != "secret" {
		http.Error(w, "auth", http.StatusUnauthorized)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/rest")
	var body map[string]string
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch {
	case r.Method == http.MethodGet && path == "/system/resource":
		_ = json.NewEncoder(w).Encode(map[string]string{"board-name": f.board, "version": "7.25.3"})
	case r.Method == http.MethodGet:
		out := []map[string]string{}
		for _, it := range f.items[path] {
			if n := r.URL.Query().Get("name"); n == "" || it["name"] == n {
				out = append(out, it)
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	default:
		f.writes = append(f.writes, r.Method+" "+path+" "+body["name"]+body[".id"])
		switch {
		case r.Method == http.MethodPut:
			f.items[path] = append(f.items[path], body)
		case path == "/certificate/add":
			f.items["/certificate"] = append(f.items["/certificate"], body)
		case path == "/certificate/sign":
			for _, it := range f.items["/certificate"] {
				if it["name"] == body[".id"] {
					it["private-key"], it["fingerprint"] = "true", "ab"
				}
			}
		}
		_, _ = w.Write([]byte("{}"))
	}
}

func provisionFake(t *testing.T, f *fakeREST) error {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := &routerClient{base: srv.URL, http: srv.Client(), user: "tester", password: "secret"}
	return provisionHardware(context.Background(), c)
}

func TestProvisionHardware(t *testing.T) {
	marker := map[string]string{"name": testenvMarker}
	f := &fakeREST{board: "RBD53GR-5HacD2HnD", items: map[string][]map[string]string{"/certificate": {marker}}}
	if err := provisionFake(t, f); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /certificate/add ssl", "POST /certificate/sign ssl", "POST /ip/service/set www-ssl",
		"POST /ip/service/set api-ssl", "PUT /interface/bridge bridge", "PUT /ip/pool dhcp",
		"PUT /interface/wireguard wg1", "PUT /interface/list list"}
	if !slices.Equal(f.writes, want) {
		t.Errorf("writes:\n%s\nwant:\n%s", strings.Join(f.writes, "\n"), strings.Join(want, "\n"))
	}
	// Again: only the services, which are set anyway.
	f.writes = nil
	if err := provisionFake(t, f); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.writes, want[2:4]) {
		t.Errorf("second run writes: %v", f.writes)
	}
}

func TestProvisionHardwareRefuses(t *testing.T) {
	for name, f := range map[string]*fakeREST{
		"no marker": {board: "RBD53GR-5HacD2HnD", items: map[string][]map[string]string{}},
		"a CHR": {board: "CHR QEMU Standard PC", items: map[string][]map[string]string{
			"/certificate": {{"name": testenvMarker}}}},
	} {
		if err := provisionFake(t, f); err == nil || len(f.writes) > 0 {
			t.Errorf("%s: err %v, writes %v", name, err, f.writes)
		}
	}
}

func TestCmdProvisionHardwareAddress(t *testing.T) {
	for _, host := range []string{"", "8.8.8.8", "router.lan"} {
		t.Setenv("ROS_PROBE_HOST", host)
		if err := cmdProvisionHardware(context.Background()); err == nil || !strings.Contains(err.Error(), "private network") {
			t.Errorf("%q: %v", host, err)
		}
	}
}

// Only a refused connection (nothing on 443) lets provisioning fall back to
// plain HTTP; a timeout, a refused password or a TLS error does not.
func TestRefused(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	c := &routerClient{base: "https://" + addr, http: &http.Client{Timeout: 5 * time.Second}}
	err = c.call(context.Background(), http.MethodGet, c.base+"/rest/system/resource", nil, nil)
	if !refused(err) {
		t.Errorf("a closed port: %v is not refused", err)
	}
	for _, e := range []error{errors.New("GET -> 401: unauthorized"), context.DeadlineExceeded,
		errors.New("tls: handshake failure")} {
		if refused(e) {
			t.Errorf("%v counts as refused", e)
		}
	}
}

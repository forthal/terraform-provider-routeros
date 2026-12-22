package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeREST keeps items per menu and records the writes.
type fakeREST struct {
	mu            sync.Mutex
	board         string
	containerMode string // container of /system/device-mode
	shortFetch    bool   // /tool/fetch leaves a file one byte short
	items         map[string][]map[string]string
	writes        []string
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
		_ = json.NewEncoder(w).Encode(map[string]string{"board-name": f.board, "version": "7.25.3",
			"architecture-name": "arm64"})
	case r.Method == http.MethodGet && path == "/system/device-mode":
		_ = json.NewEncoder(w).Encode(map[string]string{"container": f.containerMode})
	case path == "/tool/fetch":
		// The router fetches the file from the host.
		f.writes = append(f.writes, "POST /tool/fetch "+body["dst-path"])
		res, err := http.Get(body["url"])
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		n, _ := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			http.Error(w, res.Status, http.StatusBadRequest)
			return
		}
		if f.shortFetch {
			n-- // a fetch that wrote less than it reported
		}
		file := map[string]string{"name": body["dst-path"], "size": strconv.FormatInt(n, 10)}
		f.items["/file"] = slices.DeleteFunc(f.items["/file"], func(it map[string]string) bool { return it["name"] == file["name"] })
		f.items["/file"] = append(f.items["/file"], file)
		_, _ = w.Write([]byte(`[{"status":"finished"}]`))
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

func provisionFake(t *testing.T, f *fakeREST, cacheDir string) error {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := &routerClient{base: srv.URL, http: srv.Client(), user: "tester", password: "secret"}
	return provisionHardware(context.Background(), c, "127.0.0.1", cacheDir)
}

func TestProvisionHardware(t *testing.T) {
	marker := map[string]string{"name": testenvMarker}
	f := &fakeREST{board: "RBD53GR-5HacD2HnD", items: map[string][]map[string]string{"/certificate": {marker}}}
	if err := provisionFake(t, f, t.TempDir()); err != nil {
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
	if err := provisionFake(t, f, t.TempDir()); err != nil {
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
		if err := provisionFake(t, f, t.TempDir()); err == nil || len(f.writes) > 0 {
			t.Errorf("%s: err %v, writes %v", name, err, f.writes)
		}
	}
}

func TestCmdProvisionHardwareAddress(t *testing.T) {
	for _, host := range []string{"", "8.8.8.8", "router.lan"} {
		t.Setenv("ROS_PROBE_HOST", host)
		if err := cmdProvisionHardware(context.Background(), &settings{cacheDir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "private network") {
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

// A router that can run containers gets the image: once, and again when its
// file has another size.
func TestProvisionHardwareContainer(t *testing.T) {
	reg := newFakeRegistry(t)
	reg.use(t)
	cache := t.TempDir()
	f := &fakeREST{board: "C53UiG+5HPaxD2HPaxD", containerMode: "yes", items: map[string][]map[string]string{
		"/certificate":    {{"name": testenvMarker}},
		"/system/package": {{"name": "container"}},
	}}
	fetch := "POST /tool/fetch " + containerFile()
	if err := provisionFake(t, f, cache); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.writes, fetch) {
		t.Fatalf("no fetch of the image: %v", f.writes)
	}
	st, err := os.Stat(containerImagePath(cache, imagePlatform{arch: "arm64"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.items["/file"][0]["size"]; got != strconv.FormatInt(st.Size(), 10) {
		t.Errorf("router has %s bytes, the cache %d", got, st.Size())
	}
	// Again: the router has it, and the image comes from the cache.
	f.writes, reg.requests = nil, 0
	if err := provisionFake(t, f, cache); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(f.writes, fetch) || reg.requests > 0 {
		t.Errorf("second run: writes %v, %d registry requests", f.writes, reg.requests)
	}
	// A file of another size (a fetch cut short), or of a size in another
	// form, is fetched again.
	for _, size := range []string{"10", "4.2MiB"} {
		f.items["/file"][0]["size"] = size
		f.writes = nil
		if err := provisionFake(t, f, cache); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(f.writes, fetch) || f.items["/file"][0]["size"] != strconv.FormatInt(st.Size(), 10) {
			t.Errorf("size %s: not fetched again: %v, %v", size, f.writes, f.items["/file"])
		}
	}
}

// A fetch that leaves another size on the router is an error.
func TestPutContainerImageChecksSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.tar")
	if err := os.WriteFile(path, []byte("an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeREST{shortFetch: true, items: map[string][]map[string]string{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := &routerClient{base: srv.URL, http: srv.Client(), user: "tester", password: "secret"}
	err := c.putContainerImage(context.Background(), path, "127.0.0.1:0", "127.0.0.1")
	if err == nil || !strings.Contains(err.Error(), "7 bytes") {
		t.Errorf("short file: %v", err)
	}
	f.shortFetch = false
	if err := c.putContainerImage(context.Background(), path, "127.0.0.1:0", "127.0.0.1"); err != nil {
		t.Errorf("good file: %v", err)
	}
}

// Without the package or device-mode container, no image; neither stops
// the provisioning.
func TestProvisionHardwareNoContainer(t *testing.T) {
	reg := containerRegistry
	containerRegistry = "http://127.0.0.1:1"
	t.Cleanup(func() { containerRegistry = reg })
	for name, f := range map[string]*fakeREST{
		"no package": {board: "RBD53GR-5HacD2HnD", containerMode: "yes", items: map[string][]map[string]string{
			"/certificate": {{"name": testenvMarker}}}},
		"device-mode off": {board: "C53UiG+5HPaxD2HPaxD", containerMode: "no", items: map[string][]map[string]string{
			"/certificate": {{"name": testenvMarker}}, "/system/package": {{"name": "container"}}}},
		"registry unreachable": {board: "C53UiG+5HPaxD2HPaxD", containerMode: "yes", items: map[string][]map[string]string{
			"/certificate": {{"name": testenvMarker}}, "/system/package": {{"name": "container"}}}},
	} {
		if err := provisionFake(t, f, t.TempDir()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		for _, w := range f.writes {
			if strings.Contains(w, "/tool/fetch") {
				t.Errorf("%s: %s", name, w)
			}
		}
	}
}

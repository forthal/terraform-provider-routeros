package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPickPortBase(t *testing.T) {
	allFree := func(int) bool { return true }

	a, err := pickPortBase("worktree-a", nil, allFree)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := pickPortBase("worktree-a", nil, allFree); again != a {
		t.Errorf("not stable: %d then %d", a, again)
	}
	if a < portMin || a+portBlock > portMin+portBlocks*portBlock || (a-portMin)%portBlock != 0 {
		t.Errorf("base %d outside the port range or not block-aligned", a)
	}

	// A block stored by another instance is skipped.
	if b, _ := pickPortBase("worktree-a", map[int]bool{a: true}, allFree); b != a+portBlock && b != portMin {
		t.Errorf("reserved block not skipped: got %d, base %d", b, a)
	}

	// A block with any port in use is skipped.
	busy := func(p int) bool { return p != a+3 }
	if b, _ := pickPortBase("worktree-a", nil, busy); b == a {
		t.Errorf("busy block %d chosen", a)
	}

	// No block free at all.
	if _, err := pickPortBase("x", nil, func(int) bool { return false }); err == nil {
		t.Error("want an error when no port is free")
	}
}

func TestQemuArgs(t *testing.T) {
	for _, tc := range []struct{ arch, accel, want string }{
		{"x86_64", "tcg", "qemu-system-x86_64 -M q35 -accel tcg,thread=multi -cpu max "},
		{"x86_64", "kvm", "qemu-system-x86_64 -M q35 -accel kvm -cpu host "},
		{"arm64", "tcg", "qemu-system-aarch64 -M virt -accel tcg,thread=multi -cpu cortex-a72 -drive if=pflash,format=raw,readonly=on,file=/fw/code.fd "},
	} {
		line := shellLine(qemuArgs(tc.arch, tc.accel, 21000, "/d", "/fw/code.fd"))
		if !strings.HasPrefix(line, tc.want) {
			t.Errorf("%s/%s: got %q, want prefix %q", tc.arch, tc.accel, line, tc.want)
		}
		if strings.Contains(line, "hvf") || strings.Contains(line, "0.0.0.0") {
			t.Errorf("%s/%s: forbidden option in %q", tc.arch, tc.accel, line)
		}
		// RouterOS names the cards in their order: ether3 is the E1000.
		ether3 := map[string]string{"x86_64": "e1000", "arm64": "virtio-net-pci"}[tc.arch]
		var cards []string
		for _, m := range regexp.MustCompile(`-device (\S+),netdev=n(\d)`).FindAllStringSubmatch(line, -1) {
			cards = append(cards, m[2]+" "+m[1])
		}
		if want := []string{"0 virtio-net-pci", "1 virtio-net-pci", "2 " + ether3, "3 virtio-net-pci"}; !slices.Equal(cards, want) {
			t.Errorf("%s/%s: NICs %q, want %q", tc.arch, tc.accel, cards, want)
		}
		for i, gp := range []string{"80", "443", "8728", "8729", "22"} {
			fwd := "hostfwd=tcp:127.0.0.1:" + []string{"21005", "21006", "21007", "21008", "21009"}[i] + "-:" + gp
			if !strings.Contains(line, fwd) {
				t.Errorf("%s/%s: missing %s", tc.arch, tc.accel, fwd)
			}
		}
		if n := strings.Count(line, "hostfwd="); n != 5 {
			t.Errorf("%s/%s: %d port forwards, want 5 (ether1 only)", tc.arch, tc.accel, n)
		}
	}
}

func TestShellLine(t *testing.T) {
	got := shellLine([]string{"qemu", "-a", "b c", "it's", "x,y=1", ""})
	want := `qemu -a 'b c' 'it'\''s' x,y=1 ''`
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestInstanceName(t *testing.T) {
	for in, want := range map[string]string{
		"feat/testenv": "feat-testenv",
		"a b":          "a-b",
		"ok-1.2_x":     "ok-1.2_x",
	} {
		if got, err := instanceName(in); err != nil || got != want {
			t.Errorf("instanceName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if got, err := instanceName(""); err != nil || got == "" {
		t.Errorf("default name: %q, %v", got, err)
	}
	if _, err := instanceName(".."); err == nil {
		t.Error("want an error for ..")
	}
}

func TestNormArch(t *testing.T) {
	for in, want := range map[string]string{"": "x86_64", "amd64": "x86_64", "aarch64": "arm64", "arm64": "arm64"} {
		if got, err := normArch(in); err != nil || got != want {
			t.Errorf("normArch(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := normArch("mips"); err == nil {
		t.Error("want an error for mips")
	}
}

func TestPickAccel(t *testing.T) {
	if a, _ := pickAccel("tcg", "x86_64"); a != "tcg" {
		t.Errorf("explicit tcg: %s", a)
	}
	if _, err := pickAccel("hvf", "arm64"); err == nil {
		t.Error("hvf must be rejected")
	}
	// A guest of another architecture than the host never gets KVM.
	other := "arm64"
	if hostArch() == "arm64" {
		other = "x86_64"
	}
	if a, _ := pickAccel("", other); a != "tcg" {
		t.Errorf("foreign guest: %s, want tcg", a)
	}
}

func TestWriteEnvPreRelease(t *testing.T) {
	var b bytes.Buffer
	writeEnv(&b, "7.26rc2", "x86_64", "", "", 21000)
	for _, line := range []string{"export ROS_VERSION=7.26\n", "export ROS_VERSION_FULL=7.26rc2\n"} {
		if !strings.Contains(b.String(), line) {
			t.Errorf("missing %q in:\n%s", line, b.String())
		}
	}
}

func TestWriteEnv(t *testing.T) {
	var b bytes.Buffer
	writeEnv(&b, "7.25.3", "arm64", "container", "testenv-busybox.tar", 21000)
	for _, line := range []string{
		"export ROS_HOSTURL=https://127.0.0.1:21001",
		"export ROS_USERNAME=admin",
		"export ROS_ARCH=arm64",
		"export ROS_DEVICE_MODE=container",
		"export ROS_TEST_CONTAINER_FILE=testenv-busybox.tar",
		"export ROS_PASSWORD=",
		"export ROS_VERSION=7.25.3",
		"export ROS_TEST_HTTP_PORT=21000",
		"export ROS_TEST_REST_PORT=21001",
		"export ROS_TEST_API_PORT=21002",
		"export ROS_TEST_APIS_PORT=21003",
	} {
		if !strings.Contains(b.String(), line+"\n") {
			t.Errorf("missing %q in:\n%s", line, b.String())
		}
	}
}

// fakeMikroTik serves the channel files and one image zip with its checksum.
func fakeMikroTik(t *testing.T, version, imgContent string, badSum bool) *httptest.Server {
	t.Helper()
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, _ := zw.Create("chr-" + version + ".img")
	w.Write([]byte(imgContent))
	zw.Close()
	sum := sha256.Sum256(zbuf.Bytes())
	hexSum := hex.EncodeToString(sum[:])
	if badSum {
		hexSum = strings.Repeat("0", 64)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/NEWESTa7.stable", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(version + " 1796645366\n"))
	})
	mux.HandleFunc("/"+version+"/chr-"+version+".img.zip", func(w http.ResponseWriter, _ *http.Request) {
		w.Write(zbuf.Bytes())
	})
	mux.HandleFunc("/"+version+"/chr-"+version+".img.zip.sha256", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(hexSum + "  chr-" + version + ".img.zip\n"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func withURLs(t *testing.T, url string) {
	oldU, oldD := upgradeURL, downloadURL
	upgradeURL, downloadURL = url, url
	t.Cleanup(func() { upgradeURL, downloadURL = oldU, oldD })
}

func TestResolveVersion(t *testing.T) {
	withURLs(t, fakeMikroTik(t, "7.25.3", "", false).URL)
	ctx := context.Background()

	if v, src, err := resolveVersion(ctx, &settings{}); err != nil || v != "7.25.3" || src != "channel stable" {
		t.Errorf("default channel: %q %q %v", v, src, err)
	}
	if v, _, err := resolveVersion(ctx, &settings{version: "7.26rc2", channel: "stable"}); err != nil || v != "7.26rc2" {
		t.Errorf("VERSION must win: %q %v", v, err)
	}
	for _, s := range []*settings{{version: "7.25;rm"}, {channel: "nightly"}} {
		if _, _, err := resolveVersion(ctx, s); err == nil {
			t.Errorf("want an error for %+v", *s)
		}
	}
}

func TestEnsureImage(t *testing.T) {
	ctx := context.Background()
	cache := t.TempDir()

	withURLs(t, fakeMikroTik(t, "7.99.1", "disk-bytes", false).URL)
	img, err := ensureImage(ctx, cache, "7.99.1", "x86_64")
	if err != nil {
		t.Fatal(err)
	}
	if img != filepath.Join(cache, "7.99.1", "chr-7.99.1.img") {
		t.Errorf("image path %s", img)
	}
	if b, _ := os.ReadFile(img); string(b) != "disk-bytes" {
		t.Errorf("image content %q", b)
	}
	if st, _ := os.Stat(img); st.Mode().Perm()&0o222 != 0 {
		t.Errorf("cached image is writable: %v", st.Mode())
	}
	// Second call: served from the cache, no network needed.
	withURLs(t, "http://127.0.0.1:1")
	if _, err := ensureImage(ctx, cache, "7.99.1", "x86_64"); err != nil {
		t.Errorf("cached image: %v", err)
	}

	// A checksum mismatch leaves no image behind.
	withURLs(t, fakeMikroTik(t, "7.99.2", "tampered", true).URL)
	if _, err := ensureImage(ctx, cache, "7.99.2", "x86_64"); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Errorf("want a sha256 mismatch, got %v", err)
	}
	if _, err := os.Stat(imagePath(cache, "7.99.2", "x86_64")); err == nil {
		t.Error("image extracted despite the mismatch")
	}
}

func TestProxyPairs(t *testing.T) {
	got := proxyPairs(21000)
	want := map[int]int{21000: 21005, 21001: 21006, 21002: 21007, 21003: 21008, 21004: 21009}
	if len(got) != len(want) {
		t.Fatalf("proxyPairs = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("proxyPairs[%d] = %d, want %d", k, got[k], v)
		}
	}
}

// TestSerialDialer checks that concurrent clients all get through, that a
// backend sees one connection setup at a time, and that data flows both ways.
func TestSerialDialer(t *testing.T) {
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	var mu sync.Mutex
	active, maxActive := 0, 0
	go func() {
		for {
			c, err := backend.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				mu.Lock()
				active++
				if active > maxActive {
					maxActive = active
				}
				mu.Unlock()
				line, _ := bufio.NewReader(c).ReadString('\n')
				time.Sleep(20 * time.Millisecond) // setup in progress
				mu.Lock()
				active--
				mu.Unlock()
				fmt.Fprintf(c, "echo %s", line)
			}(c)
		}
	}()

	front, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer front.Close()
	d := &serialDialer{hold: time.Second}
	go func() {
		for {
			c, err := front.Accept()
			if err != nil {
				return
			}
			go d.proxyConn(c, backend.Addr().String())
		}
	}()

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, err := net.Dial("tcp", front.Addr().String())
			if err != nil {
				errs <- err
				return
			}
			defer c.Close()
			fmt.Fprintf(c, "hello %d\n", i)
			got, err := bufio.NewReader(c).ReadString('\n')
			if err != nil || got != fmt.Sprintf("echo hello %d\n", i) {
				errs <- fmt.Errorf("client %d: got %q, %v", i, got, err)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if maxActive != 1 {
		t.Errorf("backend saw %d connection setups at once, want 1", maxActive)
	}
}

func TestParsePackages(t *testing.T) {
	for _, tc := range []struct {
		v    string
		set  bool
		want string
	}{
		{"", false, "container,wireless,user-manager,zerotier,iot,rose-storage,tr069-client"},
		{"none", true, ""},
		{"", true, ""},
		{"container, iot", true, "container,iot"},
		{"all", true, "all"},
	} {
		if got := strings.Join(parsePackages(tc.v, tc.set), ","); got != tc.want {
			t.Errorf("parsePackages(%q, %v) = %q, want %q", tc.v, tc.set, got, tc.want)
		}
	}
	for file, want := range map[string]string{
		"container-7.25.3.npk":          "container",
		"wifi-qcom-be-7.25.3-arm64.npk": "wifi-qcom-be",
		"user-manager-7.26rc2.npk":      "user-manager",
	} {
		version := "7.25.3"
		if strings.Contains(file, "rc2") {
			version = "7.26rc2"
		}
		if got := packageName(file, version); got != want {
			t.Errorf("packageName(%q) = %q, want %q", file, got, want)
		}
	}
	if got := packagesZip("7.25.3", "arm64"); got != "all_packages-arm64-7.25.3.zip" {
		t.Errorf("packagesZip arm64 = %q", got)
	}
	if got := packagesZip("7.25.3", "x86_64"); got != "all_packages-x86-7.25.3.zip" {
		t.Errorf("packagesZip x86_64 = %q", got)
	}
}

func TestStreamDiagnostics(t *testing.T) {
	out := []byte(`{"type":"version"}
{"type":"diagnostic","diagnostic":{"severity":"warning","summary":"Provider development overrides are in effect"}}
not json
{"type":"diagnostic","diagnostic":{"severity":"warning","summary":"Deprecated attribute","detail":"use x\nmore","range":{"filename":"main.tf"}}}
`)
	d := streamDiagnostics(out)
	if len(d) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(d), d)
	}
	if got, want := d[0].String(), "warning: Deprecated attribute (main.tf). use x"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCheckSummary(t *testing.T) {
	targets := []checkTarget{
		{version: "7.24.8", channels: []string{"long-term"}},
		{version: "7.26rc2", channels: []string{"testing", "development"}},
	}
	var buf bytes.Buffer
	err := printCheckSummary(&buf, targets, []checkResult{{plan: checkPlan{tests: 3}, pass: 3}, {plan: checkPlan{tests: 3}, pass: 2, fail: 1, failures: []string{"--- FAIL: TestAccX"}}})
	if err != nil {
		t.Errorf("a failure on testing/development failed the run: %v", err)
	}
	if !strings.Contains(buf.String(), "fail (allowed)") || !strings.Contains(buf.String(), "--- FAIL: TestAccX") {
		t.Errorf("summary:\n%s", buf.String())
	}
	buf.Reset()
	if err := printCheckSummary(&buf, targets[:1], []checkResult{{smoke: "FAILED"}}); err == nil {
		t.Errorf("a failed smoke test on long-term passed:\n%s", buf.String())
	}
	if !(checkTarget{version: "7.25.3"}).required() {
		t.Error("a pinned VERSION is not required")
	}
}

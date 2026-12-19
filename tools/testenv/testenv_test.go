package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		if n := strings.Count(line, "-device virtio-net-pci"); n != 4 {
			t.Errorf("%s/%s: %d NICs, want 4", tc.arch, tc.accel, n)
		}
		for i, gp := range []string{"80", "443", "8728", "8729", "22"} {
			fwd := "hostfwd=tcp:127.0.0.1:" + []string{"21000", "21001", "21002", "21003", "21004"}[i] + "-:" + gp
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
	writeEnv(&b, "7.26rc2", 21000)
	for _, line := range []string{"export ROS_VERSION=7.26\n", "export ROS_VERSION_FULL=7.26rc2\n"} {
		if !strings.Contains(b.String(), line) {
			t.Errorf("missing %q in:\n%s", line, b.String())
		}
	}
}

func TestWriteEnv(t *testing.T) {
	var b bytes.Buffer
	writeEnv(&b, "7.25.3", 21000)
	for _, line := range []string{
		"export ROS_HOSTURL=https://127.0.0.1:21001",
		"export ROS_USERNAME=admin",
		"export ROS_PASSWORD=",
		"export ROS_VERSION=7.25.3",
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

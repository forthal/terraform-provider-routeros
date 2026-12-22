package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func digestOf(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// fakeRegistry serves library/busybox as an index of four platforms, by its
// digest (indexDigest) and as latest,
// each one gzip layer, behind a token service as Docker Hub does.
type fakeRegistry struct {
	srv         *httptest.Server
	mu          sync.Mutex
	requests    int               // to /v2/
	blobs       map[string][]byte // digest -> content, manifests too
	types       map[string]string // digest -> media type
	index       []byte
	indexDigest string
	layers      map[string][]byte // platform (linux/arm64: the first one) -> uncompressed layer tar
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	r := &fakeRegistry{blobs: map[string][]byte{}, types: map[string]string{}, layers: map[string][]byte{}}
	var entries []map[string]any
	for _, p := range []imagePlatform{{"amd64", ""}, {"arm", "v6"}, {"arm", "v7"}, {"arm64", "v8"}} {
		var layer bytes.Buffer
		tw := tar.NewWriter(&layer)
		content := []byte("busybox for " + p.String())
		_ = tw.WriteHeader(&tar.Header{Name: "bin/busybox", Mode: 0o755, Size: int64(len(content))})
		_, _ = tw.Write(content)
		_ = tw.Close()
		r.layers[p.String()] = layer.Bytes()
		if first := (imagePlatform{arch: p.arch}).String(); r.layers[first] == nil {
			r.layers[first] = layer.Bytes() // the first of the architecture
		}
		var gz bytes.Buffer
		zw := gzip.NewWriter(&gz)
		_, _ = zw.Write(layer.Bytes())
		_ = zw.Close()
		config, _ := json.Marshal(map[string]any{"architecture": p.arch, "os": "linux",
			"rootfs": map[string]any{"type": "layers", "diff_ids": []string{digestOf(layer.Bytes())}}})
		manifest, _ := json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": mediaOCIManifest,
			"config": map[string]string{"mediaType": "application/vnd.oci.image.config.v1+json", "digest": digestOf(config)},
			"layers": []map[string]string{{"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip", "digest": digestOf(gz.Bytes())}}})
		r.blobs[digestOf(config)] = config
		r.blobs[digestOf(gz.Bytes())] = gz.Bytes()
		r.blobs[digestOf(manifest)] = manifest
		r.types[digestOf(manifest)] = mediaOCIManifest
		platform := map[string]string{"os": "linux", "architecture": p.arch}
		if p.variant != "" {
			platform["variant"] = p.variant
		}
		entries = append(entries, map[string]any{"mediaType": mediaOCIManifest, "digest": digestOf(manifest), "platform": platform})
	}
	r.index, _ = json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": mediaOCIIndex, "manifests": entries})
	r.indexDigest = digestOf(r.index)
	r.blobs[r.indexDigest] = r.index
	r.types[r.indexDigest] = mediaOCIIndex

	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Query().Get("scope") != "repository:library/busybox:pull" || req.URL.Query().Get("service") != "fake" {
			http.Error(w, "bad scope", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"token":"tok"}`))
	})
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.requests++
		r.mu.Unlock()
		if req.Header.Get("Authorization") != "Bearer tok" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(
				`Bearer realm="%s/token",service="fake",scope="repository:library/busybox:pull"`, r.srv.URL))
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		rest, ok := strings.CutPrefix(req.URL.Path, "/v2/library/busybox/")
		kind, ref, _ := strings.Cut(rest, "/")
		switch {
		case !ok:
			http.NotFound(w, req)
		case kind == "manifests" && ref == "latest":
			w.Header().Set("Content-Type", mediaOCIIndex)
			_, _ = w.Write(r.index)
		case r.blobs[ref] != nil && (kind == "blobs" || r.types[ref] != ""):
			if kind == "manifests" {
				w.Header().Set("Content-Type", r.types[ref])
			}
			_, _ = w.Write(r.blobs[ref])
		default:
			http.NotFound(w, req)
		}
	})
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	return r
}

// use makes ensureContainerImage pull from the fake registry until the test
// ends.
func (r *fakeRegistry) use(t *testing.T) {
	reg, digest, tag := containerRegistry, containerDigest, containerTag
	containerRegistry, containerDigest, containerTag = r.srv.URL, r.indexDigest, "1.0"
	t.Cleanup(func() { containerRegistry, containerDigest, containerTag = reg, digest, tag })
}

// readArchive returns the files of a tar.
func readArchive(t *testing.T, path string) map[string][]byte {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	files := map[string][]byte{}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			files[h.Name], _ = io.ReadAll(tr)
		}
	}
}

func TestPullOCIArchive(t *testing.T) {
	reg := newFakeRegistry(t)
	for _, arch := range []string{"x86_64", "arm64", "arm"} {
		p, err := containerPlatform(arch)
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(t.TempDir(), "image.tar")
		r := &registry{base: reg.srv.URL, repo: "library/busybox", client: reg.srv.Client()}
		if err := r.pull(context.Background(), "1.0", reg.indexDigest, p, dst); err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		files := readArchive(t, dst)
		// blob returns the file a descriptor names, checked against its
		// digest and size, as RouterOS 7.26 does.
		type desc struct {
			MediaType, Digest string
			Size              int
			Annotations       map[string]string
		}
		blob := func(d desc) []byte {
			b, ok := files["blobs/sha256/"+strings.TrimPrefix(d.Digest, "sha256:")]
			if !ok || digestOf(b) != d.Digest || len(b) != d.Size {
				t.Fatalf("%s: %+v names a blob of %d bytes, digest %s", arch, d, len(b), digestOf(b))
			}
			return b
		}
		var index struct{ Manifests []desc }
		if err := json.Unmarshal(files["index.json"], &index); err != nil || len(index.Manifests) != 1 ||
			index.Manifests[0].Annotations["org.opencontainers.image.ref.name"] != "busybox:1.0" {
			t.Fatalf("%s: index.json %s: %v", arch, files["index.json"], err)
		}
		if string(files["oci-layout"]) != `{"imageLayoutVersion":"1.0.0"}` {
			t.Errorf("%s: oci-layout %s", arch, files["oci-layout"])
		}
		var m struct {
			Config desc
			Layers []desc
		}
		if err := json.Unmarshal(blob(index.Manifests[0]), &m); err != nil || len(m.Layers) != 1 {
			t.Fatalf("%s: manifest: %v, %+v", arch, err, m)
		}
		var config struct{ Architecture string }
		if err := json.Unmarshal(blob(m.Config), &config); err != nil || config.Architecture != p.arch {
			t.Errorf("%s: config of %q: %v", arch, config.Architecture, err)
		}
		// The layer is the uncompressed tar of the platform: arm/v7, not v6.
		if !bytes.Equal(blob(m.Layers[0]), reg.layers[p.String()]) || m.Layers[0].MediaType != mediaOCILayer {
			t.Errorf("%s: layer of another platform or compressed: %+v", arch, m.Layers[0])
		}
		if len(files) != 5 {
			t.Errorf("%s: %d files, want 3 blobs, index.json and oci-layout", arch, len(files))
		}
	}
}

// amd64Manifest returns the digest and manifest of the amd64 image.
func (r *fakeRegistry) amd64Manifest(t *testing.T) (string, manifest) {
	var index manifest
	if err := json.Unmarshal(r.index, &index); err != nil {
		t.Fatal(err)
	}
	for _, d := range index.Manifests {
		if d.Platform.Architecture == "amd64" {
			var m manifest
			if err := json.Unmarshal(r.blobs[d.Digest], &m); err != nil {
				t.Fatal(err)
			}
			return d.Digest, m
		}
	}
	t.Fatal("no amd64 image")
	return "", manifest{}
}

func TestPullChecksDigests(t *testing.T) {
	for name, alter := range map[string]func(r *fakeRegistry, digest string, m manifest){
		"index": func(r *fakeRegistry, digest string, m manifest) {
			r.blobs[r.indexDigest] = append(r.blobs[r.indexDigest], ' ')
		},
		"manifest": func(r *fakeRegistry, digest string, m manifest) { r.blobs[digest] = append(r.blobs[digest], ' ') },
		"config": func(r *fakeRegistry, digest string, m manifest) {
			r.blobs[m.Config.Digest] = append(r.blobs[m.Config.Digest], ' ')
		},
		"layer": func(r *fakeRegistry, digest string, m manifest) {
			var gz bytes.Buffer
			zw := gzip.NewWriter(&gz)
			_, _ = zw.Write([]byte("another layer"))
			_ = zw.Close()
			r.blobs[m.Layers[0].Digest] = gz.Bytes()
		},
	} {
		reg := newFakeRegistry(t)
		digest, m := reg.amd64Manifest(t)
		alter(reg, digest, m)
		r := &registry{base: reg.srv.URL, repo: "library/busybox", client: reg.srv.Client()}
		err := r.pull(context.Background(), "1.0", reg.indexDigest, imagePlatform{arch: "amd64"}, filepath.Join(t.TempDir(), "image.tar"))
		if err == nil || !strings.Contains(err.Error(), "digest") {
			t.Errorf("%s altered: %v", name, err)
		}
	}
	reg := newFakeRegistry(t)
	r := &registry{base: reg.srv.URL, repo: "library/busybox", client: reg.srv.Client()}
	if err := r.pull(context.Background(), "1.0", reg.indexDigest, imagePlatform{arch: "riscv64"},
		filepath.Join(t.TempDir(), "image.tar")); err == nil || !strings.Contains(err.Error(), "no image for") {
		t.Errorf("unknown platform: %v", err)
	}
	if err := r.pull(context.Background(), "1.0", "latest", imagePlatform{arch: "amd64"},
		filepath.Join(t.TempDir(), "image.tar")); err == nil || !strings.Contains(err.Error(), "pinned") {
		t.Errorf("a tag instead of a digest: %v", err)
	}
}

func TestEnsureContainerImageCaches(t *testing.T) {
	reg := newFakeRegistry(t)
	reg.use(t)
	cache := t.TempDir()
	path, err := ensureContainerImage(context.Background(), cache, "x86_64")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(cache, "containers", "busybox-1.0-"+strings.TrimPrefix(reg.indexDigest, "sha256:")[:12]+"-amd64-oci.tar")
	if path != want {
		t.Errorf("path %s, want %s", path, want)
	}
	reg.requests = 0
	if _, err := ensureContainerImage(context.Background(), cache, "x86_64"); err != nil || reg.requests != 0 {
		t.Errorf("cached image: %v, %d requests", err, reg.requests)
	}
	if _, err := ensureContainerImage(context.Background(), cache, "mipsbe"); err == nil {
		t.Error("mipsbe: no error")
	}
	if left, _ := filepath.Glob(filepath.Join(cache, "containers", "*.part")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestParseChallenge(t *testing.T) {
	got := parseChallenge(`realm="https://auth.docker.io/token",service="registry.docker.io",scope="repository:a/b:pull,push", x=y`)
	want := map[string]string{"realm": "https://auth.docker.io/token", "service": "registry.docker.io",
		"scope": "repository:a/b:pull,push", "x": "y"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

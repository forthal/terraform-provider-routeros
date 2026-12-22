package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The image of TestAccContainerTest_basic, downloaded by the host and
// imported by the router with /container add file=..., so the test needs no
// internet on the router. It is pinned by the digest of its index, cached
// next to the CHR images under that digest and put on the router as
// containerFile(); testenv env then exports ROS_TEST_CONTAINER_FILE.

// Overridden in tests.
var (
	containerRegistry = "https://registry-1.docker.io"
	containerRepo     = "library/busybox"
	// containerTag names the image in the archive (RouterOS shows it as
	// tag); containerDigest, the digest of its index, is what is pulled.
	containerTag    = "1.38.0"
	containerDigest = "sha256:850f8d5ddea5167d5818f023fbbf809d9dcffc9d3c844e597e26b27b401ab7d5"
)

// shortDigest is the first 12 hex digits of containerDigest.
func shortDigest() string {
	d := strings.TrimPrefix(containerDigest, "sha256:")
	if len(d) > 12 {
		d = d[:12]
	}
	return d
}

// containerFormat is part of both file names, so that a cache or a router with
// the image in the docker save layout of before gets the new archive.
const containerFormat = "oci"

// containerFile is the name of the image on the router: another pinned image
// gets another name, so a router never keeps an old one under the new name.
func containerFile() string {
	return "testenv-" + filepath.Base(containerRepo) + "-" + shortDigest() + "-" + containerFormat + ".tar"
}

// imagePlatform is an OCI platform: architecture and variant (empty: any).
type imagePlatform struct{ arch, variant string }

// containerPlatform maps a RouterOS architecture (ARCH of testenv, or
// architecture-name of /system/resource) to the image platform. RouterOS
// runs containers on arm, arm64 and x86 only.
func containerPlatform(arch string) (imagePlatform, error) {
	switch arch {
	case "x86_64", "x86":
		return imagePlatform{arch: "amd64"}, nil
	case "arm64":
		return imagePlatform{arch: "arm64"}, nil
	case "arm":
		return imagePlatform{arch: "arm", variant: "v7"}, nil
	}
	return imagePlatform{}, fmt.Errorf("no container image for architecture %q", arch)
}

func (p imagePlatform) String() string {
	if p.variant == "" {
		return "linux/" + p.arch
	}
	return "linux/" + p.arch + "/" + p.variant
}

// containerImagePath is where the image of a platform is cached.
func containerImagePath(cacheDir string, p imagePlatform) string {
	name := strings.ReplaceAll(strings.TrimPrefix(p.String(), "linux/"), "/", "-")
	return filepath.Join(cacheDir, "containers",
		filepath.Base(containerRepo)+"-"+containerTag+"-"+shortDigest()+"-"+name+"-"+containerFormat+".tar")
}

// ensureContainerImage returns the cached image of the router's
// architecture, downloading it first if it is not cached. A cached image is
// used as it is, so a host without internet can still provision a router.
func ensureContainerImage(ctx context.Context, cacheDir, arch string) (string, error) {
	p, err := containerPlatform(arch)
	if err != nil {
		return "", err
	}
	path := containerImagePath(cacheDir, p)
	if _, err := os.Stat(path); err == nil {
		logf("Container image: %s (cached)", path)
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	part, err := tempPath(path)
	if err != nil {
		return "", err
	}
	defer os.Remove(part) // no-op after the rename
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	reg := &registry{base: containerRegistry, repo: containerRepo, client: httpClient}
	if err := reg.pull(ctx, containerTag, containerDigest, p, part); err != nil {
		return "", fmt.Errorf("container image %s:%s@%s (%s): %w", containerRepo, containerTag, containerDigest, p, err)
	}
	if err := os.Chmod(part, 0o444); err != nil {
		return "", err
	}
	if err := os.Rename(part, path); err != nil {
		return "", err
	}
	logf("Container image: %s", path)
	return path, nil
}

// Media types of manifests a registry may answer with.
const (
	mediaOCIIndex     = "application/vnd.oci.image.index.v1+json"
	mediaOCIManifest  = "application/vnd.oci.image.manifest.v1+json"
	mediaDockerList   = "application/vnd.docker.distribution.manifest.list.v2+json"
	mediaDockerManif  = "application/vnd.docker.distribution.manifest.v2+json"
	manifestAcceptAll = mediaOCIIndex + ", " + mediaDockerList + ", " + mediaOCIManifest + ", " + mediaDockerManif
)

// registry pulls one repository over the Docker Registry HTTP API v2 (the OCI
// distribution API), anonymously: a 401 answer names the token service, whose
// token the following requests carry.
type registry struct {
	base   string // https://registry-1.docker.io
	repo   string // library/busybox
	client *http.Client
	token  string
}

type descriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Platform  *struct {
		OS           string `json:"os"`
		Architecture string `json:"architecture"`
		Variant      string `json:"variant"`
	} `json:"platform"`
}

type manifest struct {
	MediaType string       `json:"mediaType"`
	Manifests []descriptor `json:"manifests"` // an index
	Config    descriptor   `json:"config"`    // an image manifest
	Layers    []descriptor `json:"layers"`
}

// pull writes the image of the platform from the index (or manifest) with
// that digest to dst as a tar of an OCI layout, which /container add file=...
// imports, named tag there.
func (r *registry) pull(ctx context.Context, tag, digest string, p imagePlatform, dst string) error {
	if !strings.HasPrefix(digest, "sha256:") {
		return fmt.Errorf("%q: the image is pinned by a sha256 digest", digest)
	}
	m, err := r.manifest(ctx, digest, p)
	if err != nil {
		return err
	}
	configJSON, err := r.blobBytes(ctx, m.Config.Digest)
	if err != nil {
		return err
	}
	var config struct {
		Architecture string `json:"architecture"`
		RootFS       struct {
			DiffIDs []string `json:"diff_ids"`
		} `json:"rootfs"`
	}
	if err := json.Unmarshal(configJSON, &config); err != nil {
		return fmt.Errorf("config %s: %w", m.Config.Digest, err)
	}
	if config.Architecture != p.arch {
		return fmt.Errorf("config %s is for %s, not %s", m.Config.Digest, config.Architecture, p.arch)
	}
	if len(config.RootFS.DiffIDs) != len(m.Layers) {
		return fmt.Errorf("config %s has %d layers, the manifest %d", m.Config.Digest,
			len(config.RootFS.DiffIDs), len(m.Layers))
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dst), "layers-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	layers := make([]string, len(m.Layers))
	for i, l := range m.Layers {
		layers[i] = filepath.Join(tmp, fmt.Sprintf("%d.tar", i))
		if err := r.layer(ctx, l, config.RootFS.DiffIDs[i], layers[i]); err != nil {
			return err
		}
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	repoTag := strings.TrimPrefix(r.repo, "library/") + ":" + tag
	err = writeOCIArchive(out, repoTag, configJSON, config.RootFS.DiffIDs, layers)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// manifest returns the image manifest of ref for the platform: from the
// index when ref names one.
func (r *registry) manifest(ctx context.Context, ref string, p imagePlatform) (*manifest, error) {
	for range 2 {
		body, mediaType, err := r.manifestBytes(ctx, ref)
		if err != nil {
			return nil, err
		}
		var m manifest
		if err := json.Unmarshal(body, &m); err != nil {
			return nil, fmt.Errorf("manifest %s: %w", ref, err)
		}
		if m.MediaType == "" {
			m.MediaType = mediaType
		}
		switch m.MediaType {
		case mediaOCIManifest, mediaDockerManif:
			return &m, nil
		case mediaOCIIndex, mediaDockerList:
		default:
			return nil, fmt.Errorf("manifest %s: unsupported media type %q", ref, m.MediaType)
		}
		ref = ""
		for _, d := range m.Manifests {
			if d.Platform != nil && d.Platform.OS == "linux" && d.Platform.Architecture == p.arch &&
				(p.variant == "" || d.Platform.Variant == p.variant) {
				ref = d.Digest
				break
			}
		}
		if ref == "" {
			return nil, fmt.Errorf("no image for %s", p)
		}
	}
	return nil, errors.New("an index points to another index")
}

func (r *registry) manifestBytes(ctx context.Context, ref string) ([]byte, string, error) {
	res, err := r.get(ctx, "/manifests/"+ref, manifestAcceptAll)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, "", err
	}
	if strings.HasPrefix(ref, "sha256:") {
		if err := checkDigest(ref, body); err != nil {
			return nil, "", err
		}
	}
	mediaType, _, _ := strings.Cut(res.Header.Get("Content-Type"), ";")
	return body, strings.TrimSpace(mediaType), nil
}

func (r *registry) blobBytes(ctx context.Context, digest string) ([]byte, error) {
	res, err := r.get(ctx, "/blobs/"+digest, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return body, checkDigest(digest, body)
}

// layer writes the uncompressed layer to dst and checks both its digest (of
// the blob) and its diff ID (of the uncompressed tar).
func (r *registry) layer(ctx context.Context, l descriptor, diffID string, dst string) error {
	if !strings.HasPrefix(l.Digest, "sha256:") || !strings.HasPrefix(diffID, "sha256:") {
		return fmt.Errorf("layer %s: only sha256 digests are supported", l.Digest)
	}
	res, err := r.get(ctx, "/blobs/"+l.Digest, "")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	blobHash := sha256.New()
	blob := io.TeeReader(res.Body, blobHash)
	in := blob
	switch {
	case strings.HasSuffix(l.MediaType, ".tar.gzip") || strings.HasSuffix(l.MediaType, ".tar+gzip"):
		zr, err := gzip.NewReader(in)
		if err != nil {
			return fmt.Errorf("layer %s: %w", l.Digest, err)
		}
		defer zr.Close()
		in = zr
	case strings.HasSuffix(l.MediaType, ".tar"):
	default:
		return fmt.Errorf("layer %s: unsupported media type %q", l.Digest, l.MediaType)
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	tarHash := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, tarHash), in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("layer %s: %w", l.Digest, err)
	}
	// The rest of the blob (gzip may stop before its end) counts for the digest.
	if _, err := io.Copy(io.Discard, blob); err != nil {
		return err
	}
	if got := "sha256:" + hex.EncodeToString(blobHash.Sum(nil)); got != l.Digest {
		return fmt.Errorf("layer %s: digest %s", l.Digest, got)
	}
	if got := "sha256:" + hex.EncodeToString(tarHash.Sum(nil)); got != diffID {
		return fmt.Errorf("layer %s: diff ID %s, want %s", l.Digest, got, diffID)
	}
	return nil
}

func checkDigest(digest string, body []byte) error {
	if !strings.HasPrefix(digest, "sha256:") {
		return fmt.Errorf("%s: only sha256 digests are supported", digest)
	}
	sum := sha256.Sum256(body)
	if got := "sha256:" + hex.EncodeToString(sum[:]); got != digest {
		return fmt.Errorf("%s: content has digest %s", digest, got)
	}
	return nil
}

// get sends a GET to /v2/<repo><path>, fetching a token when the registry
// asks for one.
func (r *registry) get(ctx context.Context, path, accept string) (*http.Response, error) {
	u := r.base + "/v2/" + r.repo + path
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if r.token != "" {
			req.Header.Set("Authorization", "Bearer "+r.token)
		}
		res, err := r.client.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusOK {
			return res, nil
		}
		challenge := res.Header.Get("WWW-Authenticate")
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized || attempt > 0 || challenge == "" {
			return nil, fmt.Errorf("GET %s: %s %s", u, res.Status, strings.TrimSpace(string(msg)))
		}
		if r.token, err = r.fetchToken(ctx, challenge); err != nil {
			return nil, err
		}
	}
}

// fetchToken gets an anonymous pull token from the service a challenge
// (Bearer realm="...",service="...",scope="...") names.
func (r *registry) fetchToken(ctx context.Context, challenge string) (string, error) {
	scheme, params, _ := strings.Cut(challenge, " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return "", fmt.Errorf("unsupported authentication %q", challenge)
	}
	p := parseChallenge(params)
	if p["realm"] == "" {
		return "", fmt.Errorf("no realm in %q", challenge)
	}
	q := url.Values{}
	if p["service"] != "" {
		q.Set("service", p["service"])
	}
	scope := p["scope"]
	if scope == "" {
		scope = "repository:" + r.repo + ":pull"
	}
	q.Set("scope", scope)
	sep := "?"
	if strings.Contains(p["realm"], "?") {
		sep = "&"
	}
	body, err := httpGet(ctx, p["realm"]+sep+q.Encode(), time.Minute)
	if err != nil {
		return "", err
	}
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &t); err != nil {
		return "", fmt.Errorf("token from %s: %w", p["realm"], err)
	}
	if t.Token == "" {
		t.Token = t.AccessToken
	}
	if t.Token == "" {
		return "", fmt.Errorf("no token from %s", p["realm"])
	}
	return t.Token, nil
}

// parseChallenge reads the key="value" pairs of a WWW-Authenticate header; a
// quoted value may hold commas (scope="repository:a:pull,push").
func parseChallenge(s string) map[string]string {
	out := map[string]string{}
	for s = strings.TrimSpace(s); s != ""; {
		key, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		key = strings.ToLower(strings.TrimSpace(key))
		var val string
		if strings.HasPrefix(rest, `"`) {
			end := strings.Index(rest[1:], `"`)
			if end < 0 {
				val, rest = rest[1:], ""
			} else {
				val, rest = rest[1:1+end], rest[2+end:]
			}
		} else {
			val, rest, _ = strings.Cut(rest, ",")
			rest = "," + rest
		}
		out[key] = strings.TrimSpace(val)
		_, rest, _ = strings.Cut(rest, ",")
		s = strings.TrimSpace(rest)
	}
	return out
}

// Media types of the image the archive holds.
const (
	mediaOCIConfig = "application/vnd.oci.image.config.v1+json"
	mediaOCILayer  = "application/vnd.oci.image.layer.v1.tar"
)

// writeOCIArchive writes an image as a tar of an OCI layout: index.json,
// oci-layout and blobs/sha256/<digest>, with a manifest of its own, as the
// layers are uncompressed tars (their diff ID is their digest). 7.24, 7.25
// and 7.26 import it; 7.26 refuses the older layout of docker save, whose
// layer directory is not the digest of the layer ("layer digest mismatch").
// probeImage in tools/schema_changes writes the same layout.
func writeOCIArchive(w io.Writer, repoTag string, configJSON []byte, diffIDs, layers []string) error {
	tw := tar.NewWriter(w)
	written := map[string]bool{}
	add := func(name string, size int64, body io.Reader) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: size, ModTime: time.Unix(0, 0),
			Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}); err != nil {
			return err
		}
		_, err := io.Copy(tw, body)
		return err
	}
	blob := func(digest string, size int64, body io.Reader) error {
		if written[digest] { // two layers with the same content
			return nil
		}
		written[digest] = true
		return add("blobs/sha256/"+strings.TrimPrefix(digest, "sha256:"), size, body)
	}
	// jsonBlob adds b as a blob and returns its descriptor.
	jsonBlob := func(mediaType string, b []byte) (map[string]any, error) {
		sum := sha256.Sum256(b)
		digest := "sha256:" + hex.EncodeToString(sum[:])
		return map[string]any{"mediaType": mediaType, "digest": digest, "size": len(b)},
			blob(digest, int64(len(b)), bytes.NewReader(b))
	}

	layerDescs := make([]map[string]any, len(layers))
	for i, path := range layers {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		st, err := f.Stat()
		if err == nil {
			layerDescs[i] = map[string]any{"mediaType": mediaOCILayer, "digest": diffIDs[i], "size": st.Size()}
			err = blob(diffIDs[i], st.Size(), f)
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	config, err := jsonBlob(mediaOCIConfig, configJSON)
	if err != nil {
		return err
	}
	js, err := json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": mediaOCIManifest,
		"config": config, "layers": layerDescs})
	if err != nil {
		return err
	}
	image, err := jsonBlob(mediaOCIManifest, js)
	if err != nil {
		return err
	}
	image["annotations"] = map[string]string{"org.opencontainers.image.ref.name": repoTag}
	if js, err = json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": mediaOCIIndex,
		"manifests": []any{image}}); err != nil {
		return err
	}
	if err := add("index.json", int64(len(js)), bytes.NewReader(js)); err != nil {
		return err
	}
	const layout = `{"imageLayoutVersion":"1.0.0"}`
	if err := add("oci-layout", int64(len(layout)), strings.NewReader(layout)); err != nil {
		return err
	}
	return tw.Close()
}

// putContainerImage has the router fetch the image at path as
// containerFile(), unless it has a file of that name and size already, and
// checks the size of the file the router then has. A size RouterOS reports in
// another form counts as another size.
func (c *routerClient) putContainerImage(ctx context.Context, path, listen, hostAddr string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	name := containerFile()
	if size, err := c.fileSize(ctx, name); err == nil && size == st.Size() {
		logf("  %s is on the router already", name)
		return nil
	}
	logf("  the router fetches %s from %s", name, hostAddr)
	if err := c.fetchFiles(ctx, listen, hostAddr, map[string]string{name: path}); err != nil {
		return err
	}
	size, err := c.fileSize(ctx, name)
	if err != nil {
		return err
	}
	if size != st.Size() {
		return fmt.Errorf("the router has %d bytes of %s, the host %d", size, name, st.Size())
	}
	return nil
}

// fileSize returns the size of a file on the router.
func (c *routerClient) fileSize(ctx context.Context, name string) (int64, error) {
	var have []map[string]string
	if err := c.call(ctx, http.MethodGet, c.base+"/rest/file?name="+url.QueryEscape(name), nil, &have); err != nil {
		return 0, err
	}
	if len(have) != 1 {
		return 0, fmt.Errorf("no file %s on the router", name)
	}
	size, err := strconv.ParseInt(have[0]["size"], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("size of %s: %q", name, have[0]["size"])
	}
	return size, nil
}

// provisionHardwareContainer puts the container image on a real router that
// can run containers (the container package, device-mode container=yes).
// It reports whether the router has the image.
func (c *routerClient) provisionHardwareContainer(ctx context.Context, cacheDir, arch, routerHost string) (bool, error) {
	if has, err := c.has(ctx, "/system/package", "container"); err != nil || !has {
		logf("No container image: the router has no container package")
		return false, err
	}
	var mode map[string]string
	if err := c.call(ctx, http.MethodGet, c.base+"/rest/system/device-mode", nil, &mode); err != nil {
		return false, err
	}
	if mode["container"] != "true" && mode["container"] != "yes" {
		logf("No container image: device-mode container is off")
		return false, nil
	}
	path, err := ensureContainerImage(ctx, cacheDir, arch)
	if err != nil {
		return false, err
	}
	hostAddr, err := localAddrTo(routerHost)
	if err != nil {
		return false, err
	}
	if err := c.putContainerImage(ctx, path, net.JoinHostPort(hostAddr, "0"), hostAddr); err != nil {
		return false, err
	}
	return true, nil
}

// localAddrTo returns the host's address on the route to host: the address a
// router on the same network reaches the host at. No packet is sent.
func localAddrTo(host string) (string, error) {
	conn, err := net.Dial("udp", net.JoinHostPort(host, "9"))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

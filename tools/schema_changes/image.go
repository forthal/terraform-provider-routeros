package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// probeImage is a container image of the probe's own, so that the probe
// needs no archive from testenv and no network: an OCI layout (index.json,
// blobs/sha256/<digest>) with one layer of one text file. 7.26 refuses the
// older layout of docker save, whose layer directory is not the digest of
// the layer ("layer digest mismatch"), though its config names the
// architecture and os; 7.24 takes either. RouterOS does not check the
// architecture of an image (7.24 and 7.26 import this one, whose config has
// os but no architecture), so one image does for a CHR and an ARM router.
// A tar of text files is text and NUL bytes only, which /file add
// contents= writes as given. The tag is what RouterOS shows as the
// container's tag.
func probeImage(tag string) string {
	digest := func(b []byte) string {
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:])
	}
	mustJSON := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		return b
	}
	layer := tarOf([][2]string{{"t012", "t012\n"}})
	config := mustJSON(map[string]any{"os": "linux", "config": map[string]any{"Cmd": []string{"/t012"}},
		"rootfs": map[string]any{"type": "layers", "diff_ids": []string{"sha256:" + digest(layer)}}})
	manifest := mustJSON(map[string]any{"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
		"config": map[string]any{"mediaType": "application/vnd.oci.image.config.v1+json",
			"digest": "sha256:" + digest(config), "size": len(config)},
		"layers": []any{map[string]any{"mediaType": "application/vnd.oci.image.layer.v1.tar",
			"digest": "sha256:" + digest(layer), "size": len(layer)}}})
	index := mustJSON(map[string]any{"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json",
		"manifests": []any{map[string]any{"mediaType": "application/vnd.oci.image.manifest.v1+json",
			"digest": "sha256:" + digest(manifest), "size": len(manifest),
			"annotations": map[string]string{"org.opencontainers.image.ref.name": tag}}}})
	return string(tarOf([][2]string{
		{"blobs/sha256/" + digest(layer), string(layer)},
		{"blobs/sha256/" + digest(config), string(config)},
		{"blobs/sha256/" + digest(manifest), string(manifest)},
		{"index.json", string(index)},
		{"oci-layout", `{"imageLayoutVersion":"1.0.0"}`},
	}))
}

// tarOf is a ustar archive of regular files (name, contents).
func tarOf(files [][2]string) []byte {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range files {
		h := &tar.Header{Name: f[0], Mode: 0o644, Size: int64(len(f[1])), Typeflag: tar.TypeReg,
			ModTime: time.Unix(0, 0), Format: tar.FormatUSTAR}
		if err := w.WriteHeader(h); err != nil {
			panic(err)
		}
		if _, err := w.Write([]byte(f[1])); err != nil {
			panic(err)
		}
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	return b.Bytes()
}

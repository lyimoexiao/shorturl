package plugin

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func buildTestPackage(t *testing.T, manifest Manifest, wasm []byte) []byte {
	t.Helper()
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, data := range map[string][]byte{
		"manifest.json": manifestJSON,
		"plugin.wasm":   wasm,
	} {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatalf("create zip entry: %v", err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatalf("write zip entry: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buffer.Bytes()
}

func TestParsePackage(t *testing.T) {
	wasm := []byte("\x00asm\x01\x00\x00\x00")
	pkg, err := ParsePackage(bytes.NewReader(buildTestPackage(t, validTestManifest(), wasm)))
	if err != nil {
		t.Fatalf("ParsePackage returned error: %v", err)
	}
	sum := sha256.Sum256(wasm)
	expected := hex.EncodeToString(sum[:])
	if pkg.WasmSHA256 != expected || pkg.Manifest.EntrypointSHA256 != expected {
		t.Fatalf("unexpected wasm hash: %s / %s", pkg.WasmSHA256, pkg.Manifest.EntrypointSHA256)
	}
	if pkg.Entrypoint != "plugin.wasm" || len(pkg.WasmBytes) != len(wasm) {
		t.Fatalf("unexpected package contents: %+v", pkg)
	}
}

func TestParsePackageRejectsHashMismatch(t *testing.T) {
	manifest := validTestManifest()
	manifest.EntrypointSHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if _, err := ParsePackage(bytes.NewReader(buildTestPackage(t, manifest, []byte("\x00asm\x01\x00\x00\x00")))); err == nil {
		t.Fatal("expected hash mismatch to be rejected")
	}
}

func TestParsePackageRejectsInvalidEntries(t *testing.T) {
	manifestJSON, _ := json.Marshal(validTestManifest())
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, data := range map[string][]byte{
		"manifest.json": manifestJSON,
		"../evil.wasm":  []byte("\x00asm"),
		"plugin.wasm":   []byte("\x00asm"),
	} {
		entry, _ := writer.Create(name)
		_, _ = entry.Write(data)
	}
	_ = writer.Close()
	if _, err := ParsePackage(bytes.NewReader(buffer.Bytes())); err == nil {
		t.Fatal("expected path traversal entry to be rejected")
	}

	var missing bytes.Buffer
	missingWriter := zip.NewWriter(&missing)
	entry, _ := missingWriter.Create("plugin.wasm")
	_, _ = entry.Write([]byte("\x00asm"))
	_ = missingWriter.Close()
	if _, err := ParsePackage(bytes.NewReader(missing.Bytes())); err == nil {
		t.Fatal("expected missing manifest to be rejected")
	}
}

package plugin

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const (
	maxPackageBytes   = 32 << 20
	maxManifestBytes  = 512 << 10
	maxWasmBytes      = 24 << 20
	maxPackageEntries = 32
)

type PluginPackage struct {
	Manifest     Manifest
	ManifestJSON []byte
	WasmBytes    []byte
	WasmSHA256   string
	Entrypoint   string
}

func ParsePackage(reader io.Reader) (*PluginPackage, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxPackageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read plugin package: %w", err)
	}
	if len(data) > maxPackageBytes {
		return nil, fmt.Errorf("plugin package exceeds %d bytes", maxPackageBytes)
	}
	zipReader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("plugin package must be a valid zip archive: %w", err)
	}
	files := make(map[string]*zip.File, len(zipReader.File))
	if len(zipReader.File) > maxPackageEntries {
		return nil, fmt.Errorf("plugin package contains too many files")
	}
	var totalUncompressed uint64
	for _, file := range zipReader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		totalUncompressed += file.UncompressedSize64
		if totalUncompressed > maxPackageBytes {
			return nil, fmt.Errorf("plugin package expands beyond %d bytes", maxPackageBytes)
		}
		name := file.Name
		if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
			return nil, fmt.Errorf("plugin package contains an invalid path %q", name)
		}
		if _, exists := files[name]; exists {
			return nil, fmt.Errorf("plugin package contains duplicate file %q", name)
		}
		files[name] = file
	}
	manifestFile, ok := files["manifest.json"]
	if !ok {
		return nil, fmt.Errorf("plugin package is missing manifest.json")
	}
	manifestBytes, err := readZipFile(manifestFile, maxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("read manifest.json: %w", err)
	}
	manifest, err := ParseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	wasmFile, ok := files[manifest.Entrypoint]
	if !ok {
		return nil, fmt.Errorf("plugin package is missing entrypoint %q", manifest.Entrypoint)
	}
	wasmBytes, err := readZipFile(wasmFile, maxWasmBytes)
	if err != nil {
		return nil, fmt.Errorf("read entrypoint: %w", err)
	}
	if len(wasmBytes) < 4 || string(wasmBytes[:4]) != "\x00asm" {
		return nil, fmt.Errorf("entrypoint is not a WebAssembly module")
	}
	sum := sha256.Sum256(wasmBytes)
	hash := hex.EncodeToString(sum[:])
	if manifest.EntrypointSHA256 != "" && !strings.EqualFold(manifest.EntrypointSHA256, hash) {
		return nil, fmt.Errorf("entrypoint sha256 does not match manifest")
	}
	manifest.EntrypointSHA256 = hash
	normalizedManifest, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("encode manifest: %w", err)
	}
	return &PluginPackage{
		Manifest:     manifest,
		ManifestJSON: normalizedManifest,
		WasmBytes:    wasmBytes,
		WasmSHA256:   hash,
		Entrypoint:   manifest.Entrypoint,
	}, nil
}

func readZipFile(file *zip.File, limit int64) ([]byte, error) {
	if file.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("file exceeds %d bytes", limit)
	}
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file exceeds %d bytes", limit)
	}
	return data, nil
}

// Package updatetest builds installations and update packages for tests of
// updating: small folders and zips with a manifest whose checksums are
// right, as the packager writes them.
package updatetest

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"tpz/internal/update"
)

// Program is the program file's name on this machine.
var Program = update.ProgramName(runtime.GOOS)

// Manifest returns the manifest of a package holding files, for this
// machine. Tests change its fields before writing it.
func Manifest(version string, built time.Time, files map[string][]byte) update.Manifest {
	m := update.Manifest{Name: update.ProductName, Version: version, OS: runtime.GOOS, Arch: runtime.GOARCH, Built: built, Files: map[string]string{}}
	for rel, content := range files {
		sum := sha256.Sum256(content)
		m.Files[rel] = hex.EncodeToString(sum[:])
	}
	return m
}

// Dir writes a package, or an installation, into dir: the files and the
// manifest.
func Dir(t testing.TB, dir string, m update.Manifest, files map[string][]byte) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, content, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, update.ManifestFile), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Zip writes a package as the packager's zip does, under one top-level
// folder, and returns the zip's path.
func Zip(t testing.TB, path string, m update.Manifest, files map[string][]byte) string {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	const root = "tpz-update/"
	names := make([]string, 0, len(files))
	for rel := range files {
		names = append(names, rel)
	}
	sort.Strings(names)
	for _, rel := range names {
		w, err := zw.Create(root + rel)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(files[rel])
	}
	w, err := zw.Create(root + update.ManifestFile)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	w.Write(b)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

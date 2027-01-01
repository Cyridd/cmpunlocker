package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// Pin the entire installer image for the local Windows packaging script.
// Rust CI independently compares the installer copy with a build from source.
func TestEmbeddedRustEfiIsFull(t *testing.T) {
	const fullSHA256 = "5f42e643c48303cc8d8e2a48f0c28d4e5fc8b9fdb536e0b3d2842adaf2922494"
	data, err := embedded.ReadFile("embed/" + efiFile)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != fullSHA256 {
		t.Fatalf("embedded EFI SHA-256 = %s, want reviewed Rust FULL %s", got, fullSHA256)
	}
	if !fuseStageSupported(data) {
		t.Fatal("embedded EFI must include the Fuse stage")
	}
	if !devidPolicySupported(data) {
		t.Fatal("embedded EFI must support DEVID.CFG policy")
	}
	if !audioPolicySupported(data) {
		t.Fatal("embedded EFI must support AUDIO.CFG policy")
	}
}

func TestEfiUpgradeDetection(t *testing.T) {
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()
	dir := t.TempDir()
	expected := filepath.Join(dir, "selected.efi")
	deployed := filepath.Join(dir, "deployed.efi")
	data, err := embedded.ReadFile("embed/" + efiFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(expected, data, 0600); err != nil {
		t.Fatal(err)
	}
	os.Args = []string{"installer", "-efi", expected}
	if efiFileCurrent(deployed) {
		t.Fatal("missing EFI must be selected for installation")
	}
	if err := os.WriteFile(deployed, data, 0600); err != nil {
		t.Fatal(err)
	}
	if !efiFileCurrent(deployed) {
		t.Fatal("selected EFI must be recognized as current")
	}
	zero := bytes.ReplaceAll(data, []byte("FULL=true GPU_WRITES=0"), []byte("FULL=false GPU_WRITES=0"))
	for _, path := range []string{expected, deployed} {
		if err := os.WriteFile(path, zero, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if efiFileCurrent(deployed) {
		t.Fatal("matching ZERO copies must not count as current FULL")
	}
	if err := os.WriteFile(expected, data, 0600); err != nil {
		t.Fatal(err)
	}
	stale := append([]byte(nil), data...)
	stale[len(stale)/2] ^= 1
	if err := os.WriteFile(deployed, stale, 0600); err != nil {
		t.Fatal(err)
	}
	if efiFileCurrent(deployed) {
		t.Fatal("a different EFI must be selected for upgrade")
	}
	if err := os.Remove(expected); err != nil {
		t.Fatal(err)
	}
	if efiFileCurrent(deployed) {
		t.Fatal("missing explicit payload must not fall back to the embedded image")
	}
}

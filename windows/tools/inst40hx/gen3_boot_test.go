package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyFuseImagesRejectsMismatch(t *testing.T) {
	data, err := embedded.ReadFile("embed/" + efiFile)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	primary := filepath.Join(dir, "40HXUNLK.EFI")
	fallback := filepath.Join(dir, "bootx64.efi")
	if err := os.WriteFile(primary, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fallback, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyFuseImages(data, primary, fallback); err != nil {
		t.Fatalf("matching images should pass: %v", err)
	}
	stale := append([]byte(nil), data...)
	stale[len(stale)/2] ^= 1
	if err := os.WriteFile(fallback, stale, 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyFuseImages(data, primary, fallback); err == nil {
		t.Fatal("mismatched fallback EFI must be rejected")
	}
}

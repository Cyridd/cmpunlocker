package main

import (
	"bytes"
	"embed"
)

const efiFile = "40HXUNLK.EFI"

//go:embed embed/*
var embedded embed.FS

// These markers identify the FULL variant even in a locally signed image.
// Installed copies must also match the selected image byte for byte.
func fuseStageSupported(image []byte) bool {
	return bytes.Contains(image, []byte("CMPUNLOCKER-FUSE: FULL=true GPU_WRITES=0")) &&
		!bytes.Contains(image, []byte("CMPUNLOCKER-FUSE: FULL=false GPU_WRITES=0")) &&
		bytes.Contains(image, []byte("CMPUNLOCKER-FUSE: BEGIN")) &&
		bytes.Contains(image, []byte("CMPUNLOCKER-FUSE: RESULT "))
}

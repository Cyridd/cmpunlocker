// SPDX-License-Identifier: MIT
package display

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

//go:generate python3 ../../../display/generate_v19.py

type romEdit struct {
	offset               int
	before, after, label string
}

func stockROM(data []byte) ([]byte, error) {
	switch len(data) {
	case FullDumpSize:
		rom := data[0x28600 : 0x28600+V19Size]
		if !bytes.Equal(rom, data[0xa1600:0xa1600+V19Size]) {
			return nil, errors.New("the two Option ROM copies differ")
		}
		return rom, nil
	case V19Size:
		return data, nil
	default:
		return nil, fmt.Errorf("expected %d or %d bytes", V19Size, FullDumpSize)
	}
}

// PrepareV19 accepts an existing V19 or a known original ASUS dump. Never
// modify the input or write an intermediate image to disk.
func PrepareV19(data []byte) ([]byte, error) {
	if ValidImage(data) {
		return data, nil
	}
	stock, err := stockROM(data)
	if err != nil {
		return nil, err
	}
	var want string
	switch digest := imageDigest(stock); digest {
	case "980b52f4220b63acab1f8d34ef018157c16a293402711a6a98cebf215ea9a7b4":
		want = v19SHA256
	case "da1bf8b337ccf3a45228dd22b2e6576adf3940f598bf2c9acf191c53acfb5981":
		want = v19Issue51SHA256
	default:
		return nil, fmt.Errorf("unsupported stock Option ROM (SHA-256 %s)", digest)
	}
	image := bytes.Clone(stock)
	if err := editV19(image); err != nil {
		return nil, err
	}
	if imageDigest(image) != want {
		return nil, errors.New("unexpected V19 SHA-256 for this stock ROM")
	}
	return image, nil
}

func editV19(image []byte) error {
	if len(image) != V19Size || string(image[:2]) != "\x55\xaa" {
		return errors.New("invalid ASUS Option ROM")
	}
	pcir := int(binary.LittleEndian.Uint16(image[0x18:]))
	if string(image[pcir:pcir+8]) != "PCIR\xde\x10\x0b\x1f" {
		return errors.New("expected PCI 10de:1f0b")
	}
	return applyEdits(image, v19Edits[:], false)
}

// PrepareDPPlus only accepts a known DP++ image or input accepted by PrepareV19.
// A normal V19 installation never opts in based on the file contents.
func PrepareDPPlus(data []byte) ([]byte, error) {
	if _, plus := baseV19(imageDigest(data)); plus {
		return data, nil
	}
	v19, err := PrepareV19(data)
	if err != nil {
		return nil, err
	}
	want := dpPlusByV19[imageDigest(v19)]
	image := bytes.Clone(v19)
	if err := applyEdits(image, dpPlusEdits[:], true); err != nil {
		return nil, err
	}
	if want == "" || imageDigest(image) != want {
		return nil, errors.New("unexpected J1 DP++ SHA-256 for this V19 image")
	}
	return image, nil
}

func applyEdits(image []byte, edits []romEdit, firstOnly bool) error {
	for _, edit := range edits {
		at := image[edit.offset:]
		if !bytes.HasPrefix(at, []byte(edit.before)) {
			return fmt.Errorf("unexpected %s at %#x", edit.label, edit.offset)
		}
		copy(at, edit.after)
	}
	for i, segment := range v19Segments {
		data := image[segment.start:segment.end]
		var sum byte
		for _, b := range data[:len(data)-1] {
			sum += b
		}
		if i == 0 || !firstOnly && (i == 2 || i == 3) {
			data[len(data)-1] = -sum
		}
		if sum+data[len(data)-1] != 0 {
			return fmt.Errorf("V19 segment %d checksum failed", i)
		}
	}
	return nil
}

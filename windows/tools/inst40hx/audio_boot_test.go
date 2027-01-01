package main

import "testing"

func TestAudioPolicySupport(t *testing.T) {
	image, err := embedded.ReadFile("embed/" + efiFile)
	if err != nil || !audioPolicySupported(image) || audioPolicySupported([]byte("AUDIO.CFG")) {
		t.Fatal("invalid audio policy support", err)
	}
}

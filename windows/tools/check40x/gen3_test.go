package main

import (
	hxcore "40hxcore"
	"testing"
)

func TestGen3RefusalMatchesAffectedCard(t *testing.T) {
	const status = "FAILED: GPU 0000:02:00.0 SET_PCIE_SPEED(2) failed: status=0x56"
	gpus := []hxcore.GPUUnlockState{{BDF: 0x200, Speed: 1}}
	if !gen3Refused(gpus, status+"\r\n") || !gen3Refused(gpus, status+" (NV_ERR_NOT_SUPPORTED)") || gen3Refused(gpus, status+"0") {
		t.Fatal("wrong interpretation of saved task status")
	}
	gpus[0].Speed = 3
	if gen3Refused(gpus, status) {
		t.Fatal("stale failure after recovery")
	}
	gpus[0].Speed = 1
	gpus[0].Domain = 1
	if gen3Refused(gpus, status) {
		t.Fatal("failure belongs to another GPU")
	}
	gpus[0].Link.SpeedChangesDisabled = true
	if !gen3Refused(gpus, "") {
		t.Fatal("missing live RM policy")
	}
}

func TestMissingGen3UsesLiveCapabilitiesPerCard(t *testing.T) {
	gpus := []hxcore.GPUUnlockState{
		{Link: hxcore.RmLinkInfo{CurSpeed: 3, MaxSpeed: 3, CapGen: 3}},
		{Link: hxcore.RmLinkInfo{CurSpeed: 1, MaxSpeed: 2, CapGen: 2}},
	}
	if !missingGen3(gpus) {
		t.Fatal("missed a second card limited to Gen2")
	}
	gpus[1].Link.CapGen = 3
	if missingGen3(gpus) || missingGen3(nil) {
		t.Fatal("Gen3 capable or missing RM data prompted a shutdown")
	}
}

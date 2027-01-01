// 40HXCheck -json: machine-readable diagnostic report (driverless RM + CUDA PTX).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	hxcore "40hxcore"
)

type jsonReport struct {
	Schema    string          `json:"schema"`
	Version   string          `json:"version"`
	Timestamp string          `json:"timestamp"`
	Admin     bool            `json:"administrator"`
	OS        string          `json:"os"`
	GPU       jsonGPU         `json:"gpu"`
	GPUs      []jsonGPUReport `json:"gpus,omitempty"`
	Firmware  jsonFirmware    `json:"firmware"`
	Compute   jsonCompute     `json:"compute"`
	PCIe      jsonPCIe        `json:"pcie"`
	ReBAR     jsonReBAR       `json:"rebar"`
	Verdict   jsonVerdict     `json:"verdict"`
	Notes     []string        `json:"notes,omitempty"`
}

type jsonGPUReport struct {
	RTCores       *uint32     `json:"rt_cores,omitempty"`
	Desktop       string      `json:"desktop,omitempty"`
	DesktopSource string      `json:"desktop_source,omitempty"`
	NVAPIError    string      `json:"nvapi_error,omitempty"`
	SMCount       uint32      `json:"sm_count,omitempty"`
	MemoryMiB     uint32      `json:"cuda_memory_mib,omitempty"`
	BDF           string      `json:"bdf"`
	Compute       jsonCompute `json:"compute"`
	PCIe          jsonGPUPCIe `json:"pcie"`
	ReBAR         jsonReBAR   `json:"rebar"`
}

type jsonLink struct {
	Gen   uint32 `json:"gen"`
	Width uint32 `json:"width"`
}

func linkSample(link hxcore.RmLinkInfo) *jsonLink {
	if link.CurSpeed == 0 || link.CurWidth == 0 {
		return nil
	}
	return &jsonLink{link.CurSpeed, link.CurWidth}
}

type jsonGPUPCIe struct {
	Before       *jsonLink             `json:"before_load,omitempty"`
	Loaded       *jsonLink             `json:"under_load,omitempty"`
	Benchmark    *hxcore.PCIeBenchmark `json:"benchmark,omitempty"`
	Measured     bool                  `json:"measured"`
	LinkSpeed    uint32                `json:"link_speed_gen,omitempty"`
	MaxLinkSpeed uint32                `json:"max_link_speed_gen,omitempty"`
	LinkWidth    uint32                `json:"link_width,omitempty"`
	CapGen       uint32                `json:"rm_cap_gen,omitempty"`
}

type jsonGPU struct {
	Present40HX     bool    `json:"cmp40hx_present"`
	GSP             string  `json:"gsp"`
	RMPcieLinkSpeed *uint32 `json:"rm_pcie_link_speed,omitempty"`
	BDF             *string `json:"bdf,omitempty"`
}

type jsonFirmware struct {
	SecureBoot       bool   `json:"secure_boot"`
	BootMode         string `json:"boot_mode"` // "uefi" | "legacy"
	TestSigning      bool   `json:"test_signing"`
	FastStartup      bool   `json:"fast_startup"`
	UnlockEFI        string `json:"unlock_efi_state"` // "unsigned" | "signed" | "not_deployed" | "unreadable"
	UnlockEFISigner  string `json:"unlock_efi_signer,omitempty"`
	UnlockEFISelfSig bool   `json:"unlock_efi_self_signed,omitempty"`
}

type jsonCompute struct {
	Measured       bool     `json:"measured"`
	Unlocked       bool     `json:"unlocked"`
	Dp4aTOPS       *float64 `json:"dp4a_tops,omitempty"`
	WmmaFP16TFLOPS *float64 `json:"wmma_fp16_tflops,omitempty"`
}

type jsonPCIe struct {
	LogonTarget  uint32 `json:"logon_target_gen,omitempty"`
	Measured     bool   `json:"measured"`
	LinkSpeed    uint32 `json:"link_speed_gen,omitempty"`
	MaxLinkSpeed uint32 `json:"max_link_speed_gen,omitempty"`
	LinkWidth    uint32 `json:"link_width,omitempty"`
	ASPM         string `json:"aspm"` // "off" | "on" | "unknown"
	ASPMAC       uint32 `json:"aspm_ac,omitempty"`
	ASPMDC       uint32 `json:"aspm_dc,omitempty"`
}

type jsonReBAR struct {
	Measured bool   `json:"measured"`
	Enabled  bool   `json:"enabled"`
	BAR1MiB  uint32 `json:"bar1_mib,omitempty"`
}

type jsonVerdict struct {
	Status  string `json:"status"`
	Compute string `json:"compute"`
	PCIe    string `json:"pcie"`
}

const (
	verdictUnlockOK        = "unlock_ok"
	verdictComputeOnly     = "compute_only"
	verdictNotUnlocked     = "not_unlocked"
	verdictDriverNotReady  = "driver_not_ready"
	verdictLegacyBoot      = "legacy_boot_no_efi"
	verdictSecureBootBlock = "secure_boot_blocks_unsigned_efi"
	verdictInconclusive    = "inconclusive"
)

func statusEnum(st hxcore.UnlockState, gpuOK, sbOn, efiSigned, efiDeployed bool) string {
	return statusEnumForBoot(st, gpuOK, sbOn, efiSigned, efiDeployed, hxcore.FirmwareIsLegacy())
}

func statusEnumForBoot(st hxcore.UnlockState, gpuOK, sbOn, efiSigned, efiDeployed, legacy bool) string {
	switch {
	case legacy:
		return verdictLegacyBoot
	case sbOn && (!efiDeployed || !efiSigned):
		return verdictSecureBootBlock
	case st.ComputeMeasured && st.Unlocked && hxcore.Gen3Reached(st.Speed):
		return verdictUnlockOK
	case st.ComputeMeasured && st.Unlocked:
		return verdictComputeOnly
	case st.ComputeMeasured:
		return verdictNotUnlocked
	case !st.RmOK && !st.CudaOK:
		return verdictDriverNotReady
	default:
		return verdictInconclusive
	}
}

type efiFacts struct {
	Unreadable bool
	Deployed   bool
	Signed     bool
	Signer     string
	SelfSig    bool
	RTEnabled  bool
	Line       string
}

func (f efiFacts) state() string {
	switch {
	case f.Unreadable:
		return "unreadable"
	case !f.Deployed:
		return "not_deployed"
	case f.Signed:
		return "signed"
	default:
		return "unsigned"
	}
}

func collectEFIFacts() efiFacts {
	f := efiFacts{
		Unreadable: true,
		Line: tr("unreadable (cannot mount the ESP — administrator rights required)",
			"нечитаемо (не удалось смонтировать ESP — нужны права администратора)",
			"不可读 (无法挂载 ESP — 需管理员权限)"),
	}
	esp := hxcore.MountESP()
	if esp == "" {
		return f
	}
	defer hxcore.UnmountESP(esp)
	f.RTEnabled = hxcore.RTEnabledAtBoot(esp + ":\\")
	data, err := os.ReadFile(esp + `:\EFI\40HX\40HXUNLK.EFI`)
	if err != nil {
		if !os.IsNotExist(err) {
			f.Line = tr("cannot read the EFI image", "образ EFI недоступен для чтения", "无法读取 EFI 映像")
			return f
		}
		f.Unreadable = false
		f.Line = tr("not deployed on the ESP (compute unlock inactive; install it via 40HXInstaller.exe)",
			"не развёрнут на ESP (разблокировка вычислений неактивна; установите через 40HXInstaller.exe)",
			"ESP 上未部署 (算力解锁未生效; 用 40HXInstaller.exe 安装)")
		return f
	}
	f.Deployed = true
	sig, perr := hxcore.ReadPESignature(data)
	if perr != nil {
		f.Line = tr("deployed but unreadable as PE: ", "развёрнут, но не читается как PE: ", "已部署但无法按 PE 解析: ") + perr.Error()
		return f
	}
	f.Unreadable = false
	f.Signed = sig.Present
	f.Signer = sig.SignerCN
	f.SelfSig = sig.SelfSigned
	f.Line = hxcore.FormatSignatureState(sig)
	return f
}

func jsonGPUsFromState(gpus []hxcore.GPUUnlockState) []jsonGPUReport {
	if len(gpus) == 0 {
		return nil
	}
	out := make([]jsonGPUReport, 0, len(gpus))
	for _, g := range gpus {
		entry := jsonGPUReport{
			RTCores: g.RTCores, Desktop: g.Desktop, DesktopSource: g.DesktopSource, NVAPIError: g.NVAPIError,
			SMCount: g.SMCount, MemoryMiB: g.MemoryMiB,
			BDF: fmt.Sprintf("%02X:%02X.%X", (g.BDF>>8)&0xFF, (g.BDF>>3)&0x1F, g.BDF&0x7),
			Compute: jsonCompute{
				Measured: g.ComputeMeasured,
				Unlocked: g.Unlocked,
			},
			PCIe: jsonGPUPCIe{
				Before:       linkSample(g.BeforeLoad),
				Loaded:       linkSample(g.UnderLoad),
				Benchmark:    g.Benchmark,
				Measured:     g.Speed >= 1,
				LinkSpeed:    g.Speed,
				MaxLinkSpeed: g.MaxSpeed,
				LinkWidth:    g.Width,
				CapGen:       g.Link.CapGen,
			},
			ReBAR: jsonReBAR{
				Measured: g.RebarOK,
				Enabled:  g.RebarOn,
				BAR1MiB:  g.RebarSizeMB,
			},
		}
		if g.Dp4aOK {
			v := g.Dp4aTOPS
			entry.Compute.Dp4aTOPS = &v
		}
		if g.WmmaFP16OK {
			v := g.WmmaFP16TFLOPS
			entry.Compute.WmmaFP16TFLOPS = &v
		}
		out = append(out, entry)
	}
	return out
}

func writeJSONReport(st hxcore.UnlockState, efi efiFacts, aspm string, aspmAC, aspmDC uint32) int {
	rep := jsonReport{
		Schema:    "40hxcheck/v2",
		Version:   hxcore.Version,
		Timestamp: time.Now().Format(time.RFC3339),
		Admin:     isAdmin(),
		OS:        osVersion(),
		GPU: jsonGPU{
			Present40HX: hxcore.FindGPU(),
			GSP:         hxcore.GspRegistrySetting(),
		},
		GPUs: jsonGPUsFromState(st.GPUs),
		Firmware: jsonFirmware{
			SecureBoot:       hxcore.SecureBootOn(),
			BootMode:         map[bool]string{true: "legacy", false: "uefi"}[hxcore.FirmwareIsLegacy()],
			TestSigning:      hxcore.TestSigningOn(),
			FastStartup:      hxcore.FastStartupOn(),
			UnlockEFISigner:  efi.Signer,
			UnlockEFISelfSig: efi.SelfSig,
		},
		Compute: jsonCompute{
			Measured: st.ComputeMeasured,
			Unlocked: st.Unlocked,
		},
		PCIe: jsonPCIe{
			Measured:     st.Speed >= 1,
			LinkSpeed:    st.Speed,
			MaxLinkSpeed: st.MaxSpeed,
			LinkWidth:    st.Width,
			ASPM:         aspm,
			ASPMAC:       aspmAC,
			ASPMDC:       aspmDC,
		},
		ReBAR: jsonReBAR{
			Measured: st.RebarOK,
			Enabled:  st.RebarOn,
			BAR1MiB:  st.RebarSizeMB,
		},
	}
	if regVal, ok := hxcore.PcieLinkSpeedRegistrySetting(); ok {
		v := regVal
		rep.GPU.RMPcieLinkSpeed = &v
	}
	if st.Dp4aOK {
		v := st.Dp4aTOPS
		rep.Compute.Dp4aTOPS = &v
	}
	if st.WmmaFP16OK {
		v := st.WmmaFP16TFLOPS
		rep.Compute.WmmaFP16TFLOPS = &v
	}
	rep.Firmware.UnlockEFI = efi.state()
	if len(st.GPUs) > 0 {
		bdf := st.GPUs[0].BDF
		s := fmt.Sprintf("%02X:%02X.%X", (bdf>>8)&0xFF, (bdf>>3)&0x1F, bdf&0x7)
		rep.GPU.BDF = &s
	} else if bdf, ok := hxcore.FindGPUBDFFromRegistry(); ok {
		s := fmt.Sprintf("%02X:%02X.%X", (bdf>>8)&0xFF, (bdf>>3)&0x1F, bdf&0x7)
		rep.GPU.BDF = &s
	}

	status := statusEnum(st, rep.GPU.Present40HX, rep.Firmware.SecureBoot, efi.Signed, efi.Deployed)
	if status == verdictSecureBootBlock && efi.Unreadable {
		status = verdictInconclusive
	}
	computeStr := "unknown"
	if st.ComputeMeasured {
		computeStr = map[bool]string{true: "unlocked", false: "locked"}[st.Unlocked]
	}
	rep.Verdict = jsonVerdict{
		Status:  status,
		Compute: computeStr,
		PCIe:    hxcore.PcieLinkStatusString(st.Speed, st.MaxSpeed),
	}

	rep.PCIe.LogonTarget = hxcore.LegacyPCIeTarget()
	rep.Notes = pcieNotes(st.GPUs, hxcore.ReadGen3Status(), rep.PCIe.LogonTarget, hxcore.PCIePauses())

	if st.CudaErr != "" {
		rep.Notes = append(rep.Notes, st.CudaErr)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		fmt.Fprintln(os.Stderr, "json encode failed:", err)
		return 2
	}
	if hasArg("-benchmark") && !benchmarkComplete(st.GPUs) {
		return 2
	}
	switch status {
	case verdictUnlockOK, verdictComputeOnly:
		return 0
	case verdictInconclusive, verdictDriverNotReady:
		return 2
	default:
		return 1
	}
}

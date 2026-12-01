package main

import (
	hxcore "40hxcore"
	"encoding/binary"
	"errors"
	"testing"
	"time"
)

func TestVerifiedPortRetrain(t *testing.T) {
	for _, name := range []string{
		"Gen2 x4", "legacy Gen2 speed vector", "stays Gen1", "no Gen2 capability", "shared topology",
		"topology changed", "TLS write ignored", "TLS IOCTL failed",
		"port request failed", "all ones after retrain", "peer stays Gen1",
		"width changed", "link still training", "restore failed",
		"topology changed during pause", "target changed externally",
		"stock CMP40HX reaches Gen2", "stock CMP40HX stays Gen1", "stock CMP40HX TLS write ignored",
		"stock CMP40HX TLS readback failed", "stock CMP40HX TLS control changed",
		"stock CMP40HX root TLS write ignored", "already Gen2 after PnP",
		"stock CMP40HX on downstream port", "stock CMP40HX with Gen1 root",
		"stock CMP40HX with unreadable speed vector", "stock CMP40HX with v1 capability",
	} {
		t.Run(name, func(t *testing.T) {
			const gc, pc = uint32(0x78), uint32(0x40)
			gpu := uint32(0x1100)
			port := hxcore.PCIePort{BDF: 0x1008, VendorDevice: 0x43F41022, Capability: pc, Type: 6}
			switch name {
			case "stock CMP40HX reaches Gen2", "stock CMP40HX stays Gen1", "stock CMP40HX TLS write ignored",
				"stock CMP40HX TLS readback failed", "stock CMP40HX TLS control changed",
				"stock CMP40HX root TLS write ignored", "already Gen2 after PnP",
				"stock CMP40HX with Gen1 root", "stock CMP40HX with unreadable speed vector",
				"stock CMP40HX with v1 capability":
				gpu = 0x0100
				port = hxcore.PCIePort{BDF: 8, VendorDevice: 0x460D8086, Capability: pc, Type: 4}
			}
			up := port.BDF
			m := map[[2]uint32]uint32{
				{gpu, gc}: 0x00020010, {up, pc}: port.Type<<20 | 0x00020010,
				{gpu, gc + 12}: 0x00453D02, {up, pc + 12}: 0x00453D04,
				{gpu, gc + 0x2C}: 6, {up, pc + 0x2C}: 0x1E,
				{gpu, gc + 0x30}: 0x00008001, {up, pc + 0x30}: 0x00008004,
				{gpu, gc + 0x10}: 0x10410140, {up, pc + 0x10}: 0x30410040,
			}
			if port.Type == 4 || name == "stock CMP40HX on downstream port" {
				// Initial GPU and root-port values from the issue #34 diagnostics.
				m[[2]uint32{gpu, gc + 0x0C}] = 0x00453D01
				m[[2]uint32{gpu, gc + 0x2C}] = 0x00000002
				m[[2]uint32{gpu, gc + 0x30}] = 0x00000001
				m[[2]uint32{gpu, gc + 0x10}] = 0x11010140
				m[[2]uint32{up, pc + 0x0C}] = 0x02726904
				m[[2]uint32{up, pc + 0x2C}] = 0x0180001E
				m[[2]uint32{up, pc + 0x30}] = 0x00010001
				m[[2]uint32{up, pc + 0x10}] = 0x71010040
			}
			switch name {
			case "stock CMP40HX with Gen1 root":
				m[[2]uint32{up, pc + 0x0C}] = 0x02724101
				m[[2]uint32{up, pc + 0x2C}] = 0x01800002
			case "stock CMP40HX with unreadable speed vector":
				m[[2]uint32{gpu, gc + 0x2C}] = 0xFFFFFFFF
			case "stock CMP40HX with v1 capability":
				m[[2]uint32{gpu, gc}] = 0x00010010
			case "already Gen2 after PnP":
				m[[2]uint32{gpu, gc + 0x0C}] = 0x00453D02
				m[[2]uint32{gpu, gc + 0x2C}] = 6
				m[[2]uint32{gpu, gc + 0x30}] = 2
				m[[2]uint32{gpu, gc + 0x10}] = 0x11020140
				m[[2]uint32{up, pc + 0x30}] = 0x00010002
				m[[2]uint32{up, pc + 0x10}] = 0x71020040
			}
			if name == "no Gen2 capability" {
				m[[2]uint32{gpu, gc + 0x2C}] = 2
			}
			if name == "legacy Gen2 speed vector" {
				m[[2]uint32{gpu, gc + 0x2C}] = 0
				m[[2]uint32{up, pc + 0x2C}] = 0
				m[[2]uint32{up, pc + 12}] = 0x00453D02
			}
			originalGPUTLS := m[[2]uint32{gpu, gc + 0x30}] & 15
			originalUpTLS := m[[2]uint32{up, pc + 0x30}] & 15
			writes, requests, validations := 0, 0, 0
			failGPUReadback := name == "stock CMP40HX TLS readback failed"
			read := func(b, r uint32) (uint32, error) {
				v, ok := m[[2]uint32{b, r}]
				if !ok {
					t.Fatalf("unexpected read %04x+%x", b, r)
				}
				if name == "all ones after retrain" && requests > 0 && b == gpu && r == gc+0x10 {
					return 0xFFFFFFFF, nil
				}
				if failGPUReadback && writes == 1 && b == gpu && r == gc+0x30 {
					failGPUReadback = false
					return 0xFFFFFFFF, nil
				}
				return v, nil
			}
			write := func(b, r uint32, data []byte) error {
				writes++
				if len(data) != 2 || !((b == gpu && r == gc+0x30) ||
					(b == up && (r == pc+0x30 || r == pc+0x10))) {
					t.Fatalf("write outside TLS/control WORDs or GPU retrain: %04x+%x %x", b, r, data)
				}
				v := uint32(binary.LittleEndian.Uint16(data))
				old := m[[2]uint32{b, r}]
				mask := uint32(15)
				if r == pc+0x10 && b == up {
					mask = 0x20
					if v&0x20 != 0 {
						if m[[2]uint32{up, pc + 0x30}]&15 != 2 {
							t.Fatal("retrain requested without a verified upstream TLS=2")
						}
						requests++
						if name == "port request failed" {
							return errors.New("request rejected")
						}
					}
				}
				if v & ^mask != (old&0xFFFF) & ^mask {
					t.Fatal("unrelated control bits modified")
				}
				if b == gpu && r == gc+0x30 && v&15 == 2 {
					switch name {
					case "TLS write ignored", "stock CMP40HX TLS write ignored", "stock CMP40HX root TLS write ignored":
						return nil
					case "stock CMP40HX TLS control changed":
						m[[2]uint32{b, r}] = old | 0x10
						return nil
					case "TLS IOCTL failed":
						return errors.New("ambiguous TLS write failure")
					}
				}
				if name == "stock CMP40HX root TLS write ignored" && b == up && r == pc+0x30 {
					return nil
				}
				if name == "restore failed" && requests > 0 && b == gpu && r == gc+0x30 && v&15 == 1 {
					return errors.New("restoration failed")
				}
				m[[2]uint32{b, r}] = old&0xFFFF0000 | v
				return nil
			}
			validate := func() error {
				validations++
				if name == "shared topology" || (name == "topology changed" && validations > 1) {
					return errors.New("port is no longer verified")
				}
				if name == "topology changed during pause" && validations > 2 {
					return errors.New("port changed during pause")
				}
				return nil
			}
			pause := func(d time.Duration) {
				if d != 2200*time.Millisecond {
					return
				}
				switch name {
				case "stock CMP40HX reaches Gen2":
					m[[2]uint32{gpu, gc + 0x10}] = 0x11020140
					m[[2]uint32{up, pc + 0x10}] = 0x31020040
				case "target changed externally":
					m[[2]uint32{gpu, gc + 0x30}] = 0x8003
					m[[2]uint32{gpu, gc + 0x10}] = 0xFFFFFFFF
				case "Gen2 x4", "legacy Gen2 speed vector", "peer stays Gen1", "width changed", "link still training":
					m[[2]uint32{gpu, gc + 0x10}] = 0x10420140
					if name != "peer stays Gen1" {
						m[[2]uint32{up, pc + 0x10}] = 0x30420040
					}
					if name == "width changed" {
						m[[2]uint32{gpu, gc + 0x10}] = 0x10220140
						m[[2]uint32{up, pc + 0x10}] = 0x30220040
					}
					if name == "link still training" {
						m[[2]uint32{up, pc + 0x10}] |= 0x08000000
					}
				}
			}
			speed, err := gen2TrainVerifiedPort(gpu, gc, port, read, write, validate, pause)
			alreadyGen2 := name == "already Gen2 after PnP"
			success := alreadyGen2 || name == "Gen2 x4" || name == "legacy Gen2 speed vector" || name == "stock CMP40HX reaches Gen2"
			staysGen1 := name == "stays Gen1" || name == "stock CMP40HX stays Gen1" || name == "stock CMP40HX TLS write ignored"
			if hxcore.Gen2Reached(speed) != success || (err == nil) != (success || staysGen1) {
				t.Fatalf("speed=%d error=%v", speed, err)
			}
			switch name {
			case "no Gen2 capability", "shared topology", "topology changed",
				"stock CMP40HX on downstream port", "stock CMP40HX with Gen1 root",
				"stock CMP40HX with unreadable speed vector", "stock CMP40HX with v1 capability":
				if writes != 0 {
					t.Fatal("unverified setup issued writes")
				}
			case "stock CMP40HX TLS control changed":
				if writes != 1 || requests != 0 {
					t.Fatal("retrain proceeded after an invalid GPU TLS readback")
				}
			case "stock CMP40HX TLS readback failed":
				if writes != 2 || requests != 0 {
					t.Fatal("expected GPU TLS submission and rollback without retraining")
				}
			case "stock CMP40HX root TLS write ignored":
				if writes != 2 || requests != 0 {
					t.Fatal("retrain proceeded without root TLS readback")
				}
			}
			if alreadyGen2 {
				if writes != 0 {
					t.Fatal("retrain attempted after PnP had already negotiated Gen2")
				}
			} else if success {
				if requests != 1 || m[[2]uint32{gpu, gc + 0x30}]&15 != 2 || m[[2]uint32{up, pc + 0x30}]&15 != 2 {
					t.Fatal("successful targets not retained")
				}
			} else if name == "topology changed during pause" {
				if requests != 0 || writes != 3 {
					t.Fatal("writes continued after topology changed")
				}
			} else if name == "target changed externally" {
				if m[[2]uint32{gpu, gc + 0x30}]&15 != 3 || m[[2]uint32{up, pc + 0x30}]&15 != 4 {
					t.Fatal("external target overwritten or unchanged peer not restored")
				}
			} else if name != "restore failed" {
				if m[[2]uint32{gpu, gc + 0x30}]&15 != originalGPUTLS || m[[2]uint32{up, pc + 0x30}]&15 != originalUpTLS {
					t.Fatal("original targets not restored")
				}
			}
			if staysGen1 && (speed != 1 || requests != 6) {
				t.Fatal("retrain bound changed")
			}
		})
	}
}

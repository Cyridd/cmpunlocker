# Linux DisplayPort output on the ASUS CMP 40HX

Status: **one successful end-to-end Linux desktop test on one ASUS CMP 40HX sample**. This is a research result, not a claim of general support across CMP 40HX boards, PCB revisions, VBIOS images or NVIDIA driver releases.

Test date: 2027-01-01.

Code baseline: `cmpunlocker` commit `edb7233` (Linux display-unlock path present).

## Test configuration

| Item | Tested configuration |
|---|---|
| GPU | ASUS NVIDIA CMP 40HX / TU106, 8 GiB |
| PCI identity | `10de:1f0b`, subsystem `1043:8804` |
| PCB | `161P REV. 2.00` |
| GPU BDF | `0000:03:00.0` |
| Upstream PCIe root port | `0000:00:03.0` |
| OS | Manjaro Linux x86_64 |
| Kernel | `6.18.44-1-MANJARO` |
| NVIDIA driver | Proprietary `620.85.02`, GSP disabled (`NVreg_EnableGpuFirmware=0`) |
| Session | KDE Plasma / KWin on Wayland |
| Active output | DisplayPort, DRM connector `DP-4`, `1920x1080` |

The CMP 40HX itself provided the display output. A second GPU was not required for the display path; the monitor was connected directly to the CMP 40HX DisplayPort output.

## Display result

After the early boot unlock and software VBIOS override, the proprietary NVIDIA driver initialized the CMP 40HX with display support active:

- `nvidia-smi` reported `Display Active: Enabled`.
- DRM reported `card1-DP-4` as connected.
- KWin reported output `DP-4` at `1920x1080`.
- KWin's OpenGL renderer was `NVIDIA CMP 40HX/PCIe/SSE2`.
- The desktop remained usable with the monitor connected directly to the CMP 40HX DisplayPort output and without a second GPU.

The saved SDDM output profile also contains `DP-4` at `1920x1080@60` with the expected EDID hash. The greeter journal confirms a Plasma Wayland greeter session, but a separate visual capture of the greeter mode was not made. The confirmed desktop result is therefore `1920x1080`; do not treat the SDDM profile alone as proof of a visible greeter image.

This test does **not** establish 4K, high-refresh-rate or DSC operation under the proprietary Linux driver. It also does not test the J5 DVI-D/HDMI path on Linux.

## Software path and safety boundaries

The working boot used the project's Linux 0.17.0 pre-driver module (see [`linux/preboot/README.md`](../../linux/preboot/README.md)) with the opt-in `gen3=1` and `display=1` paths in an early initramfs hook, followed by NVIDIA's unmodified proprietary `620.85.02` driver with GSP disabled. The helper emitted the `CMPUNLOCKER: DISPLAY: READY devid=0x1f0b` marker, verified the TU106 selectors and was unloaded before the NVIDIA probe.

This test used the V19 software Option-ROM override generated from the tested CMP 40HX stock dump. It did **not** use the retail RTX 2070 Option-ROM profile (`222744`) described as the default in the current Linux guide. The V19 image was passed through NVIDIA's per-device binary registry mechanism; relevant module parameters were:

```text
options nvidia NVreg_EnableGpuFirmware=0
options nvidia NVreg_EnablePCIeGen3=1 NVreg_RegistryDwords="RMPcieLinkSpeed=0x5"
options nvidia NVreg_RegistryBinaryFilePerDevice="pci=0000:03:00.0;vbios=cmp40hx/cmp40hx-v19.bin"
```

The host also had additional per-device RM display compatibility keys configured. The abbreviated parameter block above is evidence of the tested path, not a complete installation recipe.

The V19 software VBIOS image was supplied through NVIDIA's native per-device binary registry parameter. The image used in this test had SHA-256:

```text
dfe7ed94af32ba160c79ca43cbbfd66d9cb77dbb5741d1772b27299b0f838e84
```

The driver does not expose a direct RM readback of that binary registry entry through the diagnostic interface used here. The configured file, its digest and the absence of the driver's source-defined file/registry failure messages are evidence that it was passed to RM, but this is not an independent readback of the resulting internal key.

Safety observations from the tested boot:

- No physical SPI VBIOS flash was performed; the V19 image was a software override.
- No OTP/fuse programming was performed. The early helper recorded `FUSE_WDATA=0` (`wdata=0x0`).
- No proprietary NVIDIA driver binary was patched.
- The one-shot pre-driver helper was removed before the NVIDIA driver initialized.
- The PCIe speed change described below used the NVIDIA RM control path; it did not use direct PCI configuration-space writes.

The shadow unlock is volatile and must not be described as a permanent hardware modification.

## PCIe link and DMA validation

The same boot also completed a post-driver PCIe Gen3 transition. A separate one-shot systemd service (`cmp40-gen3-post.service`) ran after the NVIDIA driver had initialized, read the RM state, and requested Gen2 then Gen3 through the NVIDIA RM `NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED` path. This speed-transition service was separate from the pre-driver unlock helper described above.

The Gen2 request returned transient status `0x56` on four attempts, then succeeded with status `0x0`. The Gen3 request succeeded with status `0x0` on its first attempt. The service verified `LnkSta=0x1083` and exited successfully.

Final independent observations:

| Check | Result |
|---|---|
| Endpoint and root-port link speed | `8.0 GT/s` (PCIe Gen3) |
| Negotiated width | `x8` |
| Endpoint and root-port advertised maximum | `8.0 GT/s x16` |
| Link equalization | `EqualizationComplete+`, `EqualizationPhase1+` |
| RM speed-switch error counter | `0` |
| RM width-switch error counter | `0` |

The live link is Gen3 x8, **not Gen3 x16**. Both the endpoint and root port advertise x16 capability, but the negotiated width remained x8. Lane-width negotiation is unresolved and must not be conflated with the successful speed transition.

The RM `GPU_GEN_INFO`/upstream/board fields decoded the live speed as Gen3 while retaining a `gpu-cap=Gen1` field. NVML's `pcie.link.gen.gpumax` likewise reported Gen1 even while PCI configuration and the RM current-link fields reported Gen3. For this test, the actual endpoint/root-port link status is the evidence for the negotiated link, not the `gpumax` field in isolation.

A CUDA pinned-memory transfer test used a 256 MiB buffer and 24 passes per direction:

| Direction | Measured throughput |
|---|---:|
| Host to device | `5.802 GB/s` |
| Device to host | `6.329 GB/s` |

The final readback comparison verified all `268435456` bytes (`DMA integrity: PASS`). After the transfer, the link remained Gen3 x8 with equalization complete. The checked kernel log contained no NVIDIA Xid, AER, PCIe Bus Error, Replay Timer Timeout, Bad DLLP or Bad TLP messages.

One NVIDIA DRM `Flip event timeout on head 0` was recorded during the greeter-to-session transition. The desktop initialized afterwards; no repeated display timeout or subsequent PCIe fault was found in the checked log. This warning is retained here rather than omitted from the test record.

## Reproduction notes

The reported live values were checked independently with `nvidia-smi`, `lspci -vv` on the CMP endpoint and upstream root port, KWin output information, and the NVIDIA RM `NV2080_CTRL_CMD_BUS_GET_INFO_V2` query. The CUDA test was built with `nvcc` and run on BDF `0000:03:00.0`.

The post-driver PCIe service and its local installation were specific to this machine: they depended on its exact BDF/subsystem ID, the successful early-unlock marker and the installed driver/helper paths. They are **not** presented here as a ready-to-install generic service or as a supported installer option. The report adds hardware validation for the existing experimental Linux path; it does not add a generic service.

Raw supporting captures are included in [`evidence/cmp40hx-linux-dp-20270101/`](evidence/cmp40hx-linux-dp-20270101/): the post-driver RM log, CUDA DMA output, and final endpoint/root-port PCIe link status. The host name was redacted from the copied system log.

## Limits and next validation boundary

- One ASUS `161P REV. 2.00` sample and one successful boot sequence are documented here.
- Only `1920x1080` desktop output is confirmed for proprietary NVIDIA `620.85.02` on this Linux stack.
- Native J5 DVI-D/HDMI, 4K, high refresh, DSC and other PCB revisions remain untested in this Linux configuration.
- PCIe Gen3 speed is confirmed at x8; x16 width remains unresolved.
- The display-manager greeter's visible mode was not captured independently.
- A single DRM flip timeout occurred during the session transition.

Keep a second GPU or another recovery path available when experimenting with display unlocks. This report documents one observed configuration; it is not a compatibility guarantee.

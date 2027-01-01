# CMP40HX Linux DP / PCIe Gen3 evidence — 2027-01-01

These are the small raw captures supporting [`CMP40_LINUX_PROPRIETARY_DP.md`](../../CMP40_LINUX_PROPRIETARY_DP.md).

- `gen3-post-service-success.log` — NVIDIA RM PCIe state before and after the post-driver systemd Gen2→Gen3 request. The workstation host name has been replaced with `cmp40hx-test`; timing, status codes, PCI BDF and data fields are unchanged.
- `pcie-gen3-bandwidth-test.log` — CUDA pinned-memory transfer results and full-buffer integrity check.
- `pcie-gen3-endpoint-final.txt` — final PCIe capability and link status at the GPU endpoint.
- `pcie-gen3-root-final.txt` — final PCIe capability and link status at the upstream root port.

The raw captures do not include the software VBIOS image, firmware blobs, the workstation's initramfs, or machine-specific systemd unit. No proprietary binary is redistributed here.

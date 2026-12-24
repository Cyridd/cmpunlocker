// 40hxcore — CMP 40HX 解锁工具链共享核心(只读探测 + 寄存器访问)
//
// 由 tools/inst40hx(main) 与 tools/check40x(40HXCheck.exe) 共同引用,
// 保证"诊断逻辑只有一份实现, 不会两处漂移"。常量与源码与
// inst40hx/main.go 同步维护 — 改动任一侧需同步另一侧。
package hxcore

const (
	// 40HX PCI 硬件 ID (伪装驱动改不了它 — v2.4.2 反查的根基)
	GpuVenDev = "VEN_10DE&DEV_1F0B"
	// Optional volatile DEVID-swapped CMP 40HX IDs (distinguished from retail
	// VGA GeForce cards by their displayless 3D-controller class code CC_0302).
	GpuVenDev2060S = "VEN_10DE&DEV_1F06"
	GpuVenDev2070  = "VEN_10DE&DEV_1F07"
	GpuClass3DTag  = "CC_0302"
	// Registry class keys may contain several NVIDIA adapters.  Any fallback
	// lookup must still be tied to this hardware ID, never to a display name.
	GpuMatchID = `PCI\VEN_10DE&DEV_1F0B`

	// 显示适配器 Class 注册表路径与子键值
	GpuClassPath  = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	GpuClassGUID  = `{4d36e968-e325-11ce-bfc1-08002be10318}` // Enum Driver 值反查用
	GpuEnableFw   = "EnableGpuFirmware"                      // GSP firmware policy DWORD
	GpuAdapterStr = "HardwareInformation.AdapterString"      // 驱动真实卡名(伪装也改不了此路径)
	GpuAdapter40  = "CMP 40HX"

	// PCI 设备枚举根 (含 40HX 的 VEN_10DE&DEV_1F0B 节点)
	GpuEnumBase = `SYSTEM\CurrentControlSet\Enum\PCI`
)

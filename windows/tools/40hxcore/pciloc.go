package hxcore

import (
	"regexp"
	"strconv"
)

var locNumRe = regexp.MustCompile(`\d+`)

// parsePciLocation packs the Enum\PCI LocationInformation value into a BDF
// (bus<<8 | dev<<3 | fn). Windows usually stores an indirect resource string,
// "@System32\drivers\pci.sys,#65536;PCI bus %1, device %2, function %3;(1,0,0)",
// so only the last three numbers are the address. The expanded form
// "PCI bus 1, device 0, function 0" also ends with them.
func parsePciLocation(loc string) (uint32, bool) {
	nums := locNumRe.FindAllString(loc, -1)
	if len(nums) < 3 {
		return 0, false
	}
	var n [3]uint64
	for i, s := range nums[len(nums)-3:] {
		v, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return 0, false
		}
		n[i] = v
	}
	if n[0] > 255 || n[1] > 31 || n[2] > 7 {
		return 0, false
	}
	return uint32(n[0]<<8 | n[1]<<3 | n[2]), true
}

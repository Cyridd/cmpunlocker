package hxcore

import "testing"

func TestParsePciLocation(t *testing.T) {
	cases := []struct {
		in   string
		want uint32
		ok   bool
	}{
		{`@System32\drivers\pci.sys,#65536;PCI bus %1, device %2, function %3;(1,0,0)`, 0x0100, true},
		{`@System32\drivers\pci.sys,#65536;PCI bus %1, device %2, function %3;(65,2,1)`, 0x4111, true},
		{"PCI bus 3, device 0, function 0", 0x0300, true},
		{"PCI bus 300, device 0, function 0", 0, false},
		{"", 0, false},
	}
	for _, c := range cases {
		got, ok := parsePciLocation(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("parsePciLocation(%q) = %#x, %v; want %#x, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

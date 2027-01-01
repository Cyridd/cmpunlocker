package hxcore

import (
	"errors"
	"math"
	"testing"
)

func TestPCIeRoundTrips(t *testing.T) {
	src, dst := make([]byte, 1024), make([]byte, 1024)
	var device []byte
	calls := 0
	result, err := measureTransfers(src, dst, func(upload bool) (float64, error) {
		if upload != (calls%2 == 0) {
			t.Fatal("wrong direction")
		}
		ms := []float64{99, 99, 4, 2, 1, 6, 2, 4}[calls]
		calls++
		if upload {
			device = append([]byte{}, src...)
		} else {
			copy(dst, device)
		}
		return ms, nil
	})
	if err != nil || calls != 8 || result.HostToDevice != 0.004096 || result.DeviceToHost != 0.002048 || result.VerifiedBytes != 4096 {
		t.Fatal(result, err, calls)
	}
	for _, tc := range []struct {
		ms      float64
		err     error
		corrupt bool
	}{
		{ms: 0}, {ms: math.NaN()}, {ms: math.Inf(1)}, {err: errors.New("DMA failed")}, {ms: 1, corrupt: true},
	} {
		got, err := measureTransfers(src, dst, func(upload bool) (float64, error) {
			if !upload {
				copy(dst, src)
				if tc.corrupt {
					dst[1023] ^= 1
				}
			}
			return tc.ms, tc.err
		})
		if err == nil || got != nil {
			t.Fatal("reported invalid transfer", tc)
		}
	}
}

func TestLoadedLinkUsesRealPairs(t *testing.T) {
	var p cardProbe
	for _, link := range []RmLinkInfo{{CurSpeed: 1, CurWidth: 16}, {CurSpeed: 3, CurWidth: 8}, {CurSpeed: 2, CurWidth: 16}, {CurSpeed: 4}} {
		p.observe(link)
	}
	if p.loaded.CurSpeed != 3 || p.loaded.CurWidth != 8 {
		t.Fatal(p.loaded)
	}
}

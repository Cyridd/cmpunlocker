package hxcore

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func negotiated(speed uint32) RmLinkInfo {
	return RmLinkInfo{CurSpeed: speed, CurWidth: 4, MaxSpeed: 3, CapGen: 3, GpuGen: 1}
}

type fakeLink struct {
	saved  string
	status []uint32
	reads  []RmLinkInfo
	calls  []uint32
	delays []time.Duration
}

func (f *fakeLink) trainer(t *testing.T) linkTrainer {
	return linkTrainer{
		bdf: "0000:02:00.0", logf: t.Logf,
		marker: func() (string, error) { return f.saved, nil },
		save:   func(value string) error { f.saved = value; return nil },
		sleep:  func(d time.Duration) { f.delays = append(f.delays, d) },
		set: func(speed uint32) (uint32, error) {
			if !strings.Contains(f.saved, fmt.Sprintf("SET_PCIE_SPEED(%d)", speed)) {
				t.Fatalf("missing pending record: %s", f.saved)
			}
			f.calls = append(f.calls, speed)
			if len(f.status) == 0 {
				return 0, nil
			}
			st := f.status[0]
			f.status = f.status[1:]
			return st, nil
		},
		read: func() (RmLinkInfo, error) {
			if len(f.reads) == 0 {
				return RmLinkInfo{}, errors.New("adapter unavailable")
			}
			link := f.reads[0]
			f.reads = f.reads[1:]
			return link, nil
		},
	}
}

func TestLinkRequests(t *testing.T) {
	one, two, three := negotiated(1), negotiated(2), negotiated(3)
	disabled, limited, invalid := two, two, three
	disabled.SpeedChangesDisabled = true
	limited.MaxSpeed, limited.CapGen = 2, 2
	invalid.CurWidth = 0
	for _, tc := range []struct {
		name   string
		start  RmLinkInfo
		target uint32
		status []uint32
		reads  []RmLinkInfo
		want   []uint32
		fail   bool
	}{
		{"staged", one, 3, nil, []RmLinkInfo{two, three}, []uint32{2, 3}, false},
		{"Gen2 only", one, 2, nil, []RmLinkInfo{two}, []uint32{2}, false},
		{"start Gen2", two, 3, nil, []RmLinkInfo{three}, []uint32{3}, false},
		{"do not downshift", three, 2, nil, nil, nil, false},
		{"Gen3 with low policy", three, 3, nil, nil, nil, false},
		{"zero width", invalid, 3, nil, nil, nil, true},
		{"cap too low", limited, 3, nil, nil, nil, true},
		{"Gen2 did not stick", one, 3, nil, []RmLinkInfo{one}, []uint32{2}, true},
		{"driver disabled changes", one, 3, nil, []RmLinkInfo{disabled}, []uint32{2}, true},
		{"lost capability", one, 3, nil, []RmLinkInfo{limited}, []uint32{2}, true},
		{"driver reached Gen3", one, 3, nil, []RmLinkInfo{three}, []uint32{2}, false},
		{"late Gen3", two, 3, []uint32{0x56}, []RmLinkInfo{three}, []uint32{3}, false},
		{"late Gen2", one, 3, []uint32{0x55}, []RmLinkInfo{two, three}, []uint32{2, 3}, false},
		{"transient", two, 3, []uint32{3}, []RmLinkInfo{two, three}, []uint32{3, 3}, false},
		{"policy changed", two, 3, []uint32{0x56}, []RmLinkInfo{disabled}, []uint32{3}, true},
		{"link dropped", two, 3, []uint32{0x63}, []RmLinkInfo{one}, []uint32{3}, true},
		{"cap changed", two, 3, []uint32{0x55}, []RmLinkInfo{limited}, []uint32{3}, true},
		{"no retries for disabled policy", disabled, 3, []uint32{0x56}, []RmLinkInfo{disabled}, []uint32{3}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fakeLink{status: tc.status, reads: tc.reads}
			err := f.trainer(t).train(tc.start, tc.target, time.Minute)
			if (err != nil) != tc.fail || !slices.Equal(f.calls, tc.want) || f.saved != "" || len(f.reads) != 0 {
				t.Fatalf("calls=%v left=%v saved=%s err=%v", f.calls, f.reads, f.saved, err)
			}
			if tc.start == one && len(tc.status) == 0 && !slices.Equal(f.delays, []time.Duration{time.Minute}) {
				t.Fatalf("Gen2 settling delay: %v", f.delays)
			}
		})
	}
}

func TestPCIePauseAcrossAttempts(t *testing.T) {
	for _, tc := range []struct {
		st     uint32
		reason string
	}{
		{0x0f, "NV_ERR_GPU_IS_LOST"}, {0x10, "NV_ERR_GPU_IN_FULLCHIP_RESET"}, {0x40, "NV_ERR_INVALID_STATE"},
		{0, "adapter unavailable"}, {0x56, "status=0x56"},
	} {
		f := fakeLink{status: []uint32{tc.st}}
		err := f.trainer(t).train(negotiated(2), 3, DefaultGen3Delay)
		if strings.Contains(f.saved, "under load") || strings.Contains(f.saved, "-gen3") {
			t.Fatalf("unsafe advice after losing the link: %s", f.saved)
		}
		if err == nil || !strings.Contains(f.saved, tc.reason) || len(f.calls) != 1 {
			t.Fatal(tc, err, f)
		}
		reason := f.saved
		for _, speed := range []uint32{2, 3} {
			if err := f.trainer(t).train(negotiated(1), speed, DefaultGen3Delay); err == nil || f.saved != reason || len(f.calls) != 1 {
				t.Fatal("retried or lost first failure", tc, f)
			}
		}
	}
}

func TestPCIeGuardFailures(t *testing.T) {
	for _, op := range []string{"marker", "record", "pending", "transport", "clear"} {
		f := fakeLink{reads: []RmLinkInfo{negotiated(3)}}
		link := f.trainer(t)
		fail := errors.New(op)
		switch op {
		case "marker":
			link.marker = func() (string, error) { return "", fail }
		case "record":
			link.save = func(string) error { return fail }
		case "pending":
			f.saved = "interrupted"
		case "transport":
			link.set = func(uint32) (uint32, error) { return 0, fail }
		case "clear":
			link.save = func(s string) error {
				if s == "" {
					return fail
				}
				f.saved = s
				return nil
			}
		}
		err := link.train(negotiated(2), 3, DefaultGen3Delay)
		if err == nil || op != "clear" && len(f.calls) != 0 || (op == "clear" || op == "transport") && f.saved == "" {
			t.Fatal(op, err, f)
		}
	}
}

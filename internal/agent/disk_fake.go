//go:build !windows

package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"helm/internal/proto"
)

// A stand-in for BitLocker in development and in the tests. It keeps its state per agent, so the whole way from the
// button to the stored key can be tried without a Windows PC. HELM_FAKE_DISK sets how it starts: "off" (the default),
// "on" (encrypted by someone else, with a key) or "home" (Windows Home).
type fakeDisk struct {
	state string
	keys  []proto.DiskKey
	n     int
}

var (
	fakeDisks  sync.Map // *Agent -> *fakeDisk
	fakeDiskMu sync.Mutex
)

func (d *fakeDisk) add() {
	d.n++
	var g []string
	for i := 0; i < 8; i++ {
		g = append(g, fmt.Sprintf("%06d", 11*(10000+d.n*1000+i*37)))
	}
	d.keys = append(d.keys, proto.DiskKey{ID: fmt.Sprintf("{%08X-1111-4222-8333-0123456789AB}", 0xA1B2C300+d.n), Key: strings.Join(g, "-")})
}

func fakeBitLocker(a *Agent, act string, ids []string) string {
	fakeDiskMu.Lock()
	defer fakeDiskMu.Unlock()
	v, had := fakeDisks.LoadOrStore(a, &fakeDisk{state: proto.DiskOff})
	d := v.(*fakeDisk)
	mode := os.Getenv("HELM_FAKE_DISK")
	if !had && mode == "on" {
		d.state = proto.DiskOn
		d.add()
	}
	switch act {
	case "prepare":
		if len(d.keys) == 0 {
			d.add()
		}
	case "add":
		d.add()
	case "drop":
		var left []proto.DiskKey
		for _, k := range d.keys {
			if !strings.Contains(strings.ToUpper(strings.Join(ids, ",")), strings.Trim(k.ID, "{}")) {
				left = append(left, k)
			}
		}
		d.keys = left
	case "start":
		d.state = proto.DiskRestart
	}
	r := proto.DiskReport{Kind: proto.DiskBitLocker, Volume: "C:", State: d.state, Keys: d.keys, All: true}
	if d.state == proto.DiskOn {
		r.Percent = 100
	}
	if d.state == proto.DiskOff {
		r.CanTurn = mode != "home"
		if !r.CanTurn {
			r.Why = "This PC runs Windows Home, which has no BitLocker."
		}
	}
	b, _ := json.Marshal(map[string]any{"ok": true, "report": r})
	return string(b)
}

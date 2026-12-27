//go:build !windows

package agent

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"helm/internal/proto"
)

func newUSBSystem() usbSystem {
	if realUnix() {
		return unixUSB{}
	}
	return &sampleUSB{state: map[string]string{}}
}

// sampleUSB stands in for real drives during development and tests.
type sampleUSB struct{ state map[string]string }

func (s *sampleUSB) changed() string { return "" }

func (s *sampleUSB) list(ctx context.Context) ([]usbDisk, error) {
	out := []usbDisk{}
	for _, d := range []proto.USBDrive{{ID: "0781:5581:4C530001230987", Name: "SanDisk Ultra"}, {ID: "0BC2:2322:NA9QKXYZ", Name: "Seagate Expansion"}} {
		if d.State = s.state[d.ID]; d.State == "" {
			d.State = proto.USBAllow
		}
		if d.State != proto.USBBlock {
			out = append(out, usbDisk{USBDrive: d, Dev: d.ID})
		}
	}
	return out, nil
}

func (s *sampleUSB) set(ctx context.Context, d usbDisk, state string) error {
	s.state[d.Dev] = state
	return nil
}

func (s *sampleUSB) present(d usbDisk) bool { return true }

// newUserApps finds the programs people started since the last call.
func newUserApps(seen map[int]string) []userProc {
	switch {
	case realMac():
		return macUserApps(seen)
	case realLinux():
		return linuxUserApps(seen)
	}
	return nil
}

// macUserApps asks ps, which shows the whole path of a program on macOS.
func macUserApps(seen map[int]string) []userProc {
	out, err := lrun(context.Background(), 10*time.Second, nil, "ps", "-axo", "pid=,uid=,comm=")
	if err != nil {
		return nil
	}
	return parseMacApps(out, seen)
}

func parseMacApps(out string, seen map[int]string) []userProc {
	var res []userProc
	alive := map[int]bool{}
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		uid, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil || uid < 501 || uid > 1<<31-10 { // the system's own accounts
			continue
		}
		path := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), f[0])), f[1]))
		alive[pid] = true
		if seen[pid] == path {
			continue
		}
		seen[pid] = path
		p := userProc{pid: pid, name: filepath.Base(path), names: []string{filepath.Base(path)}}
		for i, part := range strings.Split(path, "/") {
			if i > 0 && strings.HasSuffix(strings.ToLower(part), ".app") {
				p.names = append(p.names, part)
			}
		}
		res = append(res, p)
	}
	for pid := range seen {
		if !alive[pid] {
			delete(seen, pid)
		}
	}
	return res
}

var errUSBGone = errors.New("the drive is not there any more")

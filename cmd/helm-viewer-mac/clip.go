package main

import (
	"os/exec"
	"strings"
	"sync"
	"time"

	"helm/internal/viewer"
)

// Clipboard sync: while a session is live (and not view-only) the text clipboard follows in both directions, so
// copying on this Mac and pasting on the remote PC just works, and the other way round. Text only, capped in size.
// Line endings are compared as "\n" so a Windows PC (which uses "\r\n") does not bounce the same text back and forth.

const clipMaxBytes = 256 << 10

type clipSync struct {
	mu   sync.Mutex
	last string // the text both sides are known to hold, in "\n" form
}

func normClip(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

func localClip() (string, bool) {
	out, err := exec.Command("pbpaste").Output()
	if err != nil || len(out) > clipMaxBytes {
		return "", false
	}
	return normClip(string(out)), true
}

func setLocalClip(t string) {
	c := exec.Command("pbcopy")
	c.Stdin = strings.NewReader(t)
	_ = c.Run()
}

// fromPC is called with the PC's clipboard text; it replaces ours only when it really changed.
func (c *clipSync) fromPC(text string, ok bool) {
	if !ok || text == "" {
		return
	}
	t := normClip(text)
	c.mu.Lock()
	defer c.mu.Unlock()
	if t == c.last {
		return
	}
	c.last = t
	setLocalClip(t)
}

// run polls both clipboards until stop is closed. The start state is adopted without sending, so connecting never
// overwrites either clipboard.
func (c *clipSync) run(s *viewer.Session, stop <-chan struct{}) {
	if t, ok := localClip(); ok {
		c.mu.Lock()
		c.last = t
		c.mu.Unlock()
	}
	tick := time.NewTicker(800 * time.Millisecond)
	defer tick.Stop()
	for n := 0; ; n++ {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		if t, ok := localClip(); ok && t != "" {
			c.mu.Lock()
			changed := t != c.last
			if changed {
				c.last = t
			}
			c.mu.Unlock()
			if changed {
				s.ClipSet(t)
				continue
			}
		}
		if n%2 == 1 {
			s.ClipGet()
		}
	}
}

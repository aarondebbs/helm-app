//go:build !windows

package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"helm/internal/proto"
)

// ---- macOS ----

func (a *Agent) fileVaultState(ctx context.Context) (proto.DiskReport, error) {
	st, err := lrun(ctx, 20*time.Second, nil, "fdesetup", "status")
	if err != nil && st == "" {
		return proto.DiskReport{}, err
	}
	def, _ := lrun(ctx, 20*time.Second, nil, "fdesetup", "showdeferralinfo")
	r := proto.DiskReport{Kind: proto.DiskFileVault, Volume: "/"}
	r.State, r.Percent = parseFVStatus(st, def)
	if r.State == proto.DiskOff {
		if macConsoleUser() == "" {
			r.Why = "Someone has to be signed in at the Mac, because FileVault is turned on with their password."
		} else {
			r.CanTurn = true
		}
	}
	if b, err := os.ReadFile(a.fileVaultPending()); err == nil {
		if k := parseFVPlist(b); k != "" {
			r.Keys, r.All = []proto.DiskKey{{ID: proto.FileVaultID, Key: k}}, true
		}
	}
	return r, nil
}

func (a *Agent) fileVaultOn(ctx context.Context) (any, error) {
	r, err := a.fileVaultState(ctx)
	if err != nil {
		return nil, err
	}
	if r.State != proto.DiskOff {
		return nil, errors.New("FileVault is already on, or waiting for the person at the Mac")
	}
	if !r.CanTurn {
		return nil, errors.New(r.Why)
	}
	if len(r.Keys) > 0 {
		return nil, errors.New("this Mac still holds a recovery key that the server has not stored. Try again in a few minutes")
	}
	if err := os.MkdirAll(a.cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	user := macConsoleUser()
	// macOS asks for the password itself, at the next sign-out or sign-in. Helm never sees it.
	_, err = lrun(ctx, time.Minute, nil, "fdesetup", "enable", "-user", user, "-defer", a.fileVaultPending(), "-forceatlogin", "3")
	if err != nil {
		return nil, fmt.Errorf("macOS did not allow it. Give Helm Full Disk Access at the Mac (System Settings, Privacy & Security, Full Disk Access, add /usr/local/bin/helm-agent) and try again. %w", err)
	}
	if r, err = a.fileVaultState(ctx); err != nil {
		return nil, err
	}
	a.sendState(r)
	return map[string]string{"state": r.State, "user": user}, nil
}

const fvInput = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Password</key><string>%s</string></dict></plist>
`

func askFileVault(ctx context.Context, key string) string {
	out := runFdesetup(ctx, fmt.Sprintf(fvInput, key), "validaterecovery", "-inputplist")
	switch strings.ToLower(strings.TrimSpace(out)) {
	case "true":
		return "true"
	case "false":
		return "false"
	}
	return "unknown"
}

// runFdesetup returns what fdesetup printed. Its output may hold a key, so it is never logged.
func runFdesetup(ctx context.Context, input string, args ...string) string {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "fdesetup", args...)
	cmd.Stdin = strings.NewReader(input)
	var out bytes.Buffer
	cmd.Stdout = &out
	_ = cmd.Run()
	return out.String()
}

// ---- Linux ----

func linuxDiskState(ctx context.Context) (proto.DiskReport, error) {
	r := proto.DiskReport{Kind: proto.DiskLUKS, Volume: "/", State: proto.DiskUnknown,
		Why: "Linux can only be encrypted while it is being installed, so Helm shows the state and nothing else."}
	src, err := lrun(ctx, 10*time.Second, nil, "findmnt", "-no", "SOURCE", "/")
	if err != nil {
		return r, nil
	}
	src, _, _ = strings.Cut(src, "[") // btrfs adds the subvolume
	types, err := lrun(ctx, 10*time.Second, nil, "lsblk", "-sno", "TYPE", src)
	if err != nil {
		return r, nil
	}
	r.State = proto.DiskOff
	for _, t := range strings.Fields(types) {
		if t == "crypt" || strings.HasSuffix(t, "crypt") {
			r.State = proto.DiskOn
		}
	}
	return r, nil
}

package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"helm/internal/proto"
)

// normPath validates and cleans an absolute path supplied by the server.
func normPath(p string) (string, error) {
	if p == "" || strings.ContainsRune(p, 0) || len(p) > 32000 {
		return "", errors.New("invalid path")
	}
	if len(p) == 2 && p[1] == ':' { // "C:" -> "C:\"
		p += `\`
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("path must be absolute")
	}
	return filepath.Clean(p), nil
}

// unixProtected are the folders a Linux machine or a Mac cannot do without.
func unixProtected(goos string) []string {
	out := []string{"/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib64", "/media", "/mnt", "/opt", "/proc", "/root", "/run", "/sbin", "/srv", "/sys", "/tmp",
		"/usr/bin", "/usr/lib", "/usr/lib64", "/usr/libexec", "/usr/local/bin", "/usr/local/lib", "/usr/sbin", "/usr/share",
		"/var/cache", "/var/lib", "/var/log", "/var/tmp"}
	if goos == "darwin" {
		out = append(out, "/Applications/Utilities", "/Library/Application Support", "/Library/LaunchAgents", "/Library/LaunchDaemons", "/Library/Preferences",
			"/System/Library", "/System/Volumes/Data", "/Users/Shared", "/Volumes", "/cores", "/private/etc", "/private/tmp", "/private/var/db", "/private/var/root")
	}
	return out
}

// systemTrees are folders of the operating system itself. No folder inside them may be deleted or renamed either; single
// files may, because repairing a system sometimes needs that.
func systemTrees(goos string) []string {
	switch goos {
	case "windows":
		if r := os.Getenv("SystemRoot"); r != "" {
			return []string{filepath.Join(r, "System32"), filepath.Join(r, "SysWOW64"), filepath.Join(r, "WinSxS")}
		}
		return nil
	case "darwin":
		return []string{"/System", "/bin", "/sbin", "/usr/bin", "/usr/lib", "/usr/libexec", "/usr/sbin", "/usr/share", "/dev"}
	}
	return []string{"/bin", "/sbin", "/lib", "/lib64", "/usr/bin", "/usr/lib", "/usr/lib64", "/usr/libexec", "/usr/sbin", "/boot", "/dev", "/proc", "/sys"}
}

func (a *Agent) protectedPaths() []string {
	var out []string
	if runtime.GOOS != "windows" {
		out = unixProtected(runtime.GOOS)
	}
	if a.cfg.ExePath != "" {
		out = append(out, filepath.Clean(a.cfg.ExePath))
	}
	out = append(out, systemTrees(runtime.GOOS)...)
	for _, k := range []string{"SystemRoot", "windir", "ProgramFiles", "ProgramFiles(x86)", "ProgramData", "SystemDrive"} {
		if v := os.Getenv(k); v != "" {
			out = append(out, filepath.Clean(v))
		}
	}
	if sd := os.Getenv("SystemDrive"); sd != "" {
		out = append(out, filepath.Join(sd+`\`, "Users"))
	}
	return append(out, filepath.Clean(a.cfg.DataDir))
}

// inside reports whether p is base or lies below it. Case is ignored: it does not matter on Windows and most Macs, and
// refusing a little too much is the safe side elsewhere.
func inside(p, base string) bool {
	p, base = strings.ToLower(p), strings.ToLower(base)
	return p == base || strings.HasPrefix(p, strings.TrimSuffix(base, string(filepath.Separator))+string(filepath.Separator))
}

// realParent resolves links in the folder a path is in, but not the last part: deleting or renaming a link acts on the
// link itself. A Mac also shows all of its data a second time below /System/Volumes/Data.
func realParent(p string) string {
	if d, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		p = filepath.Join(d, filepath.Base(p))
	}
	const data = "/System/Volumes/Data/"
	if runtime.GOOS == "darwin" && len(p) > len(data) && strings.EqualFold(p[:len(data)], data) {
		p = p[len(data)-1:]
	}
	return p
}

// checkNotProtected refuses roots, critical system folders and anything that contains one, for destructive operations.
func (a *Agent) checkNotProtected(p string) error {
	if filepath.Dir(p) == p {
		return errors.New("refusing to modify a drive or filesystem root")
	}
	fi, err := os.Lstat(p)
	isDir := err == nil && fi.IsDir()
	for _, x := range []string{p, realParent(p)} {
		if filepath.Dir(x) == x {
			return errors.New("refusing to modify a drive or filesystem root")
		}
		for _, pp := range a.protectedPaths() {
			if inside(pp, x) || inside(realParent(pp), x) {
				return fmt.Errorf("refusing to modify protected folder %s", x)
			}
		}
		for _, t := range systemTrees(runtime.GOOS) {
			if isDir && inside(x, t) {
				return fmt.Errorf("refusing to modify %s: it is part of the operating system", x)
			}
		}
	}
	return nil
}

func (a *Agent) cmdFileList(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct{ Path string }
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	if args.Path == "" {
		var ents []proto.FileEntry
		for _, d := range listDrives() {
			ents = append(ents, proto.FileEntry{Name: d, Dir: true})
		}
		return map[string]any{"path": "", "entries": ents}, nil
	}
	p, err := normPath(args.Path)
	if err != nil {
		return nil, err
	}
	des, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	const limit = 5000
	ents := make([]proto.FileEntry, 0, len(des))
	for _, de := range des {
		if len(ents) >= limit {
			break
		}
		info, err := de.Info()
		if err != nil {
			continue
		}
		ents = append(ents, proto.FileEntry{Name: de.Name(), Dir: de.IsDir(), Size: info.Size(), MTime: info.ModTime().Unix()})
	}
	sort.Slice(ents, func(i, j int) bool {
		if ents[i].Dir != ents[j].Dir {
			return ents[i].Dir
		}
		return strings.ToLower(ents[i].Name) < strings.ToLower(ents[j].Name)
	})
	return map[string]any{"path": p, "entries": ents, "truncated": len(des) > limit}, nil
}

func (a *Agent) cmdFileMkdir(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct{ Path string }
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	p, err := normPath(args.Path)
	if err != nil {
		return nil, err
	}
	if err := os.Mkdir(p, 0o755); err != nil {
		return nil, err
	}
	return map[string]string{"created": p}, nil
}

func (a *Agent) cmdFileDelete(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct{ Path string }
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	p, err := normPath(args.Path)
	if err != nil {
		return nil, err
	}
	if err := a.checkNotProtected(p); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(p); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(p); err != nil {
		return nil, err
	}
	return map[string]string{"deleted": p}, nil
}

func (a *Agent) cmdFileRename(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct{ From, To string }
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	from, err := normPath(args.From)
	if err != nil {
		return nil, err
	}
	to, err := normPath(args.To)
	if err != nil {
		return nil, err
	}
	if err := a.checkNotProtected(from); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(to); err == nil {
		return nil, errors.New("destination already exists")
	}
	if err := os.Rename(from, to); err != nil {
		return nil, err
	}
	return map[string]string{"from": from, "to": to}, nil
}

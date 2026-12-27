//go:build linux || darwin

package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"helm/internal/proto"
)

// shareMount is where a share appears while a copy is made. It lies outside the agent's own folders, which are deleted
// with everything in them when Helm is removed.
func shareMount() string {
	if runtime.GOOS == "darwin" {
		return "/var/run/helm-share"
	}
	return "/run/helm-share"
}

func openShare(ctx context.Context, s proto.ShareArgs) (string, error) {
	_ = closeShare(s) // left over from a copy that was cut off
	dir := shareMount()
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return "", err
	}
	if ents, err := os.ReadDir(dir); err != nil || len(ents) > 0 {
		return "", fmt.Errorf("%s is in use", dir)
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var err error
	if runtime.GOOS == "darwin" {
		err = mountMac(ctx, s, dir)
	} else {
		err = mountLinux(ctx, s, dir)
	}
	if err != nil {
		_ = os.Remove(dir)
		return "", err
	}
	return filepath.Join(dir, filepath.FromSlash(s.Sub)), nil
}

func mountLinux(ctx context.Context, s proto.ShareArgs, dir string) error {
	if _, err := exec.LookPath("mount.cifs"); err != nil {
		if _, err := os.Stat("/sbin/mount.cifs"); err != nil {
			return errors.New("this PC cannot open network shares yet. Install the package cifs-utils on it")
		}
	}
	opts := "guest"
	if s.User != "" { // in a file only root can read: the command line of a program is visible to everyone
		f, err := os.CreateTemp("", "helm-share-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		dom, user := shareDomain(s.User)
		text := "username=" + user + "\npassword=" + s.Pass + "\n"
		if dom != "" {
			text += "domain=" + dom + "\n"
		}
		_, werr := f.WriteString(text)
		if err := errors.Join(werr, f.Close()); err != nil {
			return err
		}
		opts = "credentials=" + f.Name()
	}
	_, err := lrun(ctx, 55*time.Second, []string{"LC_ALL=C"}, "mount", "-t", "cifs", "-o", opts+",nosuid,nodev,noexec", "//"+s.Host+"/"+s.Share, dir)
	return shareError(s, err)
}

// mountMac types the password into mount_smbfs on a terminal of its own, for the same reason.
func mountMac(ctx context.Context, s proto.ShareArgs, dir string) error {
	target, args := "//", []string{"-o", "nobrowse,nosuid,nodev"}
	if s.User != "" {
		dom, user := shareDomain(s.User)
		if dom != "" {
			target += url.PathEscape(dom) + ";"
		}
		target += strings.ReplaceAll(url.PathEscape(user), "@", "%40") + "@"
	} else {
		target += "guest:@"
		args = append(args, "-N")
	}
	target += s.Host + "/" + url.PathEscape(s.Share)
	cmd := exec.CommandContext(ctx, "/sbin/mount_smbfs", append(args, target, dir)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	m, err := startPTY(cmd, 200, 25)
	if err != nil {
		return err
	}
	var out strings.Builder
	read := make(chan struct{})
	go func() {
		defer close(read)
		buf, typed := make([]byte, 1024), false
		for {
			n, err := m.Read(buf)
			out.Write(buf[:n])
			if !typed && strings.Contains(strings.ToLower(out.String()), "password") {
				typed = true
				_, _ = io.WriteString(m, s.Pass+"\n")
			}
			if err != nil {
				return
			}
		}
	}()
	err = cmd.Wait()
	select {
	case <-read:
	case <-time.After(2 * time.Second):
	}
	_ = m.Close()
	<-read
	if err == nil {
		return nil
	}
	msg := out.String()
	if i := strings.Index(msg, "mount_smbfs:"); i >= 0 {
		msg = msg[i:]
	}
	if s.Pass != "" {
		msg = strings.ReplaceAll(msg, s.Pass, "***")
	}
	return shareError(s, errors.New(msg))
}

// shareError says in plain words what the mount programs report.
func shareError(s proto.ShareArgs, err error) error {
	if err == nil {
		return nil
	}
	name, low := `\\`+s.Host+`\`+s.Share, strings.ToLower(err.Error())
	for _, x := range []struct{ has, say string }{
		{"error(13)", "wrong name or password, or no access"}, {"permission denied", "wrong name or password, or no access"}, {"authentication error", "wrong name or password"},
		{"error(2)", "there is no share with that name"}, {"no such file", "there is no share with that name"},
		{"could not resolve", "the computer was not found on the network"}, {"no route to host", "the computer was not found on the network"},
		{"error(112)", "the computer does not answer"}, {"error(115)", "the computer does not answer"}, {"operation timed out", "the computer does not answer"}, {"connection refused", "the computer does not offer shares"},
	} {
		if strings.Contains(low, x.has) {
			return fmt.Errorf("%s: %s", name, x.say)
		}
	}
	return fmt.Errorf("%s: %s", name, firstLines(strings.TrimSpace(err.Error()), 200))
}

func closeShare(proto.ShareArgs) error {
	dir := shareMount()
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}
	umount := "umount"
	if runtime.GOOS == "darwin" {
		umount = "/sbin/umount"
	}
	if _, err := lrun(context.Background(), 20*time.Second, nil, umount, dir); err != nil {
		if runtime.GOOS == "darwin" {
			_, _ = lrun(context.Background(), 20*time.Second, nil, umount, "-f", dir)
		} else {
			_, _ = lrun(context.Background(), 20*time.Second, nil, umount, "-l", dir)
		}
	}
	return os.Remove(dir) // never with its content: if it is still mounted that is the owner's share
}

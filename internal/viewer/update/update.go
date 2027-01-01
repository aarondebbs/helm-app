// Package update fetches new versions of Helm Viewer from the Helm server it is used with. Whatever it fetches carries a
// signature of the release key that is built into the program, so neither the server nor the way to it has to be trusted.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"helm/internal/agent"
	"helm/internal/proto"
)

// The two forms Helm Viewer comes in. The names are part of their signatures.
const (
	Installer = "Helm-Viewer-Setup.msi"
	Portable  = "Helm-Viewer.exe"
)

// Origin returns the scheme and host of a server address, or "" if it is not one.
func Origin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// Check asks a server for a version newer than cur. It returns nil when there is none.
func Check(ctx context.Context, server, file, cur string) (*proto.UpdateInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if server = Origin(server); server == "" {
		return nil, errors.New("no valid server address")
	}
	q := url.Values{"file": {file}, "cur": {cur}}
	resp, err := get(ctx, server+"/api/viewer/update?"+q.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNoContent, http.StatusNotFound: // a server from before this existed has nothing to offer either
		return nil, nil
	default:
		return nil, fmt.Errorf("the server answered HTTP %d", resp.StatusCode)
	}
	var info proto.UpdateInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&info); err != nil {
		return nil, err
	}
	if !agent.NewerVersion(info.Version, cur) {
		return nil, nil
	}
	return &info, nil
}

// Fetch downloads file in the version that Check found to dst, and removes it again unless its signature is right.
func Fetch(ctx context.Context, server, file string, info *proto.UpdateInfo, pub ed25519.PublicKey, dst string) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	resp, err := get(ctx, Origin(server)+"/dl/"+file)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(dst)
		}
	}()
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 200<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return agent.VerifyRelease(pub, *info, "dist", file, hex.EncodeToString(h.Sum(nil)))
}

func get(ctx context.Context, addr string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", addr, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultClient.Do(req)
}

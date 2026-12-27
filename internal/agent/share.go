package agent

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"helm/internal/proto"
)

// Network shares (a NAS, or a shared folder of a Windows PC) as a place for backup copies. The agent runs as a system
// account that has no network sign-in of its own, so the server sends the name and password along each time. They are used
// for that one connection and not kept on this PC.

var (
	reShareHost = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,250}[A-Za-z0-9])?$`)
	reSharePart = regexp.MustCompile(`^[^/\\:*?"<>|\x00-\x1f%]{1,200}$`)
)

func checkShare(s proto.ShareArgs) error {
	if !reShareHost.MatchString(s.Host) || !reSharePart.MatchString(s.Share) || s.Share == "." || s.Share == ".." {
		return errors.New("the address of the share is not valid")
	}
	if s.Sub != "" {
		for _, p := range strings.Split(s.Sub, "/") {
			if !reSharePart.MatchString(p) || p == "." || p == ".." {
				return errors.New("the folder in the share is not valid")
			}
		}
	}
	if len(s.User) > 200 || len(s.Pass) > 400 || strings.ContainsAny(s.User+s.Pass, "\x00\r\n") {
		return errors.New("the name or password for the share is not valid")
	}
	return nil
}

// shareDomain splits "DOMAIN\name".
func shareDomain(user string) (domain, name string) {
	if d, n, ok := strings.Cut(user, `\`); ok {
		return d, n
	}
	return "", user
}

func (a *Agent) cmdShareOpen(ctx context.Context, c *cmdCtx) (any, error) {
	var s proto.ShareArgs
	if err := decode(c.args, &s); err != nil {
		return nil, err
	}
	if err := checkShare(s); err != nil {
		return nil, err
	}
	dir, err := openShare(ctx, s)
	if err != nil {
		return nil, err
	}
	return map[string]string{"dir": dir}, nil
}

func (a *Agent) cmdShareClose(ctx context.Context, c *cmdCtx) (any, error) {
	var s proto.ShareArgs
	if err := decode(c.args, &s); err != nil {
		return nil, err
	}
	if err := checkShare(s); err != nil {
		return nil, err
	}
	return map[string]bool{"closed": true}, closeShare(s)
}

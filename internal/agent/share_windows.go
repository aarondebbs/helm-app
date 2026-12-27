package agent

import (
	"context"
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"helm/internal/proto"
)

var (
	mpr               = syscall.NewLazyDLL("mpr.dll")
	pAddConnection    = mpr.NewProc("WNetAddConnection2W")
	pCancelConnection = mpr.NewProc("WNetCancelConnection2W")
	shareErrors       = map[uintptr]string{5: "access denied", 53: "the computer was not found on the network", 67: "there is no share with that name", 86: "wrong name or password", 1326: "wrong name or password", 1909: "the account is locked", 1231: "the network location cannot be reached", 2202: "the user name is not valid"}
	errMultipleCreds  = uintptr(1219)
	connTemporary     = uintptr(4)
	resourceTypeDisk  = uint32(1)
)

type netResource struct {
	Scope, Type, DisplayType, Usage uint32
	LocalName, RemoteName           *uint16
	Comment, Provider               *uint16
}

func openShare(_ context.Context, s proto.ShareArgs) (string, error) {
	remote := `\\` + s.Host + `\` + s.Share
	rp, err := syscall.UTF16PtrFromString(remote)
	if err != nil {
		return "", err
	}
	var user, pass *uint16
	if s.User != "" {
		if user, err = syscall.UTF16PtrFromString(s.User); err != nil {
			return "", err
		}
		if pass, err = syscall.UTF16PtrFromString(s.Pass); err != nil {
			return "", err
		}
	}
	nr := netResource{Type: resourceTypeDisk, RemoteName: rp}
	add := func() uintptr {
		r, _, _ := pAddConnection.Call(uintptr(unsafe.Pointer(&nr)), uintptr(unsafe.Pointer(pass)), uintptr(unsafe.Pointer(user)), connTemporary)
		return r
	}
	r := add()
	if r == errMultipleCreds { // still open from an earlier copy, with other credentials
		_ = closeShare(s)
		r = add()
	}
	if r != 0 {
		msg := shareErrors[r]
		if msg == "" {
			msg = strings.TrimSpace(syscall.Errno(r).Error())
		}
		return "", fmt.Errorf("%s: %s", remote, msg)
	}
	if s.Sub != "" {
		return remote + `\` + strings.ReplaceAll(s.Sub, "/", `\`), nil
	}
	return remote + `\`, nil
}

func closeShare(s proto.ShareArgs) error {
	rp, err := syscall.UTF16PtrFromString(`\\` + s.Host + `\` + s.Share)
	if err != nil {
		return err
	}
	if r, _, _ := pCancelConnection.Call(uintptr(unsafe.Pointer(rp)), 0, 1); r != 0 && r != 2250 { // 2250: was not connected
		return syscall.Errno(r)
	}
	return nil
}

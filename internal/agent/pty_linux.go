package agent

import (
	"fmt"
	"os"
	"unsafe"
)

// These ioctl numbers are the same on amd64 and arm64.
const (
	ioctlTIOCGPTN   = 0x80045430
	ioctlTIOCSPTLCK = 0x40045431
	ioctlTIOCSWINSZ = 0x5414
)

// ptySlave unlocks the other side of a new pseudo-terminal and returns its path.
func ptySlave(master *os.File) (string, error) {
	var unlock int32
	if err := ptyIoctl(master, ioctlTIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		return "", err
	}
	var n uint32
	if err := ptyIoctl(master, ioctlTIOCGPTN, unsafe.Pointer(&n)); err != nil {
		return "", err
	}
	return fmt.Sprintf("/dev/pts/%d", n), nil
}

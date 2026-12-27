package agent

import (
	"bytes"
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const ioctlTIOCSWINSZ = syscall.TIOCSWINSZ

// ptySlave unlocks the other side of a new pseudo-terminal and returns its path.
func ptySlave(master *os.File) (string, error) {
	if err := ptyIoctl(master, syscall.TIOCPTYGRANT, nil); err != nil {
		return "", err
	}
	if err := ptyIoctl(master, syscall.TIOCPTYUNLK, nil); err != nil {
		return "", err
	}
	var buf [128]byte
	if err := ptyIoctl(master, syscall.TIOCPTYGNAME, unsafe.Pointer(&buf[0])); err != nil {
		return "", err
	}
	i := bytes.IndexByte(buf[:], 0)
	if i <= 0 {
		return "", errors.New("the terminal has no name")
	}
	return string(buf[:i]), nil
}

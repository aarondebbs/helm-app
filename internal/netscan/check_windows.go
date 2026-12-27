package netscan

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func hide(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

func pingPath() string { return filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE") }

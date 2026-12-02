//go:build !windows

package main

import "errors"

func setup(args []string) error {
	return errors.New("setup is for the Windows installer; use init-admin on this system")
}

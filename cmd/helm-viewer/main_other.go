//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "Helm Viewer runs on Windows. On other systems use the remote screen in the browser console.")
	os.Exit(1)
}

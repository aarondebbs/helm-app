package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

const io0 = "/Library/Application Support/Helm/HelmMenu.app/Contents/MacOS/HelmIO"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "helper" {
		c := exec.Command(io0)
		in, _ := c.StdinPipe()
		out, _ := c.StdoutPipe()
		c.Stderr = os.Stderr
		if err := c.Start(); err != nil {
			fmt.Println("start", err)
			return
		}
		fmt.Fprintln(in, "chk")
		b := make([]byte, 3)
		_, err := io.ReadFull(out, b)
		fmt.Println("CHK screen,ax =", b, err, "uid", os.Getuid())
		time.Sleep(time.Second)
		in.Close()
		c.Wait()
		return
	}
	for {
		if _, err := os.Stat("/tmp/go"); err == nil {
			os.Remove("/tmp/go")
			exe, _ := os.Executable()
			o, err := exec.Command("launchctl", "asuser", "501", exe, "helper").CombinedOutput()
			os.WriteFile("/tmp/res", append(o, []byte(fmt.Sprint(err, "\n"))...), 0o644)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

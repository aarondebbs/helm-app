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
		for i := 0; i < 3 && b[1] == 1; i++ { // three pictures, the way the agent asks for them
			fmt.Fprintln(in, "cap 1280 same")
			t := make([]byte, 1)
			io.ReadFull(out, t)
			switch t[0] {
			case 'F':
				h := make([]byte, 8)
				io.ReadFull(out, h)
				w, hh := int(h[2])<<8|int(h[3]), int(h[6])<<8|int(h[7])
				px := make([]byte, w*hh*4)
				_, err := io.ReadFull(out, px)
				seen := map[[3]byte]bool{}
				for j := 0; j+3 < len(px); j += 4 {
					seen[[3]byte{px[j], px[j+1], px[j+2]}] = true
				}
				fmt.Println("PICTURE", w, hh, err, "colours", len(seen))
			case 'E':
				h := make([]byte, 4)
				io.ReadFull(out, h)
				m := make([]byte, int(h[2])<<8|int(h[3]))
				io.ReadFull(out, m)
				fmt.Println("ERROR", string(m))
			default:
				fmt.Println("ANSWER", string(t))
			}
			time.Sleep(300 * time.Millisecond)
		}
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

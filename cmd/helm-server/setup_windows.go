//go:build windows

package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"helm/internal/server"
)

// setup is the first-run step for the Windows installer (Helm-Server.msi). The installer puts the
// program on the machine and starts the service; this asks for the administrator password, shows the
// authenticator key and restarts the service. It is opened from the Start menu, asks Windows for
// administrator rights if it does not have them, and waits for Enter before the window closes.
func setup(args []string) error {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	data := fs.String("data", defaultDataDir(), "data directory")
	user := fs.String("user", "admin", "administrator user name")
	listen := fs.String("listen", "127.0.0.1:8787", "address the service listens on (for the message at the end)")
	elevated := fs.Bool("elevated", false, "internal: already relaunched with administrator rights")
	_ = fs.Parse(args)

	if !isAdmin() {
		if *elevated {
			return pause(errors.New("Windows did not give administrator rights, so setup cannot continue"))
		}
		exe, _ := os.Executable()
		err := exec.Command("powershell.exe", "-NoProfile", "-Command",
			"Start-Process -FilePath '"+strings.ReplaceAll(exe, "'", "''")+"' -ArgumentList 'setup','-elevated' -Verb RunAs").Run()
		if err != nil {
			return pause(fmt.Errorf("could not ask Windows for administrator rights: %w", err))
		}
		return nil
	}
	return pause(runSetup(*data, *user, *listen))
}

func runSetup(data, user, listen string) error {
	fmt.Println("Helm server setup")
	fmt.Println()
	// The service keeps the data open, so stop it while the administrator is written, then start it again.
	_ = exec.Command("net.exe", "stop", "HelmServer").Run()
	defer func() {
		if out, err := exec.Command("net.exe", "start", "HelmServer").CombinedOutput(); err != nil &&
			!strings.Contains(string(out), "already been started") {
			fmt.Println("Could not start the Helm server service:", strings.TrimSpace(string(out)))
		}
	}()

	st, err := server.OpenStore(data)
	if err != nil {
		return err
	}
	if st.HasAdmin() {
		st.Close()
		fmt.Println("An administrator already exists, so there is nothing to set up.")
		fmt.Println("To change the password later, run in an administrator Command Prompt:")
		fmt.Println(`  "` + exePath() + `" reset-password`)
		finishMessage(listen)
		return nil
	}
	defer st.Close()

	fmt.Printf("Choose a password for the administrator '%s' (at least 12 characters).\n", user)
	var pw string
	for {
		p1, err := readHidden("Password: ")
		if err != nil {
			return err
		}
		if err := server.ValidatePasswordStrength(p1); err != nil {
			fmt.Println(" ", err)
			continue
		}
		p2, err := readHidden("Repeat password: ")
		if err != nil {
			return err
		}
		if p1 != p2 {
			fmt.Println("  The two passwords do not match. Try again.")
			continue
		}
		pw = p1
		break
	}
	secret, err := st.SetAdmin(user, pw, "")
	if err != nil {
		return err
	}
	fmt.Println()
	fmt.Println("Administrator", user, "created.")
	printTOTP(user, secret)
	finishMessage(listen)
	return nil
}

func finishMessage(listen string) {
	host := strings.NewReplacer("0.0.0.0", "127.0.0.1", "[::]", "127.0.0.1").Replace(listen)
	fmt.Println()
	fmt.Println("Open the console on this PC:  http://" + host)
	fmt.Println("To reach it from anywhere over HTTPS, install Tailscale and run:")
	fmt.Println("  tailscale funnel --bg " + host[strings.LastIndex(host, ":")+1:])
}

func exePath() string { p, _ := os.Executable(); return p }

func pause(err error) error {
	if err != nil {
		fmt.Println()
		fmt.Println("Error:", err)
	}
	fmt.Println()
	fmt.Print("Press Enter to close this window.")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	return nil
}

// isAdmin reports whether this process can use the Service Control Manager with full rights; "net session"
// succeeds only for an elevated administrator.
func isAdmin() bool { return exec.Command("net.exe", "session").Run() == nil }

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	procGetConMode = kernel32.NewProc("GetConsoleMode")
	procSetConMode = kernel32.NewProc("SetConsoleMode")
)

const enableEchoInput = 0x0004

// readHidden reads a line from the console without showing what is typed.
func readHidden(prompt string) (string, error) {
	fmt.Print(prompt)
	h := syscall.Handle(os.Stdin.Fd())
	var mode uint32
	r, _, _ := procGetConMode.Call(uintptr(h), uintptr(unsafe.Pointer(&mode)))
	if r != 0 {
		procSetConMode.Call(uintptr(h), uintptr(mode&^enableEchoInput))
		defer func() { procSetConMode.Call(uintptr(h), uintptr(mode)); fmt.Println() }()
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

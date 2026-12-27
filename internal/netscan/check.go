package netscan

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Checks whether a router, printer or storage box answers. Used by the agent and by the server.

// Target is one device to check.
type Target struct {
	ID   string `json:"id"`
	Host string `json:"host"`
	Kind string `json:"kind"` // any (answers in some way) | port | web
	Port int    `json:"port,omitempty"`
	URL  string `json:"url,omitempty"`
}

// CheckResult is the outcome for one target.
type CheckResult struct {
	ID  string `json:"id"`
	Up  bool   `json:"up"`
	Ms  int    `json:"ms"`
	Err string `json:"err,omitempty"`
}

var reHost = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

const (
	MaxTargets   = 100
	checkTimeout = 4 * time.Second
)

// ValidTarget returns what is wrong with a target, or nil.
func ValidTarget(t Target) error {
	switch t.Kind {
	case "web":
		u, err := url.Parse(t.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(t.URL) > 500 {
			return errors.New("enter a web address that starts with http:// or https://")
		}
		return nil
	case "any", "port":
		if net.ParseIP(t.Host) == nil && !reHost.MatchString(t.Host) {
			return errors.New("enter an IP address or a name, without http://")
		}
		if t.Kind == "port" && (t.Port < 1 || t.Port > 65535) {
			return errors.New("the port must be 1 to 65535")
		}
		return nil
	}
	return errors.New("choose how to check it")
}

// Check tries every target, several at a time.
func Check(ctx context.Context, ts []Target) []CheckResult {
	if len(ts) > MaxTargets {
		ts = ts[:MaxTargets]
	}
	out := make([]CheckResult, len(ts))
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for i, t := range ts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = checkOne(ctx, t)
		}()
	}
	wg.Wait()
	return out
}

func checkOne(ctx context.Context, t Target) CheckResult {
	r := CheckResult{ID: t.ID}
	if err := ValidTarget(t); err != nil {
		r.Err = err.Error()
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, 2*checkTimeout)
	defer cancel()
	start := time.Now()
	var err error
	switch t.Kind {
	case "web":
		err = checkWeb(ctx, t.URL)
	case "port":
		err = checkPort(ctx, t.Host, t.Port, false)
	default:
		err = checkAny(ctx, t.Host)
	}
	if r.Up = err == nil; !r.Up {
		r.Err = plain(err)
		return r
	}
	r.Ms = int(time.Since(start).Milliseconds())
	return r
}

func plain(err error) string {
	var dns *net.DNSError
	var ne net.Error
	switch {
	case errors.As(err, &dns):
		return "the name could not be looked up"
	case refused(err):
		return "it is on, but nothing answers on that port"
	case errors.As(err, &ne) && ne.Timeout(), errors.Is(err, context.DeadlineExceeded):
		return "no answer"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return err.Error()
}

func refused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.Errno(10061)) // WSAECONNREFUSED
}

// checkPort connects to a port. With alive, being refused counts too: something is there to refuse.
func checkPort(ctx context.Context, host string, port int, alive bool) error {
	d := net.Dialer{Timeout: checkTimeout}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err == nil {
		c.Close()
		return nil
	}
	if alive && refused(err) {
		return nil
	}
	return err
}

// anyPorts are tried when a device does not answer a ping: many are set not to.
var anyPorts = []int{80, 443, 22, 445, 9100, 53}

func checkAny(ctx context.Context, host string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	res := make(chan error, len(anyPorts)+1)
	go func() { res <- ping(ctx, host) }()
	for _, p := range anyPorts {
		go func() { res <- checkPort(ctx, host, p, true) }()
	}
	var last error
	for range len(anyPorts) + 1 {
		err := <-res
		if err == nil {
			return nil
		}
		var dns *net.DNSError
		if last == nil || errors.As(err, &dns) {
			last = err
		}
	}
	var dns *net.DNSError
	if errors.As(last, &dns) {
		return last
	}
	return errors.New("no answer")
}

// ping uses the system's own program, which is allowed to do it without extra rights.
func ping(ctx context.Context, host string) error {
	args := []string{"-c", "1", "-W", "3", host}
	switch runtime.GOOS {
	case "windows":
		args = []string{"-4", "-n", "1", "-w", "3000", host}
	case "darwin":
		args = []string{"-c", "1", "-t", "3", host}
	}
	cmd := exec.CommandContext(ctx, pingPath(), args...)
	hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		return errors.New("no answer")
	}
	// Windows reports success when a router says "destination host unreachable"; only a real answer has a TTL
	if runtime.GOOS == "windows" && !strings.Contains(strings.ToUpper(string(out)), "TTL=") {
		return errors.New("no answer")
	}
	return nil
}

// checkWeb asks for a page. Any answer below 500 counts, also "sign in first". The certificate is not checked: devices at
// home use one of their own, and nothing is sent to them.
func checkWeb(ctx context.Context, link string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", link, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Helm-Check")
	tr := &http.Transport{TLSClientConfig: insecureTLS(), DisableKeepAlives: true}
	cl := &http.Client{Timeout: 2 * checkTimeout, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("the page answers with error %d", resp.StatusCode)
	}
	return nil
}

func insecureTLS() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }

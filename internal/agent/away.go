package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
	"helm/internal/ws"
)

// Why the agent is not connected. Every failed attempt is turned into one of a few causes. The person at the PC sees it in
// the Helm window, and the server is told about it once the connection is back.

// outageLog remembers the current absence.
type outageLog struct {
	mu     sync.Mutex
	first  bool           // the agent has not been connected since it started
	from   time.Time      // when the connection was lost, or when the agent started
	fails  map[string]int // cause -> failed attempts
	detail map[string]string
	slept  time.Duration
}

const (
	outageMin = 30 * time.Second // shorter ones are not worth telling
	sleepGap  = 90 * time.Second
	startTime = 5 * time.Minute // failures in the first minutes after a start are just the network coming up
)

func (o *outageLog) begin(now time.Time, first bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.first, o.from, o.fails, o.detail, o.slept = first, now.Round(0), map[string]int{}, map[string]string{}, 0
}

func (o *outageLog) fail(reason, detail string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fails == nil {
		o.fails, o.detail = map[string]int{}, map[string]string{}
	}
	o.fails[reason]++
	o.detail[reason] = detail
}

func (o *outageLog) sleptFor(d time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.slept += d
}

// end returns the report for the absence that is over now, or nil when there is nothing to tell.
func (o *outageLog) end(now time.Time) *proto.AwayReport {
	o.mu.Lock()
	defer o.mu.Unlock()
	from := o.from
	if o.first && now.Round(0).Sub(from) < startTime { // the server knows since when it was gone
		o.first = false
		return &proto.AwayReport{To: now.Unix(), Reason: proto.AwayRestart}
	}
	defer func() { o.first = false; o.from, o.fails, o.detail, o.slept = time.Time{}, nil, nil, 0 }()
	gone := now.Round(0).Sub(from)
	if from.IsZero() || gone < outageMin {
		return nil
	}
	r := &proto.AwayReport{From: from.Unix(), To: now.Unix()}
	if o.slept > gone/2 {
		r.Reason = proto.AwayAsleep
		return r
	}
	best := 0
	for k, n := range o.fails {
		if n > best || n == best && k < r.Reason {
			best, r.Reason, r.Detail = n, k, o.detail[k]
		}
	}
	if best == 0 {
		return nil
	}
	return r
}

// sleepWatch notices that the PC was asleep: the clock jumps between two ticks.
func (a *Agent) sleepWatch(ctx context.Context) {
	last := time.Now().Round(0)
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now().Round(0)
		if gap := now.Sub(last); gap > sleepGap {
			a.outage.sleptFor(gap)
		}
		last = now
	}
}

// internetProbes are well-known addresses that need no name lookup. They are only contacted when the server cannot be
// reached, to tell "no internet" from "server not reachable".
var internetProbes = []string{"1.1.1.1:443", "8.8.8.8:443", "9.9.9.9:443"}

func internetWorks(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ok := make(chan bool, len(internetProbes))
	for _, p := range internetProbes {
		go func() {
			var d net.Dialer
			c, err := d.DialContext(ctx, "tcp", p)
			if err == nil {
				c.Close()
			}
			ok <- err == nil
		}()
	}
	for range internetProbes {
		if <-ok {
			return true
		}
	}
	return false
}

func hasNetwork() bool {
	ifs, err := net.Interfaces()
	if err != nil {
		return true // unknown: do not claim there is none
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, x := range as {
			if n, ok := x.(*net.IPNet); ok && n.IP.IsGlobalUnicast() {
				return true
			}
		}
	}
	return false
}

// diagnose turns a failed connection into a cause and a short technical detail.
func diagnose(ctx context.Context, err error) (reason, detail string) {
	detail = err.Error()
	var ue *url.Error
	if errors.As(err, &ue) {
		detail = ue.Err.Error()
	}
	var (
		dns  *net.DNSError
		he   *ws.HandshakeError
		cert x509.CertificateInvalidError
		cve  *tls.CertificateVerificationError
		rec  tls.RecordHeaderError
		ua   x509.UnknownAuthorityError
		hn   x509.HostnameError
		ce   *ws.CloseError
	)
	switch {
	case errors.As(err, &he):
		if he.Status == http.StatusUnauthorized {
			return proto.AwayIdentity, detail
		}
		return proto.AwayServerErr, detail
	case errors.As(err, &cert) && cert.Reason == x509.Expired:
		return proto.AwayClock, detail
	case errors.As(err, &cve), errors.As(err, &rec), errors.As(err, &ua), errors.As(err, &hn), errors.As(err, &cert):
		return proto.AwayTLS, detail
	case errors.As(err, &ce):
		return proto.AwayLost, detail
	}
	if !hasNetwork() {
		return proto.AwayNoLink, detail
	}
	if !internetWorks(ctx) {
		return proto.AwayNoNet, detail
	}
	if errors.As(err, &dns) {
		return proto.AwayDNS, detail
	}
	return proto.AwayServer, detail
}

// awayText explains a cause to the person at the PC.
func awayText(reason string) string {
	switch reason {
	case proto.AwayDNS:
		return "This computer has internet but cannot look up the address of the Helm server (DNS)."
	case proto.AwayNoNet:
		return "This computer is on a network, but there is no internet."
	case proto.AwayNoLink:
		return "This computer is not connected to a network."
	case proto.AwayServer:
		return "The internet works, but the Helm server does not answer."
	case proto.AwayServerErr:
		return "The Helm server cannot be used right now."
	case proto.AwayTLS:
		return "A secure connection to the Helm server is not possible. Something on this network may be changing the traffic."
	case proto.AwayClock:
		return "The clock of this computer looks wrong. Set the right date and time."
	case proto.AwayIdentity:
		return "The Helm server does not know this computer any more. Helm must be installed again."
	}
	return ""
}

func (a *Agent) noteFailure(ctx context.Context, err error) {
	reason, detail := diagnose(ctx, err)
	a.outage.fail(reason, detail)
	a.stMu.Lock()
	a.tray.Problem = reason
	if !a.profile { // never heard from the server: the icon is the only sign of what is wrong
		a.tray.ShowTray = true
	}
	a.stMu.Unlock()
}

// ---- helm-agent check ----

// identityAccepted is also read by a newer version during an update (previousConnects): do not change the words.
const identityAccepted = "The server accepts this computer's identity"

// Check tests the way to the server step by step and prints what it finds in plain words. It returns the exit code.
func Check(ctx context.Context, out io.Writer, cfg Config) int {
	ok := func(f string, v ...any) { fmt.Fprintf(out, "OK       "+f+"\n", v...) }
	bad := func(f string, v ...any) { fmt.Fprintf(out, "PROBLEM  "+f+"\n", v...) }
	hint := func(f string, v ...any) { fmt.Fprintf(out, "         "+f+"\n", v...) }

	host, _ := os.Hostname()
	fmt.Fprintf(out, "Helm agent %s on %s (%s)\n\n", cfg.Version, host, runtime.GOOS)
	a, err := New(cfg, nil)
	if err != nil {
		bad("The agent's settings are not valid: %v", err)
		return 1
	}
	st, stErr := readTrayStatus()
	if a.cfg.Server == "" && stErr == nil {
		a.cfg.Server = st.Server
	}
	if err := a.checkServerURL(); err != nil {
		bad("No usable server address: %v", err)
		hint("Run this as an administrator (sudo on a Mac or Linux). If that does not help, install the agent again.")
		return 1
	}
	fmt.Fprintf(out, "Server   %s\n", a.cfg.Server)
	code := 0
	if realLinux() {
		b, _ := exec.CommandContext(ctx, "systemctl", "is-active", "helm-agent").Output()
		if strings.TrimSpace(string(b)) == "active" {
			ok("The Helm service is running")
		} else {
			bad("The Helm service is not running")
			hint("Start it with: sudo systemctl start helm-agent")
			code = 1
		}
	} else if stErr == nil && time.Since(st.Updated) < 2*time.Minute {
		ok("The Helm service is running (state: %s)", st.State)
	} else {
		bad("The Helm service does not seem to be running")
		hint("Restart the computer, or start the service \"Helm Agent\".")
		code = 1
	}
	if !hasNetwork() {
		bad("%s", awayText(proto.AwayNoLink))
		hint("Check the cable or the Wi-Fi.")
		return 1
	}
	ok("Connected to a network")
	inet := internetWorks(ctx)
	if inet {
		ok("The internet can be reached")
	} else {
		bad("The internet could not be reached directly")
		hint("Open any website in a browser. If that fails too, restart the router.")
		code = 1
	}
	u, err := url.Parse(a.cfg.Server)
	if err != nil {
		bad("The server address is not valid")
		return 1
	}
	if net.ParseIP(u.Hostname()) == nil {
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		ips, err := net.DefaultResolver.LookupHost(c, u.Hostname())
		cancel()
		if err != nil {
			bad("The name %s cannot be looked up (DNS): %v", u.Hostname(), err)
			hint("Set another DNS server in the network settings, for example 1.1.1.1 or 8.8.8.8, then try again.")
			return 1
		}
		ok("%s was found at %s", u.Hostname(), strings.Join(ips, ", "))
	}
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(c, "GET", a.cfg.Server+"/healthz", nil)
	if err != nil {
		bad("The server address is not valid")
		return 1
	}
	resp, err := a.httpClient().Do(req)
	if err != nil {
		reason, detail := diagnose(ctx, err)
		if t := awayText(reason); t != "" {
			bad("%s", t)
		} else {
			bad("The Helm server could not be reached")
		}
		hint("%s", detail)
		return 1
	}
	defer resp.Body.Close()
	var hz struct{ Status, Version string }
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&hz)
	switch {
	case hz.Status == "ok":
		ok("The Helm server answers (version %s)", hz.Version)
	case hz.Status != "":
		bad("The Helm server answers, but reports a problem with its own storage")
		code = 1
	default:
		bad("Something answers at that address, but it is not a Helm server (HTTP %d)", resp.StatusCode)
		hint("A hotel or guest Wi-Fi may want you to sign in first. If not, the Helm server may be switched off.")
		return 1
	}
	if _, err := os.ReadFile(a.credsPath()); errors.Is(err, os.ErrPermission) {
		fmt.Fprintln(out, "SKIPPED  This computer's Helm identity: run this as an administrator to check it")
		return code
	}
	a.cr = a.loadCreds()
	if a.cr == nil {
		bad("This computer has no Helm identity yet")
		hint("It gets one when the agent connects the first time. If it never does, use a new installer from Add PC.")
		return 1
	}
	if err := a.checkIdentity(ctx); err != nil {
		bad("%s", awayText(proto.AwayIdentity))
		hint("Use a new installer from Add PC in Helm. (%v)", err)
		return 1
	}
	ok(identityAccepted)
	if code == 0 {
		fmt.Fprintln(out, "\nEverything needed for the connection works.")
	}
	return code
}

// checkIdentity asks for a data channel that does not exist: a known computer gets "not found", an unknown one is refused.
// It does not open a second connection, which would push the running agent aside.
func (a *Agent) checkIdentity(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", a.cfg.Server+"/ws/agent/chan/check", nil)
	if err != nil {
		return err
	}
	req.Header = a.authHeader()
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

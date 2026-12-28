// Package agent implements the Helm agent that runs on managed PCs.
package agent

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"helm/internal/proto"
	"helm/internal/ws"
)

// Consent modes (see docs): how a remote screen session may start.
const (
	ConsentPromptIfPresent = "prompt_if_present"
	ConsentAlwaysPrompt    = "always_prompt"
	ConsentUnattended      = "unattended"
)

// Config is the agent configuration.
type Config struct {
	Server        string // https://host
	EnrollToken   string
	ConsentMode   string
	DataDir       string
	Version       string
	AllowInsecure bool   // permit http:// / ws:// servers (development only)
	UpdatePubKey  []byte // ed25519 public key; empty disables self-update
	ExePath       string // path of the running executable
	TLS           *tls.Config
}

type creds struct {
	Server   string `json:"server"`
	DeviceID string `json:"deviceId"`
	Secret   string `json:"secret"`
}

// Agent is the running agent.
type Agent struct {
	cfg       Config
	log       *log.Logger
	setupOpts setupOpts // switches from the last component setup
	mu        sync.Mutex
	conn      *ws.Conn
	cr        *creds

	reached     chan struct{} // closed once this version has worked with the server for a while (see updateguard.go)
	reachedOnce sync.Once
	wasOnline   atomic.Bool // the last session got through to the server

	stMu    sync.Mutex
	tray    TrayStatus
	profile bool // a deploy profile is known, from the server or from an earlier run (guarded by stMu)

	markMu sync.Mutex // the note about an update on trial (see updateguard.go)

	chatMu      sync.Mutex
	chat        []chatLine
	chatTyping  time.Time // when support was last writing (guarded by chatMu)
	chatTyper   string    // and who that is; empty when the portal does not say
	chatTold    time.Time // when the portal was last told that the person here is writing (guarded by chatMu)
	chatKeys    chatKeys  // guarded by chatMu, as is chatOwn
	chatOwn     *ecdh.PrivateKey
	chatRead    bool // the stored conversation has been loaded
	chatGetMu   sync.Mutex
	chatLast    time.Time // last message sent from this PC, for rate limiting
	supportMu   sync.Mutex
	supportLast time.Time // last support request from the status window, for rate limiting
	logoPNG     []byte    // brand logo from the deploy profile (guarded by stMu)
	chatQuiet   bool      // tests: do not touch the desktop

	outage outageLog // why the agent is not connected (see away.go)

	self *selfEngine // self management: what the plan lets the agent do on its own

	control *controlEngine // USB and app control: what the plan does not let the PC open
	diskMu  sync.Mutex     // one change of disk encryption or recovery keys at a time
	escrows sync.Map       // report id -> chan string: the server's answer to a report that holds keys

	cmdSem   chan struct{}
	updMu    sync.Mutex // serialises Windows Update / winget / self-update operations
	screenMu sync.Mutex // one screen session at a time

	focus   focusWatch
	opening sync.Map // sid -> *opening: screen sessions that have not started yet
	kept    keptScreen
}

// processStart tells the server a restart of the agent from a lost connection.
var processStart = time.Now()

// New creates an agent.
func New(cfg Config, logger *log.Logger) (*Agent, error) {
	cfg.Server = strings.TrimRight(strings.TrimSpace(cfg.Server), "/")
	if cfg.ConsentMode == "" {
		cfg.ConsentMode = ConsentPromptIfPresent
	}
	switch cfg.ConsentMode {
	case ConsentPromptIfPresent, ConsentAlwaysPrompt, ConsentUnattended:
	default:
		return nil, fmt.Errorf("invalid consent mode %q", cfg.ConsentMode)
	}
	if logger == nil {
		logger = log.New(os.Stderr, "", log.LstdFlags)
	}
	if cfg.DataDir == "" {
		return nil, errors.New("data directory not set")
	}
	return &Agent{cfg: cfg, log: logger, cmdSem: make(chan struct{}, 8), self: newSelfEngine(), control: newControlEngine(), reached: make(chan struct{})}, nil
}

func (a *Agent) credsPath() string { return filepath.Join(a.cfg.DataDir, "device.json") }

func (a *Agent) loadCreds() *creds {
	b, err := os.ReadFile(a.credsPath())
	if err != nil {
		return nil
	}
	var c creds
	if json.Unmarshal(b, &c) != nil || c.DeviceID == "" || c.Secret == "" {
		return nil
	}
	return &c
}

func (a *Agent) saveCreds(c *creds) error {
	if err := os.MkdirAll(a.cfg.DataDir, 0o700); err != nil {
		return err
	}
	securePath(a.cfg.DataDir)
	b, _ := json.Marshal(c)
	tmp := a.credsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.credsPath())
}

func (a *Agent) checkServerURL() error {
	if a.cfg.Server == "" {
		return errors.New("server URL not configured")
	}
	if strings.HasPrefix(a.cfg.Server, "https://") {
		return nil
	}
	if a.cfg.AllowInsecure && strings.HasPrefix(a.cfg.Server, "http://") {
		return nil
	}
	return errors.New("server URL must start with https://")
}

func (a *Agent) wsURL(path string) string {
	switch {
	case strings.HasPrefix(a.cfg.Server, "https://"):
		return "wss://" + strings.TrimPrefix(a.cfg.Server, "https://") + path
	default:
		return "ws://" + strings.TrimPrefix(a.cfg.Server, "http://") + path
	}
}

func (a *Agent) httpClient() *http.Client {
	tr := &http.Transport{TLSClientConfig: a.cfg.TLS, Proxy: http.ProxyFromEnvironment,
		TLSHandshakeTimeout: 20 * time.Second, ResponseHeaderTimeout: 60 * time.Second}
	return &http.Client{Transport: tr, Timeout: 0}
}

// ---- Run loop ----

// maxBackoff is the longest pause between two attempts while the server is away.
const maxBackoff = time.Minute

// Run connects to the server and serves commands until ctx is cancelled.
func (a *Agent) Run(ctx context.Context) {
	a.log.Printf("helm agent %s starting (server %s)", a.cfg.Version, a.cfg.Server)
	defer func() {
		if ctx.Err() != nil {
			a.forgetStarts()
		}
	}()
	a.resumeIsolation()
	a.loadProfile()
	go a.statusLoop(ctx)
	go a.serveControl(ctx)
	go a.trayKeeper(ctx)
	go a.selfLoop(ctx)
	go a.controlLoop(ctx)
	go a.sleepWatch(ctx)
	a.outage.begin(time.Now(), true)
	go a.watchUpdate(ctx, guardConnect(), func() { os.Exit(1) })
	backoff := 3 * time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := a.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if a.wasOnline.Swap(false) {
			a.outage.begin(time.Now(), false)
		} else {
			a.noteFailure(ctx, err)
		}
		a.setState("offline")
		a.log.Printf("session ended: %v", err)
		var he *ws.HandshakeError
		switch {
		case errors.As(err, &he) && he.Status == http.StatusUnauthorized:
			backoff = 10 * time.Minute // revoked or unknown; wait for an admin
		case time.Since(started) > time.Minute:
			backoff = 3 * time.Second
		default:
			backoff = min(backoff*2, maxBackoff)
		}
		d := backoff + time.Duration(rand.Int63n(int64(backoff/2)+1))
		select {
		case <-ctx.Done():
			return
		case <-time.After(d):
		}
	}
}

func (a *Agent) enroll(ctx context.Context) error {
	if a.cfg.EnrollToken == "" {
		return errors.New("not enrolled and no enrollment token configured")
	}
	h := a.collectHello()
	body, _ := json.Marshal(proto.EnrollRequest{Token: a.cfg.EnrollToken, Hello: h})
	req, _ := http.NewRequestWithContext(ctx, "POST", a.cfg.Server+"/api/agent/enroll", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != 200 {
		return fmt.Errorf("enrollment refused: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var er proto.EnrollResponse
	if err := json.Unmarshal(b, &er); err != nil || er.DeviceID == "" || er.Secret == "" {
		return errors.New("bad enrollment response")
	}
	c := &creds{Server: a.cfg.Server, DeviceID: er.DeviceID, Secret: er.Secret}
	if err := a.saveCreds(c); err != nil {
		return fmt.Errorf("cannot store credentials: %w", err)
	}
	a.cr = c
	a.log.Printf("enrolled as device %s (waiting for admin approval)", c.DeviceID)
	consumeEnrollToken() // do not leave the token readable in the registry
	return nil
}

func (a *Agent) authHeader() http.Header {
	h := http.Header{}
	h.Set("X-Helm-Device", a.cr.DeviceID)
	h.Set("Authorization", "Bearer "+a.cr.Secret)
	return h
}

func (a *Agent) session(ctx context.Context) error {
	if err := a.checkServerURL(); err != nil {
		return err
	}
	if a.cr == nil {
		a.cr = a.loadCreds()
	}
	if a.cr != nil && a.cr.Server != a.cfg.Server && a.cfg.EnrollToken != "" {
		a.cr = nil // reinstalled against a different server
	}
	a.setState("connecting")
	if a.cr == nil {
		if err := a.enroll(ctx); err != nil {
			return err
		}
	}
	c, err := ws.Dial(ctx, a.wsURL("/ws/agent"), ws.DialOptions{Header: a.authHeader(), TLSConfig: a.cfg.TLS})
	if err != nil {
		var he *ws.HandshakeError
		if errors.As(err, &he) && he.Status == http.StatusUnauthorized && a.cfg.EnrollToken != "" {
			// Device was removed on the server; try to enrol again with the token (if still valid).
			a.log.Printf("credentials rejected; attempting re-enrolment")
			a.cr = nil
			_ = os.Remove(a.credsPath())
		}
		return err
	}
	c.SetReadLimit(4 << 20)
	c.SetIdleTimeout(90 * time.Second)
	c.KeepAlive(25 * time.Second)
	a.mu.Lock()
	a.conn = c
	a.mu.Unlock()
	defer func() {
		c.Close(ws.CloseNormal, "")
		a.mu.Lock()
		a.conn = nil
		a.mu.Unlock()
	}()
	a.log.Printf("connected to server as %s", a.cr.DeviceID)
	a.setState("pending") // becomes "connected" when the server says the PC is approved

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { // close the connection when ctx is cancelled
		select {
		case <-sctx.Done():
			c.Close(ws.CloseGoingAway, "shutting down")
		case <-c.Done():
		}
	}()
	hello := a.collectHello()
	a.sendFrame(proto.Frame{T: proto.THello, Data: mustJSON(hello)})
	a.wasOnline.Store(true)
	if r := a.outage.end(time.Now()); r != nil {
		a.sendFrame(proto.Frame{T: proto.TAway, Data: mustJSON(r)})
	}
	go func() { // not at once: a version that connects and then crashes does not work either
		select {
		case <-sctx.Done():
		case <-time.After(guardSettle):
			a.confirmUpdate()
		}
	}()
	go a.statsLoop(sctx)
	go a.updateLoop(sctx)
	go a.macAppLoop(sctx)

	for {
		op, msg, err := c.ReadMessage()
		if err != nil {
			return err
		}
		if op != ws.OpText {
			continue
		}
		var f proto.Frame
		if json.Unmarshal(msg, &f) != nil {
			continue
		}
		switch f.T {
		case proto.TConfig:
			var cfg proto.Config
			if json.Unmarshal(f.Data, &cfg) == nil {
				a.setConfig(cfg)
			}
		case proto.TPolicy:
			var pol proto.SelfPolicy
			if json.Unmarshal(f.Data, &pol) == nil {
				a.setPolicy(pol)
				go a.selfFlush() // anything queued while the server was out of reach
			}
		case proto.TControl:
			var pol proto.ControlPolicy
			if json.Unmarshal(f.Data, &pol) == nil {
				a.setControl(pol)
			}
		case proto.TChat:
			if f.ID == proto.ChatSeen { // support has opened the conversation
				a.chatMarkRead()
				break
			}
			var p proto.ChatPush
			_ = json.Unmarshal(f.Data, &p)
			a.chatIncoming(f.ID, p)
		case proto.TTyping:
			a.chatMu.Lock()
			a.chatTyping, a.chatTyper = time.Now(), strings.Join(strings.Fields(cleanText(f.Msg, 60)), " ")
			a.chatMu.Unlock()
		case proto.TApproved:
			a.log.Printf("approved by administrator")
			a.setState("connected")
		case proto.TRevoked:
			a.log.Printf("revoked by administrator")
			a.setControl(proto.ControlPolicy{}) // nobody could lift the rules any more
		case proto.TCmd:
			a.runCommand(ctx, f)
		case proto.TOpen:
			go a.handleOpen(ctx, f)
		case proto.TDisk:
			a.diskFrame(ctx, f)
		case proto.TOpenNow, proto.TOpenStop:
			if o, ok := a.opening.Load(f.SID); ok {
				o.(*opening).tell(f.T)
			}
		}
	}
}

// sendFrame says whether the frame went out; most callers do not mind.
func (a *Agent) sendFrame(f proto.Frame) bool {
	a.mu.Lock()
	c := a.conn
	a.mu.Unlock()
	if c == nil {
		return false
	}
	b, _ := json.Marshal(f)
	return c.WriteMessage(ws.OpText, b) == nil
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func (a *Agent) statsLoop(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		st := sysStats()
		a.sendFrame(proto.Frame{T: proto.TStats, Data: mustJSON(st)})
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *Agent) collectHello() proto.Hello {
	host, _ := os.Hostname()
	osv, ed := osInfo()
	user, _ := loggedOnUser()
	macs, ips := netInfo()
	h := proto.Hello{Version: a.cfg.Version, Hostname: host, OS: helloOS(), OSVersion: osv, Edition: ed,
		Arch: runtime.GOARCH, User: user, MACs: macs, IPs: ips, ConsentMode: a.cfg.ConsentMode, CanRDP: canHostRDP(ed), Control: true, Chassis: detectChassis(ed)}
	h.Vendor, h.Model = detectMake()
	h.ChatFiles, h.ChatKey = true, a.chatPublicKey()
	h.Undone, h.Started = a.undone(), processStart.Unix()
	h.App = macAppVersion()
	return h
}

// netInfo lists the MAC and IPv4 addresses of physical-looking interfaces.
func netInfo() (macs, ips []string) {
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || len(ifc.HardwareAddr) != 6 {
			continue
		}
		n := strings.ToLower(ifc.Name)
		skip := false
		for _, bad := range []string{"vethernet", "virtualbox", "vmware", "hyper-v", "loopback", "bluetooth", "docker", "veth", "tailscale", "wsl"} {
			if strings.Contains(n, bad) {
				skip = true
			}
		}
		if skip {
			continue
		}
		addrs, _ := ifc.Addrs()
		got := false
		for _, ad := range addrs {
			if ipn, ok := ad.(*net.IPNet); ok {
				if v4 := ipn.IP.To4(); v4 != nil && !v4.IsLinkLocalUnicast() {
					ips = append(ips, v4.String())
					got = true
				}
			}
		}
		if got {
			mac := ifc.HardwareAddr.String()
			if runtime.GOOS == "darwin" {
				// A Mac wakes up for its built-in hardware address. The one the system shows can be a private,
				// rotating Wi-Fi address that the sleeping network card does not answer to.
				if hw := macHardwareAddrs()[ifc.Name]; hw != "" && hw != mac {
					macs = append(macs, hw)
				}
			}
			macs = append(macs, mac)
		}
	}
	return
}

// helloOS is the platform reported to the console: "linux" on a real Linux host, otherwise "windows"
// (development fixtures stand in for a Windows PC).
func helloOS() string {
	if realLinux() {
		return "linux"
	}
	if realMac() {
		return "darwin"
	}
	return "windows"
}

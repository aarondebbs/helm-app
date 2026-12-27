// Package proto defines the wire protocol shared by the Helm server and agent.
package proto

import "encoding/json"

// Frame types sent on the agent control WebSocket.
const (
	THello    = "hello"    // agent -> server, Data = Hello
	TStats    = "stats"    // agent -> server, Data = Stats
	TResult   = "result"   // agent -> server, answers a cmd
	TProgress = "progress" // agent -> server, progress text for a cmd
	TCmd      = "cmd"      // server -> agent
	TOpen     = "open"     // server -> agent: open a data channel
	TApproved = "approved" // server -> agent
	TRevoked  = "revoked"  // server -> agent
	TConfig   = "config"   // server -> agent: deploy profile (Data is a Config)
	TSupport  = "support"  // agent -> server: the person at the PC asked for help (Msg)
	TChat     = "chat"     // both ways: a chat message (Msg); server -> agent carries the message ID in ID
	TOpenFail = "openfail" // agent -> server: refused a TOpen (SID, Err)
	TOpenWait = "openwait" // agent -> server: the person at the PC is being asked (SID); Msg "now" when a TOpenNow may skip that
	TOpenNow  = "opennow"  // server -> agent: do not wait for the answer (SID)
	TOpenStop = "openstop" // server -> agent: the operator gave up before the channel was there (SID)
	TPolicy   = "policy"   // server -> agent: the self-management rules of the PC's plan (Data is a SelfPolicy)
	TAway     = "away"     // agent -> server: why it was away (Data is an AwayReport)
	TSelf     = "self"     // agent -> server: what self management did (Data is a []SelfEvent)
)

// Causes in an AwayReport.
const (
	AwayDNS       = "dns"
	AwayNoNet     = "no_internet"
	AwayNoLink    = "no_network"
	AwayServer    = "unreachable"
	AwayServerErr = "server_error"
	AwayTLS       = "tls"
	AwayClock     = "clock"
	AwayIdentity  = "identity"
	AwayAsleep    = "asleep"
	AwayRestart   = "restart"
	AwayLost      = "lost"
)

// AwayReport tells the server why the agent could not be connected. Times are unix seconds of the PC's clock.
type AwayReport struct {
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Channel kinds opened with TOpen.
const (
	KindScreen   = "screen"
	KindTerminal = "term"
	KindDownload = "filedl"
	KindUpload   = "fileul"
	KindTCP      = "tcp" // tunnel to the local RDP port
)

// Frame is the JSON envelope used on control and data channels.
type Frame struct {
	T    string          `json:"t"`
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name,omitempty"`
	Kind string          `json:"kind,omitempty"`
	SID  string          `json:"sid,omitempty"`
	Args json.RawMessage `json:"args,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
	Err  string          `json:"err,omitempty"`
	Msg  string          `json:"msg,omitempty"`
	Pct  int             `json:"pct,omitempty"`
}

// Hello describes an agent and its machine.
type Hello struct {
	Version     string   `json:"version"`
	Hostname    string   `json:"hostname"`
	OS          string   `json:"os"`
	OSVersion   string   `json:"osVersion"`
	Edition     string   `json:"edition"`
	Arch        string   `json:"arch"`
	User        string   `json:"user"`
	MACs        []string `json:"macs"`
	IPs         []string `json:"ips"`
	ConsentMode string   `json:"consentMode"`
	CanRDP      bool     `json:"canRdp"`
	Chassis     string   `json:"chassis,omitempty"` // pi | laptop | desktop | vm | server
	Vendor      string   `json:"vendor,omitempty"`  // maker: Dell, Lenovo, Raspberry Pi, Apple...
	Model       string   `json:"model,omitempty"`
}

// Disk is one fixed drive.
type Disk struct {
	Name  string `json:"name"`
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
}

// Stats is the periodic heartbeat payload.
type Stats struct {
	CPU         float64 `json:"cpu"`
	MemUsed     uint64  `json:"memUsed"`
	MemTotal    uint64  `json:"memTotal"`
	Disks       []Disk  `json:"disks"`
	UptimeSec   uint64  `json:"uptimeSec"`
	User        string  `json:"user"`
	UserPresent bool    `json:"userPresent"`
}

// Enrollment request / response (HTTP, before the WebSocket is used).
type EnrollRequest struct {
	Token string `json:"token"`
	Hello Hello  `json:"hello"`
}

type EnrollResponse struct {
	DeviceID string `json:"deviceId"`
	Secret   string `json:"secret"`
}

// UpdateInfo is returned by /api/agent/update.
type UpdateInfo struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Sig     string `json:"sig"` // base64 ed25519 over SignedMessage
}

// SignedMessage is the exact byte string covered by a release signature.
func SignedMessage(version, goos, arch, sha256hex string) []byte {
	return []byte("helm-agent\n" + version + "\n" + goos + "\n" + arch + "\n" + sha256hex)
}

// Command argument types shared between UI, server and agent.

type PowerArgs struct {
	Action  string `json:"action"` // shutdown, restart, sleep, hibernate, lock, logoff, cancel
	Delay   int    `json:"delay"`  // seconds, for shutdown/restart
	Message string `json:"message"`
	Force   bool   `json:"force"`
}

// ShareArgs name a network share. A PC opens it for as long as one backup copy takes.
type ShareArgs struct {
	Host  string `json:"host"`
	Share string `json:"share"`
	Sub   string `json:"sub"` // folder inside the share, with / between parts; may be empty
	User  string `json:"user"`
	Pass  string `json:"pass"`
}

type ExecArgs struct {
	Script  string `json:"script"`
	Shell   string `json:"shell"` // powershell (default), cmd, or bash on Macs and Linux
	Timeout int    `json:"timeout"`
}

type ExecResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
	TimedOut bool   `json:"timedOut"`
}

type FileEntry struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
}

// OpenArgs are the arguments of a TOpen frame (per kind).
type OpenArgs struct {
	ViewOnly  bool   `json:"viewOnly,omitempty"`  // screen
	Shell     string `json:"shell,omitempty"`     // term
	Path      string `json:"path,omitempty"`      // filedl / fileul
	Size      int64  `json:"size,omitempty"`      // fileul
	Overwrite bool   `json:"overwrite,omitempty"` // fileul
}

// Config is the deploy profile the server sends to an agent each time it connects.
// It only changes how the agent presents itself on the PC; it carries no secrets.
type Config struct {
	Org          string `json:"org,omitempty"`         // organisation name shown in the tray menu
	SupportText  string `json:"supportText,omitempty"` // how to reach whoever supports this PC
	ShowTray     bool   `json:"showTray"`              // show the icon in the notification area (Windows)
	AllowSupport bool   `json:"allowSupport"`          // the tray menu offers "Request support"
	PortalURL    string `json:"portalUrl,omitempty"`
	Accent       string `json:"accent,omitempty"` // brand colour as #rrggbb, used in the chat window
	Logo         string `json:"logo,omitempty"`   // PNG, base64; only on the wire, the agent keeps it in memory
}

// SelfPolicy is what the plan of a PC lets the agent do on its own. The agent keeps it on disk, so in "local"
// mode it keeps working while the server cannot be reached; in "connected" mode it only acts while it is online.
// Times are the PC's own local time.
type SelfPolicy struct {
	Enabled      bool     `json:"enabled"`
	Mode         string   `json:"mode"`    // "local" | "connected"
	Modules      []string `json:"modules"` // rmm, av, edr: a step only runs when the plan has the module it needs
	Updates      bool     `json:"updates"` // install system updates inside the window
	Reboot       bool     `json:"reboot"`  // restart when an update needs it
	SecurityOnly bool     `json:"securityOnly"`
	Days         []int    `json:"days"` // 0 = Sunday ... 6 = Saturday
	StartHour    int      `json:"startHour"`
	Hours        int      `json:"hours"`
	Fixes        bool     `json:"fixes"`            // apply the safe one-click fixes for failed configuration checks
	FixIDs       []string `json:"fixIds,omitempty"` // empty: every fix Helm offers
	Threats      bool     `json:"threats"`          // remove active malware, quarantine what scans find, isolate on strong EDR signals
	Upkeep       bool     `json:"upkeep"`           // update apps, restart key services that stopped, clear old temporary files
}

// SelfEvent is one thing self management did, reported to the server (queued on the PC while it is offline).
type SelfEvent struct {
	At     int64  `json:"at"`   // unix seconds
	Kind   string `json:"kind"` // updates | fixes | threats | upkeep
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Sanitize bounds everything an agent reports about itself, so a misbehaving or hostile agent cannot bloat the
// server's state or smuggle control characters into logs and reports. It returns the cleaned copy.
func (h Hello) Sanitize() Hello {
	cut := func(s string, n int) string {
		r := []rune(s)
		if len(r) > n {
			r = r[:n]
		}
		out := make([]rune, 0, len(r))
		for _, c := range r {
			if c >= 0x20 && c != 0x7f {
				out = append(out, c)
			}
		}
		return string(out)
	}
	list := func(in []string, items, n int) []string {
		var out []string
		for _, s := range in {
			if len(out) >= items {
				break
			}
			if s = cut(s, n); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	h.Version, h.Hostname, h.OS, h.OSVersion = cut(h.Version, 40), cut(h.Hostname, 100), cut(h.OS, 20), cut(h.OSVersion, 80)
	h.Edition, h.Arch, h.User, h.ConsentMode = cut(h.Edition, 80), cut(h.Arch, 20), cut(h.User, 100), cut(h.ConsentMode, 30)
	if h.Chassis != "pi" && h.Chassis != "laptop" && h.Chassis != "desktop" && h.Chassis != "vm" && h.Chassis != "server" {
		h.Chassis = ""
	}
	h.Vendor, h.Model = cut(h.Vendor, 40), cut(h.Model, 60)
	h.MACs, h.IPs = list(h.MACs, 16, 40), list(h.IPs, 32, 64)
	return h
}

// Fix is a configuration problem Helm can repair with one click (or, on a self-managing plan, on its own).
// The agent holds the commands; this list is what the console and the server know about. A test keeps the two
// in step.
type Fix struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	OS    []string `json:"os"` // windows | linux | darwin
}

var Fixes = []Fix{
	{"firewall", "Turn the firewall on", []string{"windows", "darwin"}},
	{"av_realtime", "Turn Defender real-time protection on", []string{"windows"}},
	{"av_signatures", "Update Defender definitions", []string{"windows"}},
	{"smb1", "Remove the obsolete SMBv1 protocol", []string{"windows"}},
	{"rdp", "Require Network Level Authentication for Remote Desktop", []string{"windows"}},
	{"uac", "Turn User Account Control on", []string{"windows"}},
	{"guest", "Disable the Guest account", []string{"windows", "darwin"}},
	{"gatekeeper", "Turn Gatekeeper on", []string{"darwin"}},
	{"autoupdate", "Turn on automatic update checks", []string{"darwin"}},
	{"auto_updates", "Install unattended security updates", []string{"linux"}},
	{"ntp", "Turn on network time synchronisation", []string{"linux"}},
}

// KnownFix reports whether id is a fix Helm offers on any system.
func KnownFix(id string) bool {
	for _, f := range Fixes {
		if f.ID == id {
			return true
		}
	}
	return false
}

// FixOn reports whether the fix exists for the operating system (the agent's runtime.GOOS value).
func FixOn(goos, id string) bool {
	for _, f := range Fixes {
		if f.ID == id {
			for _, o := range f.OS {
				if o == goos {
					return true
				}
			}
		}
	}
	return false
}

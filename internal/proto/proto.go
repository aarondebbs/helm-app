// Package proto defines the wire protocol shared by the Helm server and agent.
package proto

import (
	"encoding/json"
	"strings"
	"time"
)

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
	TChat     = "chat"     // both ways: a sealed chat message (Data is a ChatPush to the PC, a ChatSeal from it); server -> agent carries the message ID in ID
	TTyping   = "typing"   // both ways: somebody is writing a chat message; repeated every few seconds while they do
	TOpenFail = "openfail" // agent -> server: refused a TOpen (SID, Err)
	TOpenWait = "openwait" // agent -> server: the person at the PC is being asked (SID); Msg "now" when a TOpenNow may skip that
	TOpenNow  = "opennow"  // server -> agent: do not wait for the answer (SID)
	TOpenStop = "openstop" // server -> agent: the operator gave up before the channel was there (SID)
	TPolicy   = "policy"   // server -> agent: the self-management rules of the PC's plan (Data is a SelfPolicy)
	TAway     = "away"     // agent -> server: why it was away (Data is an AwayReport)
	TControl  = "control"  // server -> agent: which USB drives and programs the plan blocks (Data is a ControlPolicy)
	TDisk     = "disk"     // both ways: disk encryption and recovery keys (see disk.go)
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
	Control     bool     `json:"control,omitempty"`   // the agent can block USB drives and programs
	ChatFiles   bool     `json:"chatFiles,omitempty"` // the chat on this PC can show and send files
	ChatKey     []byte   `json:"chatKey,omitempty"`   // public key that chat messages for this PC are sealed with (see chatseal.go)

	Undone  *UndoneUpdate `json:"undone,omitempty"`  // the last agent update was taken back on this PC
	Started int64         `json:"started,omitempty"` // when the agent's process started (Unix time)
	App     string        `json:"app,omitempty"`     // Mac: the version of the menu-bar app, which has the chat and the screen capture
}

// UndoneUpdate is an agent version that did not work on a PC, which then went back to the one before.
type UndoneUpdate struct {
	Version string    `json:"version"`
	Why     string    `json:"why"`
	At      time.Time `json:"at"`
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
	Keep      string `json:"keep,omitempty"`      // screen: names the session; the same name again carries it on after a break, without asking
	ICE       []ICE  `json:"ice,omitempty"`       // screen: where both sides can meet on a shorter way than over the server
	Shell     string `json:"shell,omitempty"`     // term
	Path      string `json:"path,omitempty"`      // filedl / fileul
	Size      int64  `json:"size,omitempty"`      // fileul
	Overwrite bool   `json:"overwrite,omitempty"` // fileul
}

// ICE is a meeting place for the two sides of a remote screen, in the form a browser takes it.
type ICE struct {
	URLs     []string `json:"urls"`
	User     string   `json:"username"`
	Password string   `json:"credential"`
}

// Why a remote screen's data channel is closed (WebSocket close codes). A channel that closes any other way than these and the
// normal one has broken.
const (
	CloseOver    = 4001 // over for good: the person at the PC or the administrator ended it; the reason says so
	CloseCarryOn = 4002 // this PC could not go on, but the same session may be opened again; the reason says why
)

// CarryOnFor is how long after a break a remote screen may go on without asking the person at the PC again.
const CarryOnFor = 3 * time.Minute

// Config is the deploy profile the server sends to an agent each time it connects.
// It only changes how the agent presents itself on the PC; it carries no secrets.
type Config struct {
	Org          string `json:"org,omitempty"`         // organisation name shown in the tray menu
	SupportText  string `json:"supportText,omitempty"` // how to reach whoever supports this PC
	ShowTray     bool   `json:"showTray"`              // show the icon in the notification area (Windows)
	AllowSupport bool   `json:"allowSupport"`          // the tray menu offers "Request support"
	PortalURL    string `json:"portalUrl,omitempty"`
	Accent       string `json:"accent,omitempty"`      // brand colour as #rrggbb, used in the chat window
	Logo         string `json:"logo,omitempty"`        // PNG, base64; only on the wire, the agent keeps it in memory
	ChatFileMax  int64  `json:"chatFileMax,omitempty"` // largest file the chat takes, in bytes; 0 when the server takes none
	ChatKey      []byte `json:"chatKey,omitempty"`     // public key of support, for sealing chat messages; empty until support has made one
}

// ChatFile is a picture or file of a chat message, as the windows show it.
type ChatFile struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Image string `json:"image,omitempty"` // png, jpeg, gif or webp when the content really is one
	W     int    `json:"w,omitempty"`
	H     int    `json:"h,omitempty"`
}

// ChatTypingFor is how long a TTyping counts. It comes about every 3 seconds.
const ChatTypingFor = 7 * time.Second

// ChatSeen is the ID of the TChat frame that says the other side has read the conversation.
const ChatSeen = "seen"

// ImageKind looks at the first bytes of a file and says which picture format it is, or "" when it is none that every
// browser shows.
func ImageKind(head []byte) string {
	switch h := string(head); {
	case strings.HasPrefix(h, "\x89PNG\r\n\x1a\n"):
		return "png"
	case strings.HasPrefix(h, "\xff\xd8\xff"):
		return "jpeg"
	case strings.HasPrefix(h, "GIF87a"), strings.HasPrefix(h, "GIF89a"):
		return "gif"
	case len(h) >= 12 && h[:4] == "RIFF" && h[8:12] == "WEBP":
		return "webp"
	}
	return ""
}

// CleanFileName turns a name from the other side into one that is safe to save on Windows, Mac and Linux.
func CleanFileName(s string) string {
	s = strings.ToValidUTF8(s, "")
	if i := strings.LastIndexAny(s, `/\`); i >= 0 {
		s = s[i+1:]
	}
	s = strings.Map(func(r rune) rune {
		switch {
		case r < 32 || r == 127, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f: // the last ones can hide the real ending
			return -1
		case strings.ContainsRune(`<>:"|?*`, r):
			return '_'
		}
		return r
	}, s)
	s = strings.Trim(s, " .")
	if r := []rune(s); len(r) > 120 { // keep the ending
		ext := []rune("")
		if i := strings.LastIndex(s, "."); i > 0 {
			if e := []rune(s[i:]); len(e) <= 12 {
				ext = e
			}
		}
		s = string(r[:120-len(ext)]) + string(ext)
	}
	base := strings.ToUpper(s)
	if i := strings.Index(base, "."); i >= 0 {
		base = base[:i]
	}
	switch base = strings.TrimSpace(base); {
	case s == "":
		return "file"
	case base == "CON", base == "PRN", base == "AUX", base == "NUL",
		len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9':
		return "_" + s
	}
	return s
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
	Threats      bool     `json:"threats"`          // remove active malware, quarantine what scans find, isolate on a strong sign of an attack
	Upkeep       bool     `json:"upkeep"`           // update apps, restart key services that stopped, clear old temporary files
}

// SelfEvent is one thing self management did, reported to the server (queued on the PC while it is offline).
type SelfEvent struct {
	At     int64  `json:"at"`   // unix seconds
	Kind   string `json:"kind"` // updates | fixes | threats | upkeep, and from USB and app control: usb | apps
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Drive  string `json:"drive,omitempty"` // usb: the drive's identity (see DriveID), so it can be approved
	Name   string `json:"name,omitempty"`  // usb: the drive's name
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
	h.Vendor, h.Model, h.App = cut(h.Vendor, 40), cut(h.Model, 60), cut(h.App, 40)
	if h.Undone != nil {
		h.Undone = &UndoneUpdate{Version: cut(h.Undone.Version, 40), Why: cut(h.Undone.Why, 200), At: h.Undone.At}
	}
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
	// Click means the fix only runs when someone asks for it in the console, never on its own: it changes a policy
	// people at the PC may notice.
	Click bool `json:"click,omitempty"`
	// Restart means the change is complete only after the next restart.
	Restart bool `json:"restart,omitempty"`
}

var Fixes = []Fix{
	{ID: "firewall", Title: "Turn the firewall on", OS: []string{"windows", "darwin"}},
	{ID: "av_realtime", Title: "Turn Defender real-time protection on", OS: []string{"windows"}},
	{ID: "av_signatures", Title: "Update Defender definitions", OS: []string{"windows"}},
	{ID: "smb1", Title: "Remove the obsolete SMBv1 protocol", OS: []string{"windows"}, Restart: true},
	{ID: "rdp", Title: "Require Network Level Authentication for Remote Desktop", OS: []string{"windows"}},
	{ID: "uac", Title: "Turn User Account Control on", OS: []string{"windows"}, Restart: true},
	{ID: "guest", Title: "Disable the Guest account", OS: []string{"windows", "darwin"}},
	{ID: "gatekeeper", Title: "Turn Gatekeeper on", OS: []string{"darwin"}},
	{ID: "autoupdate", Title: "Turn on automatic update checks", OS: []string{"darwin"}},
	{ID: "auto_updates", Title: "Install unattended security updates", OS: []string{"linux"}},
	{ID: "ntp", Title: "Turn on network time synchronisation", OS: []string{"linux"}},
	{ID: "aslr", Title: "Turn address-space randomisation on", OS: []string{"linux"}, Click: true},
	{ID: "pw_length", Title: "Require passwords of at least 8 characters", OS: []string{"windows"}, Click: true},
	{ID: "pw_lockout", Title: "Lock an account for 10 minutes after 10 wrong passwords", OS: []string{"windows"}, Click: true},
	{ID: "wu_enabled", Title: "Turn Windows Update back on", OS: []string{"windows"}, Click: true},
	{ID: "ps2", Title: "Remove the old PowerShell 2.0", OS: []string{"windows"}, Click: true, Restart: true},
	{ID: "lsa", Title: "Turn LSA protection on", OS: []string{"windows"}, Click: true, Restart: true},
	{ID: "autologon", Title: "Turn automatic sign-in off and delete the stored password", OS: []string{"windows"}, Click: true},
}

// AutoFixes are the fixes that automation (a plan or Self management) may run on its own.
func AutoFixes() []Fix {
	out := make([]Fix, 0, len(Fixes))
	for _, f := range Fixes {
		if !f.Click {
			out = append(out, f)
		}
	}
	return out
}

// FixByID returns a fix from the list.
func FixByID(id string) (Fix, bool) {
	for _, f := range Fixes {
		if f.ID == id {
			return f, true
		}
	}
	return Fix{}, false
}

// AutoFixOn is FixOn for automation: it leaves out the fixes that need a click.
func AutoFixOn(goos, id string) bool {
	f, ok := FixByID(id)
	return ok && !f.Click && FixOn(goos, id)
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

package server

// The app store: a curated catalogue with real logos, live search of winget / Homebrew, and one-click install or
// removal on any PCs, now or at a chosen time. It reuses the deployment plumbing (runs, per-PC results): on every OS
// the "winget.install" command is the install slot, so a Mac simply receives a Homebrew id instead of a winget id.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// catApp is one catalogue entry. Winget is empty for Mac-only apps, Brew is empty for Windows-only apps
// ("cask:name" is a Homebrew app, a bare name is a command line tool). Logo is the site whose icon is shown.
type catApp struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Cat    string `json:"cat"`
	Desc   string `json:"desc"`
	Logo   string `json:"logo"`
	Winget string `json:"winget,omitempty"`
	Brew   string `json:"brew,omitempty"`
}

var appCatalogue = []catApp{
	// Browsers
	{"chrome", "Google Chrome", "Browsers", "Google's web browser", "google.com", "Google.Chrome", "cask:google-chrome"},
	{"firefox", "Mozilla Firefox", "Browsers", "Privacy-focused open source browser", "mozilla.org", "Mozilla.Firefox", "cask:firefox"},
	{"edge", "Microsoft Edge", "Browsers", "Microsoft's Chromium-based browser", "microsoft.com", "Microsoft.Edge", "cask:microsoft-edge"},
	{"brave", "Brave", "Browsers", "Browser with built-in ad blocking", "brave.com", "Brave.Brave", "cask:brave-browser"},
	{"opera", "Opera", "Browsers", "Browser with a built-in sidebar and VPN", "opera.com", "Opera.Opera", "cask:opera"},
	{"vivaldi", "Vivaldi", "Browsers", "Highly customisable browser", "vivaldi.com", "VivaldiTechnologies.Vivaldi", "cask:vivaldi"},
	// Communication
	{"zoom", "Zoom", "Communication", "Video meetings and webinars", "zoom.us", "Zoom.Zoom", "cask:zoom"},
	{"teams", "Microsoft Teams", "Communication", "Chat, calls and meetings", "microsoft.com", "Microsoft.Teams", "cask:microsoft-teams"},
	{"slack", "Slack", "Communication", "Team messaging", "slack.com", "SlackTechnologies.Slack", "cask:slack"},
	{"webex", "Webex", "Communication", "Cisco video meetings", "webex.com", "Cisco.Webex", "cask:webex"},
	{"telegram", "Telegram", "Communication", "Fast, secure messaging", "telegram.org", "Telegram.TelegramDesktop", "cask:telegram"},
	{"signal", "Signal", "Communication", "Private messaging", "signal.org", "OpenWhisperSystems.Signal", "cask:signal"},
	{"thunderbird", "Thunderbird", "Communication", "Free email client", "thunderbird.net", "Mozilla.Thunderbird", "cask:thunderbird"},
	// Office and documents
	{"m365", "Microsoft 365 Apps", "Office", "Word, Excel, PowerPoint and Outlook", "office.com", "Microsoft.Office", "cask:microsoft-office"},
	{"libreoffice", "LibreOffice", "Office", "Free office suite", "libreoffice.org", "TheDocumentFoundation.LibreOffice", "cask:libreoffice"},
	{"acrobat", "Adobe Acrobat Reader", "Office", "Open and sign PDF files", "adobe.com", "Adobe.Acrobat.Reader.64-bit", "cask:adobe-acrobat-reader"},
	{"sumatra", "SumatraPDF", "Office", "Light PDF and e-book reader", "sumatrapdfreader.org", "SumatraPDF.SumatraPDF", ""},
	{"notepadpp", "Notepad++", "Office", "Text and code editor", "notepad-plus-plus.org", "Notepad++.Notepad++", ""},
	// Cloud storage
	{"dropbox", "Dropbox", "Cloud storage", "File sync and sharing", "dropbox.com", "Dropbox.Dropbox", "cask:dropbox"},
	{"gdrive", "Google Drive", "Cloud storage", "Google's file sync", "drive.google.com", "Google.GoogleDrive", "cask:google-drive"},
	{"nextcloud", "Nextcloud", "Cloud storage", "Self-hosted file sync client", "nextcloud.com", "Nextcloud.NextcloudDesktop", "cask:nextcloud"},
	// Security
	{"bitwarden", "Bitwarden", "Security", "Open source password manager", "bitwarden.com", "Bitwarden.Bitwarden", "cask:bitwarden"},
	{"1password", "1Password", "Security", "Password manager", "1password.com", "AgileBits.1Password", "cask:1password"},
	{"keepassxc", "KeePassXC", "Security", "Offline password manager", "keepassxc.org", "KeePassXCTeam.KeePassXC", "cask:keepassxc"},
	{"malwarebytes", "Malwarebytes", "Security", "Malware scanner and remover", "malwarebytes.com", "Malwarebytes.Malwarebytes", "cask:malwarebytes"},
	{"tailscale", "Tailscale", "Security", "Private network between your devices", "tailscale.com", "Tailscale.Tailscale", "cask:tailscale-app"},
	{"wireguard", "WireGuard", "Security", "Fast, modern VPN", "wireguard.com", "WireGuard.WireGuard", ""},
	// Utilities
	{"7zip", "7-Zip", "Utilities", "File archiver", "7-zip.org", "7zip.7zip", ""},
	{"powertoys", "PowerToys", "Utilities", "Microsoft's power-user tools", "microsoft.com", "Microsoft.PowerToys", ""},
	{"everything", "Everything", "Utilities", "Instant file search", "voidtools.com", "voidtools.Everything", ""},
	{"treesize", "TreeSize Free", "Utilities", "See what is using disk space", "jam-software.com", "JAMSoftware.TreeSize.Free", ""},
	{"sharex", "ShareX", "Utilities", "Screenshots and screen recording", "getsharex.com", "ShareX.ShareX", ""},
	{"greenshot", "Greenshot", "Utilities", "Simple screenshot tool", "getgreenshot.org", "Greenshot.Greenshot", ""},
	{"rufus", "Rufus", "Utilities", "Make bootable USB drives", "rufus.ie", "Rufus.Rufus", ""},
	{"etcher", "balenaEtcher", "Utilities", "Write disk images to USB or SD cards", "etcher.balena.io", "Balena.Etcher", "cask:balenaetcher"},
	{"rectangle", "Rectangle", "Utilities", "Window snapping for Mac", "rectangleapp.com", "", "cask:rectangle"},
	// Remote and IT
	{"anydesk", "AnyDesk", "Remote and IT", "Remote desktop", "anydesk.com", "AnyDeskSoftwareGmbH.AnyDesk", "cask:anydesk"},
	{"teamviewer", "TeamViewer", "Remote and IT", "Remote support", "teamviewer.com", "TeamViewer.TeamViewer", "cask:teamviewer"},
	{"rustdesk", "RustDesk", "Remote and IT", "Open source remote desktop", "rustdesk.com", "RustDesk.RustDesk", "cask:rustdesk"},
	{"wireshark", "Wireshark", "Remote and IT", "Network protocol analyser", "wireshark.org", "WiresharkFoundation.Wireshark", "cask:wireshark-app"},
	{"putty", "PuTTY", "Remote and IT", "SSH and telnet client", "putty.org", "PuTTY.PuTTY", ""},
	{"winscp", "WinSCP", "Remote and IT", "SFTP and SCP file transfer", "winscp.net", "WinSCP.WinSCP", ""},
	{"filezilla", "FileZilla", "Remote and IT", "FTP and SFTP client", "filezilla-project.org", "TimKosse.FileZilla.Client", "cask:filezilla"},
	{"cyberduck", "Cyberduck", "Remote and IT", "Cloud and server file browser", "cyberduck.io", "Iterate.Cyberduck", "cask:cyberduck"},
	{"hwinfo", "HWiNFO", "Remote and IT", "Detailed hardware information", "hwinfo.com", "REALiX.HWiNFO", ""},
	{"crystaldisk", "CrystalDiskInfo", "Remote and IT", "Drive health monitor", "crystalmark.info", "CrystalDewWorld.CrystalDiskInfo", ""},
	// Media
	{"vlc", "VLC media player", "Media", "Plays almost any video or audio file", "videolan.org", "VideoLAN.VLC", "cask:vlc"},
	{"obs", "OBS Studio", "Media", "Screen recording and live streaming", "obsproject.com", "OBSProject.OBSStudio", "cask:obs"},
	{"audacity", "Audacity", "Media", "Audio recorder and editor", "audacityteam.org", "Audacity.Audacity", "cask:audacity"},
	{"handbrake", "HandBrake", "Media", "Video converter", "handbrake.fr", "HandBrake.HandBrake", "cask:handbrake-app"},
	{"kodi", "Kodi", "Media", "Home media centre", "kodi.tv", "XBMCFoundation.Kodi", "cask:kodi"},
	{"irfanview", "IrfanView", "Media", "Fast image viewer", "irfanview.com", "IrfanSkiljan.IrfanView", ""},
	// Creative
	{"gimp", "GIMP", "Creative", "Image editor", "gimp.org", "GIMP.GIMP.3", "cask:gimp"},
	{"inkscape", "Inkscape", "Creative", "Vector graphics editor", "inkscape.org", "Inkscape.Inkscape", "cask:inkscape"},
	{"krita", "Krita", "Creative", "Digital painting", "krita.org", "KDE.Krita", "cask:krita"},
	{"blender", "Blender", "Creative", "3D modelling and animation", "blender.org", "BlenderFoundation.Blender", "cask:blender"},
	{"paintnet", "Paint.NET", "Creative", "Simple image editor", "getpaint.net", "dotPDN.PaintDotNet", ""},
	// Developer
	{"vscode", "Visual Studio Code", "Developer", "Code editor", "code.visualstudio.com", "Microsoft.VisualStudioCode", "cask:visual-studio-code"},
	{"git", "Git", "Developer", "Version control", "git-scm.com", "Git.Git", "git"},
	{"githubdesktop", "GitHub Desktop", "Developer", "Git with a friendly interface", "desktop.github.com", "GitHub.GitHubDesktop", "cask:github"},
	{"python", "Python 3.12", "Developer", "Python programming language", "python.org", "Python.Python.3.12", "python@3.12"},
	{"node", "Node.js (LTS)", "Developer", "JavaScript runtime", "nodejs.org", "OpenJS.NodeJS.LTS", "node"},
	{"docker", "Docker Desktop", "Developer", "Run containers on a PC", "docker.com", "Docker.DockerDesktop", "cask:docker-desktop"},
	{"postman", "Postman", "Developer", "API testing", "postman.com", "Postman.Postman", "cask:postman"},
	{"terminal", "Windows Terminal", "Developer", "Modern Windows command line", "microsoft.com", "Microsoft.WindowsTerminal", ""},
	{"iterm2", "iTerm2", "Developer", "Terminal for Mac", "iterm2.com", "", "cask:iterm2"},
}

var (
	reCatWinget = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)
	reCatBrew   = regexp.MustCompile(`^(cask:)?[A-Za-z0-9][A-Za-z0-9@+._-]{0,80}(/[A-Za-z0-9][A-Za-z0-9@+._-]{0,80}){0,2}$`)
	reLogoHost  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?){1,4}$`)
)

func (s *Server) handleAppCatalogue(w http.ResponseWriter, r *http.Request, sess *session) {
	writeJSON(w, 200, appCatalogue)
}

// ---- logos ----

// Real logos come from the public favicon services of Google and DuckDuckGo, fetched by the server (so the browser never
// talks to them) and kept in memory. A missing logo is remembered for a few hours; the console then draws a letter tile.
type logoEntry struct {
	data []byte
	ctyp string
	at   time.Time
}

var (
	logoMu    sync.Mutex
	logoCache = map[string]*logoEntry{}
	logoHTTP  = &http.Client{Timeout: 8 * time.Second}
)

func fetchLogo(host string) (*logoEntry, error) {
	sources := []string{
		"https://t3.gstatic.com/faviconV2?client=SOCIAL&type=FAVICON&url=" + url.QueryEscape("https://"+host) + "&size=128",
		"https://icons.duckduckgo.com/ip3/" + host + ".ico",
	}
	for _, u := range sources {
		resp, err := logoHTTP.Get(u)
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
		resp.Body.Close()
		if resp.StatusCode != 200 || len(b) < 80 {
			continue
		}
		ct := http.DetectContentType(b)
		switch ct {
		case "image/png", "image/jpeg", "image/gif", "image/webp", "image/x-icon", "image/vnd.microsoft.icon":
			return &logoEntry{data: b, ctyp: ct, at: time.Now()}, nil
		}
	}
	return nil, errors.New("no logo")
}

func (s *Server) handleAppLogo(w http.ResponseWriter, r *http.Request, sess *session) {
	host := strings.ToLower(r.PathValue("host"))
	if !reLogoHost.MatchString(host) {
		http.NotFound(w, r)
		return
	}
	logoMu.Lock()
	e := logoCache[host]
	logoMu.Unlock()
	if e != nil && (len(e.data) > 0 && time.Since(e.at) < 7*24*time.Hour || len(e.data) == 0 && time.Since(e.at) < 6*time.Hour) {
		serveLogo(w, r, e)
		return
	}
	got, err := fetchLogo(host)
	if err != nil {
		got = &logoEntry{at: time.Now()}
	}
	logoMu.Lock()
	if len(logoCache) > 600 {
		logoCache = map[string]*logoEntry{}
	}
	logoCache[host] = got
	logoMu.Unlock()
	serveLogo(w, r, got)
}

func serveLogo(w http.ResponseWriter, r *http.Request, e *logoEntry) {
	if len(e.data) == 0 {
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", e.ctyp)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=604800")
	_, _ = w.Write(e.data)
}

// ---- live search ----

func (s *Server) handleAppSearch(w http.ResponseWriter, r *http.Request, sess *session) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	osName := r.URL.Query().Get("os")
	if len(q) < 2 || len(q) > 60 {
		writeErr(w, 400, "type at least 2 letters to search")
		return
	}
	want := ""
	if osName == "darwin" {
		want = "darwin"
	}
	var dev *Device
	for _, d := range filterOS(s.st.devices(), want) {
		if d.Approved && s.hub.online(d.ID) != nil {
			d := d
			dev = &d
			break
		}
	}
	if dev == nil {
		who := "Windows PC"
		if want == "darwin" {
			who = "Mac"
		}
		writeErr(w, 409, "Searching needs one "+who+" to be online. The catalogue above works without that.")
		return
	}
	args, _ := json.Marshal(map[string]string{"q": q})
	raw, err := s.callCmd(dev.ID, "app.search", args, sess.User)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	var out struct {
		Hits []struct {
			Name    string `json:"name"`
			ID      string `json:"id"`
			Version string `json:"version"`
			Source  string `json:"source"`
		} `json:"hits"`
	}
	if json.Unmarshal(raw, &out) != nil {
		writeErr(w, 502, "the PC gave an answer Helm could not read")
		return
	}
	writeJSON(w, 200, map[string]any{"os": map[bool]string{true: "darwin", false: "windows"}[want == "darwin"], "via": dev.Name, "hits": out.Hits})
}

// ---- push ----

type appItem struct {
	Name   string `json:"name"`
	Winget string `json:"winget"`
	Brew   string `json:"brew"`
}

// AppJob is an install or removal waiting for its start time.
type AppJob struct {
	ID      string    `json:"id"`
	Items   []appItem `json:"items"`
	Action  string    `json:"action"`
	Target  Target    `json:"target"`
	At      time.Time `json:"at"`
	By      string    `json:"by,omitempty"`
	Created time.Time `json:"created"`
}

func validAppItems(items []appItem) error {
	if len(items) == 0 || len(items) > 20 {
		return errors.New("choose between 1 and 20 apps")
	}
	for _, it := range items {
		if strings.TrimSpace(it.Name) == "" || len(it.Name) > 80 {
			return errors.New("every app needs a name")
		}
		if it.Winget == "" && it.Brew == "" {
			return fmt.Errorf("%s has no package id", it.Name)
		}
		if it.Winget != "" && !reCatWinget.MatchString(it.Winget) {
			return fmt.Errorf("%s: bad Windows package id", it.Name)
		}
		if it.Brew != "" && (!reCatBrew.MatchString(it.Brew) || strings.Contains(it.Brew, "..")) {
			return fmt.Errorf("%s: bad Mac package id", it.Name)
		}
	}
	return nil
}

// startApps creates one run per app and runs them one after another (a PC can only do one install at a time).
// It reports how many machines were left out because the app has no package for their system.
func (s *Server) startApps(items []appItem, action string, target Target, actor string) (runs []string, left []string) {
	devs := s.resolveTarget(target)
	win, mac := filterOS(devs, ""), filterOS(devs, "darwin")
	if n := len(devs) - len(win) - len(mac); n > 0 {
		left = append(left, fmt.Sprintf("%d Linux machine(s) are not supported here", n))
	}
	type job struct {
		run  *Run
		devs []Device
		spec runSpec
	}
	var jobs []job
	verb, cmd := "Install ", "winget.install"
	if action == "uninstall" {
		verb, cmd = "Uninstall ", "winget.uninstall"
	}
	for _, it := range items {
		var targets []Device
		args := map[string]string{}
		for _, grp := range []struct {
			ds []Device
			id string
			os string
		}{{win, it.Winget, "Windows PC"}, {mac, it.Brew, "Mac"}} {
			if len(grp.ds) == 0 {
				continue
			}
			if grp.id == "" {
				left = append(left, fmt.Sprintf("%s has no %s package (%d skipped)", it.Name, grp.os, len(grp.ds)))
				continue
			}
			for _, d := range grp.ds {
				targets = append(targets, d)
			}
		}
		if len(targets) == 0 {
			continue
		}
		// one run can carry one argument set, so Windows and Mac machines get their own run when the ids differ
		byID := map[string][]Device{}
		for _, d := range targets {
			id := it.Winget
			if d.Hello != nil && d.Hello.OS == "darwin" {
				id = it.Brew
			}
			byID[id] = append(byID[id], d)
		}
		ids := make([]string, 0, len(byID))
		for id := range byID {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			args["id"] = id
			raw, _ := json.Marshal(args)
			spec := runSpec{Kind: "deploy", Trigger: "manual", Title: verb + it.Name, Cmd: cmd, Args: raw}
			run := s.newRun(spec, byID[id])
			jobs = append(jobs, job{run: run, devs: byID[id], spec: spec})
			runs = append(runs, run.ID)
		}
	}
	go func() {
		for _, j := range jobs {
			s.execRun(j.run, j.devs, j.spec, actor)
		}
	}()
	return runs, left
}

func (s *Server) handleAppPush(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct {
		Items  []appItem `json:"items"`
		Action string    `json:"action"`
		Target Target    `json:"target"`
		At     string    `json:"at"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Action != "install" && req.Action != "uninstall" {
		writeErr(w, 400, "choose install or uninstall")
		return
	}
	if err := validAppItems(req.Items); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if !validTarget(req.Target) {
		writeErr(w, 400, "choose at least one PC")
		return
	}
	names := make([]string, len(req.Items))
	for i, it := range req.Items {
		names[i] = it.Name
	}
	if req.At != "" {
		at, err := time.Parse(time.RFC3339, req.At)
		if err != nil || at.Before(time.Now().Add(30*time.Second)) || at.After(time.Now().Add(31*24*time.Hour)) {
			writeErr(w, 400, "choose a start time between a minute and 30 days from now")
			return
		}
		job := &AppJob{ID: randHex(6), Items: req.Items, Action: req.Action, Target: req.Target, At: at.UTC(), Created: time.Now().UTC()}
		s.db.update(func(d *dbData) { d.AppJobs = append(d.AppJobs, job) })
		s.record(r, "deploy", "", fmt.Sprintf("Scheduled %s of %s for %s", req.Action, strings.Join(names, ", "), at.Format("2006-01-02 15:04")))
		writeJSON(w, 200, map[string]any{"scheduled": job})
		return
	}
	runs, left := s.startApps(req.Items, req.Action, req.Target, sess.User)
	if len(runs) == 0 {
		msg := "no machine matches"
		if len(left) > 0 {
			msg = strings.Join(left, "; ")
		}
		writeErr(w, 400, msg)
		return
	}
	s.record(r, "deploy", "", fmt.Sprintf("%s %s", strings.ToUpper(req.Action[:1])+req.Action[1:], strings.Join(names, ", ")))
	writeJSON(w, 200, map[string]any{"runs": runs, "left": left})
}

func (s *Server) handleAppJobs(w http.ResponseWriter, r *http.Request, sess *session) {
	out := []AppJob{}
	s.db.view(func(d *dbData) {
		for _, j := range d.AppJobs {
			out = append(out, *j)
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	writeJSON(w, 200, out)
}

func (s *Server) handleAppJobCancel(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	found := false
	s.db.update(func(d *dbData) {
		for i, j := range d.AppJobs {
			if j.ID == id {
				d.AppJobs = append(d.AppJobs[:i], d.AppJobs[i+1:]...)
				found = true
				return
			}
		}
	})
	if !found {
		writeErr(w, 404, "that job already ran or was cancelled")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// runDueAppJobs starts scheduled installs whose time has come.
func (s *Server) runDueAppJobs() {
	var due []*AppJob
	now := time.Now()
	s.db.change(func(d *dbData) bool {
		keep := d.AppJobs[:0]
		for _, j := range d.AppJobs {
			if !j.At.After(now) {
				due = append(due, j)
			} else {
				keep = append(keep, j)
			}
		}
		d.AppJobs = keep
		return len(due) > 0
	})
	for _, j := range due {
		s.startApps(j.Items, j.Action, j.Target, "schedule:apps")
	}
}

// handleSoftwareRemove removes one program, picked from the installed-software list, from the PCs that have it.
// It uses the program's own uninstaller on the PC (see the agent's software.uninstall).
func (s *Server) handleSoftwareRemove(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct {
		Name    string   `json:"name"`
		Version string   `json:"version"`
		Devices []string `json:"devices"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 200 || len(req.Version) > 80 {
		writeErr(w, 400, "choose a program to remove")
		return
	}
	if len(req.Devices) == 0 || len(req.Devices) > 500 {
		writeErr(w, 400, "choose at least one PC")
		return
	}
	devs := s.resolveTarget(Target{Devices: req.Devices})
	var mac, ok []Device
	for _, d := range devs {
		if d.Hello != nil && d.Hello.OS == "darwin" {
			mac = append(mac, d)
			continue
		}
		ok = append(ok, d)
	}
	if len(ok) == 0 {
		writeErr(w, 400, "programs on a Mac cannot be removed by name: use the App store tab for Homebrew apps")
		return
	}
	raw, _ := json.Marshal(map[string]string{"name": req.Name, "version": req.Version})
	spec := runSpec{Kind: "deploy", Trigger: "manual", Title: "Remove " + req.Name, Cmd: "software.uninstall", Args: raw}
	run := s.newRun(spec, ok)
	go s.execRun(run, ok, spec, sess.User)
	s.record(r, "deploy", "", fmt.Sprintf("Removed %s from %s", req.Name, plural(len(ok), "PC")))
	left := []string{}
	if len(mac) > 0 {
		left = append(left, fmt.Sprintf("%s skipped (Macs cannot remove programs by name)", plural(len(mac), "Mac")))
	}
	writeJSON(w, 200, map[string]any{"runs": []string{run.ID}, "left": left})
}

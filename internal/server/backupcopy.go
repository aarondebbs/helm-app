package server

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"helm/internal/proto"
	"helm/internal/ws"
)

// Backup copies off the server. The newest daily backup is encrypted with a passphrase of the owner and stored on one or
// more managed PCs, so a dead SD card does not take every backup with it. The PC only ever sees the encrypted file.
//
// File layout: magic (8) | PBKDF2 rounds (4, big endian) | salt (16) | nonce (12) | AES-256-GCM of the zip. The first 40
// bytes are authenticated too. The passphrase alone opens a file, on any server.

const (
	copyMagic   = "HELMBK1\n"
	copyHeader  = 8 + 4 + 16 + 12
	copyExt     = ".helmbackup"
	copyKeep    = 14
	copyMaxPCs  = 3
	copyRetry   = time.Hour
	copyOverdue = 72 * time.Hour
	copyMinPass = 12
)

var reCopyName = regexp.MustCompile(`^helm-backup-[0-9]{8}-[0-9]{6}\.helmbackup$`)

// BackupCopy is the setting. The key made from the passphrase is kept, not the passphrase.
type BackupCopy struct {
	Enabled bool                  `json:"enabled"`
	Devices []string              `json:"devices"`
	Folder  string                `json:"folder"`          // empty: a folder of Helm's own on each PC
	Share   *CopyShare            `json:"share,omitempty"` // a network share instead of a folder on the PCs
	Since   time.Time             `json:"since"`
	Iter    int                   `json:"iter,omitempty"`
	Salt    []byte                `json:"salt,omitempty"`
	Key     []byte                `json:"key,omitempty"`
	State   map[string]*CopyState `json:"state,omitempty"` // device id, or "share" -> how its copies are doing
}

// CopyShare is a network share. One of the chosen PCs opens it with this name and password for each copy.
type CopyShare struct {
	Address string `json:"address"` // as the owner typed it: \\nas\backups\helm or smb://nas/backups/helm
	User    string `json:"user"`
	Pass    string `json:"pass"`
}

const shareState = "share"

// parseShare takes \\host\share\folder, //host/share/folder and smb://host/share/folder.
func parseShare(addr string) (proto.ShareArgs, error) {
	a := strings.ReplaceAll(strings.TrimSpace(addr), `\`, "/")
	if len(a) > 6 && strings.EqualFold(a[:6], "smb://") {
		a = a[4:]
	}
	var out proto.ShareArgs
	bad := errors.New(`enter the share as \\computer\share or smb://computer/share`)
	if !strings.HasPrefix(a, "//") || len(a) > 500 {
		return out, bad
	}
	p := strings.Split(strings.Trim(a, "/"), "/")
	if len(p) < 2 || !reShareHost.MatchString(p[0]) {
		return out, bad
	}
	for _, x := range p[1:] {
		if !reSharePart.MatchString(x) || x == "." || x == ".." {
			return out, bad
		}
	}
	out.Host, out.Share, out.Sub = p[0], p[1], strings.Join(p[2:], "/")
	return out, nil
}

var (
	reShareHost = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,250}[A-Za-z0-9])?$`)
	reSharePart = regexp.MustCompile(`^[^/\\:*?"<>|\x00-\x1f%]{1,200}$`)
)

// CopyState is how the copies on one PC are doing.
type CopyState struct {
	Name  string    `json:"name"` // the backup that was stored last
	At    time.Time `json:"at"`
	Tried time.Time `json:"tried"`
	Err   string    `json:"err,omitempty"`
	Path  string    `json:"path,omitempty"`
}

func copyKey(pass string, salt []byte, iter int) ([]byte, error) {
	return pbkdf2.Key(sha256.New, pass, salt, iter, 32)
}

func sealCopy(plain, key, salt []byte, iter int) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, copyHeader+len(plain)+g.Overhead())
	out = append(out, copyMagic...)
	out = binary.BigEndian.AppendUint32(out, uint32(iter))
	out = append(out, salt...)
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out = append(out, nonce...)
	return g.Seal(out, nonce, plain, out[:copyHeader]), nil
}

func isCopy(b []byte) bool { return bytes.HasPrefix(b, []byte(copyMagic)) }

var errCopyPass = errors.New("wrong passphrase, or the file is damaged")

func openCopy(b []byte, pass string) ([]byte, error) {
	if !isCopy(b) || len(b) < copyHeader+16 {
		return nil, errors.New("not an encrypted Helm backup")
	}
	iter := binary.BigEndian.Uint32(b[8:12])
	if iter < 1000 || iter > 5_000_000 { // a made-up file must not keep the server busy for hours
		return nil, errors.New("not an encrypted Helm backup")
	}
	key, err := copyKey(pass, b[12:28], int(iter))
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	plain, err := g.Open(nil, b[28:copyHeader], b[copyHeader:], b[:copyHeader])
	if err != nil {
		return nil, errCopyPass
	}
	return plain, nil
}

// ---- storing a copy on a PC ----

func deviceOS(d Device) string {
	if d.Hello == nil {
		return "windows"
	}
	return d.Hello.OS
}

func copyFolder(goos, folder string) string {
	if folder != "" {
		return folder
	}
	switch goos {
	case "darwin":
		return "/Users/Shared/Helm Backups"
	case "linux":
		return "/var/lib/helm-backups"
	}
	return `C:\ProgramData\Helm Backups`
}

// joinOn adds a name to a folder on a PC, in the way that PC writes paths.
func joinOn(dir, name string) string {
	if strings.Contains(dir, "/") && !strings.Contains(dir, `\`) {
		return strings.TrimRight(dir, "/") + "/" + name
	}
	return strings.TrimRight(dir, `\`) + `\` + name
}

// runOn sends a command to a PC and waits for its answer.
func (s *Server) runOn(id, name string, args any, wait time.Duration) (json.RawMessage, error) {
	b, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	j, err := s.hub.dispatch(id, name, b, "backup copy")
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(name, "share.") {
		s.hub.scrubArgs(j.ID) // holds the password of the share
	}
	j = s.hub.wait(j.ID, wait)
	switch {
	case j == nil || j.Status == "running":
		return nil, errors.New("the PC did not answer in time")
	case j.Status != "ok":
		return nil, errors.New(j.Err)
	}
	return j.Data, nil
}

func (s *Server) sendFile(id, path string, b []byte) error {
	ac, err := s.hub.openChannel(id, proto.KindUpload, proto.OpenArgs{Path: path, Size: int64(len(b)), Overwrite: true}, 30*time.Second)
	if err != nil {
		return err
	}
	defer ac.Close(ws.CloseNormal, "")
	ac.SetIdleTimeout(2 * time.Minute)
	answer := func(want string) error {
		f, _, _, err := readCtl(ac)
		if err != nil {
			return errors.New("the PC closed the connection")
		}
		if f.T != want {
			if f.Msg != "" {
				return errors.New(f.Msg)
			}
			return errors.New("the PC did not accept the file")
		}
		return nil
	}
	if err := answer("ready"); err != nil {
		return err
	}
	for i := 0; i < len(b); i += 256 << 10 {
		if err := ac.WriteMessage(ws.OpBinary, b[i:min(i+256<<10, len(b))]); err != nil {
			return errors.New("the PC closed the connection")
		}
	}
	if err := ac.WriteText(`{"t":"end"}`); err != nil {
		return errors.New("the PC closed the connection")
	}
	return answer("done")
}

// fetchFile reads a file back from a PC. It stops at limit bytes.
func (s *Server) fetchFile(id, path string, limit int) ([]byte, error) {
	ac, err := s.hub.openChannel(id, proto.KindDownload, proto.OpenArgs{Path: path}, 30*time.Second)
	if err != nil {
		return nil, err
	}
	defer ac.Close(ws.CloseNormal, "")
	ac.SetIdleTimeout(2 * time.Minute)
	ac.SetReadLimit(8 << 20)
	f, _, _, err := readCtl(ac)
	if err != nil || f.T != "meta" {
		return nil, errors.New("the PC could not read the file back")
	}
	var out []byte
	for {
		op, d, err := ac.ReadMessage()
		if err != nil {
			return nil, errors.New("the PC closed the connection")
		}
		if op == ws.OpBinary {
			if len(out)+len(d) > limit {
				return nil, errors.New("the file on the PC is larger than what was sent")
			}
			out = append(out, d...)
			continue
		}
		var cf proto.Frame
		_ = json.Unmarshal(d, &cf)
		if cf.T == "end" {
			return out, nil
		}
		return nil, errors.New("the PC could not read the file back")
	}
}

// storeCopy puts one encrypted backup on a PC, reads it back to be sure, and removes old copies. It returns the path.
func (s *Server) storeCopy(d Device, set BackupCopy, name string, sealed []byte) (string, error) {
	goos := deviceOS(d)
	if set.Share == nil {
		return s.storeCopyIn(d, copyFolder(goos, set.Folder), name, sealed)
	}
	args, err := parseShare(set.Share.Address)
	if err != nil {
		return "", err
	}
	args.User, args.Pass = set.Share.User, set.Share.Pass
	b, err := s.runOn(d.ID, "share.open", args, 80*time.Second)
	if err != nil {
		if strings.Contains(err.Error(), "unknown command") {
			err = errors.New("the Helm agent on " + d.Name + " is too old for network shares; update it first")
		}
		return "", err
	}
	defer func() { _, _ = s.runOn(d.ID, "share.close", args, time.Minute) }()
	var r struct{ Dir string }
	if json.Unmarshal(b, &r) != nil || r.Dir == "" {
		return "", errors.New("the PC did not say where the share is")
	}
	if _, err := s.storeCopyIn(d, r.Dir, name, sealed); err != nil {
		return "", err
	}
	return joinOn(set.Share.Address, name), nil
}

func (s *Server) storeCopyIn(d Device, dir, name string, sealed []byte) (string, error) {
	if _, err := s.runOn(d.ID, "file.list", map[string]string{"path": dir}, time.Minute); err != nil {
		if errors.Is(err, errOffline) || errors.Is(err, errModule) || errors.Is(err, errPending) {
			return "", err
		}
		if _, err := s.runOn(d.ID, "file.mkdir", map[string]string{"path": dir}, 30*time.Second); err != nil {
			return "", fmt.Errorf("the folder %s could not be opened or made: %w", dir, err)
		}
	}
	path := joinOn(dir, name)
	if err := s.sendFile(d.ID, path, sealed); err != nil {
		return "", err
	}
	back, err := s.fetchFile(d.ID, path, len(sealed))
	if err != nil {
		return "", err
	}
	if !bytes.Equal(back, sealed) {
		return "", errors.New("the copy on the PC differs from what was sent; its drive may be failing")
	}
	s.pruneCopies(d.ID, dir)
	return path, nil
}

// pruneCopies keeps the newest copies on a PC. Only files with the exact name of a copy are touched.
func (s *Server) pruneCopies(id, dir string) {
	data, err := s.runOn(id, "file.list", map[string]string{"path": dir}, time.Minute)
	if err != nil {
		return
	}
	var l struct{ Entries []proto.FileEntry }
	if json.Unmarshal(data, &l) != nil {
		return
	}
	var names []string
	for _, e := range l.Entries {
		if !e.Dir && reCopyName.MatchString(e.Name) {
			names = append(names, e.Name)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names))) // the date is in the name
	for i, n := range names {
		if i >= copyKeep {
			_, _ = s.runOn(id, "file.delete", map[string]string{"path": joinOn(dir, n)}, 30*time.Second)
		}
	}
}

// copyBackups brings every chosen PC up to date with the newest daily backup. With force it does not wait after a failure.
func (s *Server) copyBackups(force bool) {
	s.copyMu.Lock()
	defer s.copyMu.Unlock()
	started := time.Now().UTC()
	set := s.db.settings().BackupCopy
	if !set.Enabled || len(set.Key) == 0 {
		return
	}
	newest := ""
	for _, b := range s.listBackups() {
		if backupKind(b.Name) == "backup" && strings.TrimSuffix(b.Name, ".zip") > strings.TrimSuffix(newest, ".zip") {
			newest = b.Name
		}
	}
	if newest == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(s.backupDir(), newest))
	if err != nil {
		s.log.Printf("backup copy: %v", err)
		return
	}
	var sealed []byte
	file := strings.TrimSuffix(newest, ".zip") + copyExt
	for _, id := range set.Devices {
		select {
		case <-s.stop:
			return
		default:
		}
		d, ok := s.st.device(id)
		if !ok || s.hub.online(id) == nil {
			continue
		}
		key := id
		if set.Share != nil {
			key = shareState // one copy is enough; the next PC is only asked when this one fails
		}
		st := CopyState{}
		s.db.view(func(x *dbData) {
			if p := x.Settings.BackupCopy.State[key]; p != nil {
				st = *p
			}
		})
		if st.Name == newest || !force && st.Err != "" && st.Tried.Before(started) && started.Sub(st.Tried) < copyRetry {
			continue
		}
		if sealed == nil {
			if sealed, err = sealCopy(b, set.Key, set.Salt, set.Iter); err != nil {
				s.log.Printf("backup copy: %v", err)
				return
			}
		}
		path, err := s.storeCopy(d, set, file, sealed)
		now := time.Now().UTC()
		st.Tried, st.Err = now, ""
		if err != nil {
			st.Err = clip(err.Error(), 300)
			s.log.Printf("backup copy to %s: %v", d.Name, err)
		} else {
			st.Name, st.At, st.Path = newest, now, path
		}
		s.db.update(func(x *dbData) {
			c := &x.Settings.BackupCopy
			if !c.sameTarget(set) || !containsStr(c.Devices, id) {
				return // changed meanwhile: this copy is not what is wanted any more
			}
			next := map[string]*CopyState{key: &st} // a new map: readers may still hold the old one
			for k, v := range c.State {
				if k != key {
					next[k] = v
				}
			}
			c.State = next
		})
	}
}

// sameTarget reports whether copies made for o are still good for c.
func (c BackupCopy) sameTarget(o BackupCopy) bool {
	addr := func(x BackupCopy) string {
		if x.Share == nil {
			return ""
		}
		return x.Share.Address
	}
	return bytes.Equal(c.Key, o.Key) && c.Folder == o.Folder && addr(c) == addr(o)
}

func (s *Server) copyConditions(set Settings, devs []Device, now time.Time) []cond {
	c := set.BackupCopy
	if !c.Enabled {
		return nil
	}
	name := map[string]string{}
	for _, d := range devs {
		name[d.ID] = d.Name
	}
	var out []cond
	if c.Share != nil {
		last, why := c.Since, "None of the chosen PCs was online when a copy was due."
		if st := c.State[shareState]; st != nil {
			if st.At.After(last) {
				last = st.At
			}
			if st.Err != "" {
				why = "Last problem: " + st.Err
			}
		}
		if now.Sub(last) >= copyOverdue {
			out = append(out, cond{rule: RuleServer, key: "server:copy:share", sev: "warning", title: "No recent backup copy on the network share", detail: why})
		}
		return out
	}
	for _, id := range c.Devices {
		last, why := c.Since, "It was offline whenever a copy was due."
		if st := c.State[id]; st != nil {
			if st.At.After(last) {
				last = st.At
			}
			if st.Err != "" {
				why = "Last problem: " + st.Err
			}
		}
		n, ok := name[id]
		if !ok {
			n, why = "a removed PC", "Choose another PC under Settings, Backups and health."
		} else if now.Sub(last) < copyOverdue {
			continue
		}
		out = append(out, cond{RuleServer, "server:copy:" + id, id, n, "warning", "No recent backup copy on " + n, why})
	}
	return out
}

// ---- API ----

type copyView struct {
	Enabled  bool                  `json:"enabled"`
	Devices  []string              `json:"devices"`
	Folder   string                `json:"folder"`
	PassSet  bool                  `json:"passSet"`
	Share    *shareView            `json:"share"`
	State    map[string]*CopyState `json:"state"`
	Keep     int                   `json:"keep"`
	MaxPCs   int                   `json:"maxPcs"`
	Defaults map[string]string     `json:"defaults"`
}

type shareView struct {
	Address string `json:"address"`
	User    string `json:"user"`
	PassSet bool   `json:"passSet"`
}

func (s *Server) copyView() copyView {
	v := copyView{Devices: []string{}, State: map[string]*CopyState{}, Keep: copyKeep, MaxPCs: copyMaxPCs,
		Defaults: map[string]string{"windows": copyFolder("windows", ""), "darwin": copyFolder("darwin", ""), "linux": copyFolder("linux", "")}}
	s.db.view(func(d *dbData) {
		c := d.Settings.BackupCopy
		v.Enabled, v.Folder, v.PassSet = c.Enabled, c.Folder, len(c.Key) > 0
		if c.Share != nil {
			v.Share = &shareView{c.Share.Address, c.Share.User, c.Share.Pass != ""}
		}
		v.Devices = append(v.Devices, c.Devices...)
		for id, st := range c.State {
			x := *st
			v.State[id] = &x
		}
	})
	return v
}

func (s *Server) handleCopyGet(w http.ResponseWriter, r *http.Request, sess *session) {
	writeJSON(w, 200, s.copyView())
}

func (s *Server) handleCopyPut(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.needStepUp(w, sess) { // whoever sets this decides who can read the backups
		return
	}
	var req struct {
		Enabled    bool     `json:"enabled"`
		Devices    []string `json:"devices"`
		Folder     string   `json:"folder"`
		Passphrase string   `json:"passphrase"`
		Share      *struct {
			Address string `json:"address"`
			User    string `json:"user"`
			Pass    string `json:"pass"`
		} `json:"share"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	cur := s.db.settings().BackupCopy
	req.Folder = strings.TrimSpace(req.Folder)
	if len(req.Folder) > 400 || strings.ContainsAny(req.Folder, "\x00\r\n") {
		writeErr(w, 400, "that folder is not valid")
		return
	}
	var share *CopyShare
	if req.Share != nil {
		req.Folder = ""
		share = &CopyShare{Address: strings.TrimRight(strings.TrimSpace(req.Share.Address), `/\`), User: strings.TrimSpace(req.Share.User), Pass: req.Share.Pass}
		if _, err := parseShare(share.Address); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if len(share.User) > 200 || len(share.Pass) > 400 || strings.ContainsAny(share.User+share.Pass, "\x00\r\n") {
			writeErr(w, 400, "the name or password for the share is not valid")
			return
		}
		if o := cur.Share; share.Pass == "" && o != nil && o.User == share.User && o.Address == share.Address {
			share.Pass = o.Pass // left blank: keep the saved one, but never send it to another computer
		}
	}
	var devs []string
	for _, id := range req.Devices {
		d, ok := s.st.device(id)
		if !ok || !d.Approved {
			writeErr(w, 400, "one of the chosen PCs does not exist any more")
			return
		}
		if !containsStr(devs, id) {
			devs = append(devs, id)
		}
	}
	if len(devs) > copyMaxPCs {
		writeErr(w, 400, fmt.Sprintf("choose at most %d PCs", copyMaxPCs))
		return
	}
	if req.Enabled {
		if len(devs) == 0 {
			writeErr(w, 400, "choose at least one PC")
			return
		}
		if req.Passphrase == "" && len(cur.Key) == 0 {
			writeErr(w, 400, "choose a passphrase")
			return
		}
	}
	next := BackupCopy{Enabled: req.Enabled, Devices: devs, Folder: req.Folder, Share: share, Since: cur.Since, Iter: cur.Iter, Salt: cur.Salt, Key: cur.Key, State: map[string]*CopyState{}}
	if req.Passphrase != "" {
		if n := utf8.RuneCountInString(req.Passphrase); n < copyMinPass || n > 200 {
			writeErr(w, 400, fmt.Sprintf("the passphrase needs %d to 200 characters", copyMinPass))
			return
		}
		next.Salt, next.Iter = make([]byte, 16), pbkdf2Iter
		if _, err := rand.Read(next.Salt); err != nil {
			writeErr(w, 500, "no random data")
			return
		}
		k, err := copyKey(req.Passphrase, next.Salt, next.Iter)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		next.Key = k
	}
	same := next.sameTarget(cur)
	added := false
	for _, id := range devs {
		if !containsStr(cur.Devices, id) {
			added = true
		}
	}
	if next.Enabled && (!cur.Enabled || added || !same) {
		next.Since = time.Now().UTC()
	}
	s.db.update(func(d *dbData) {
		if same { // a new passphrase or folder needs fresh copies
			for _, id := range append([]string{shareState}, devs...) {
				if st := d.Settings.BackupCopy.State[id]; st != nil {
					next.State[id] = st
				}
			}
		}
		d.Settings.BackupCopy = next
	})
	s.record(r, "settings_changed", "", "backup copies")
	writeJSON(w, 200, s.copyView())
}

// handleCopyNow makes a fresh backup and stores it on the chosen PCs that are online.
func (s *Server) handleCopyNow(w http.ResponseWriter, r *http.Request, sess *session) {
	if !s.needStepUp(w, sess) {
		return
	}
	if set := s.db.settings().BackupCopy; !set.Enabled {
		writeErr(w, 400, "switch the backup copies on and save first")
		return
	}
	if _, err := s.makeBackup("backup"); err != nil {
		writeErr(w, 500, "backup failed: "+err.Error())
		return
	}
	s.copyBackups(true)
	s.record(r, "backup_copied", "", "")
	writeJSON(w, 200, s.copyView())
}

// uploadedPass returns the passphrase sent along with an uploaded file (base64, because headers cannot hold every letter).
func uploadedPass(r *http.Request) string {
	b, err := base64.StdEncoding.DecodeString(r.Header.Get("X-Helm-Passphrase"))
	if err != nil {
		return ""
	}
	return string(b)
}

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"helm/internal/proto"
)

// The agent keeps the conversation and its files in its private data folder for 30 days, so closing the window or
// restarting the PC loses nothing. The conversation belongs to one server: it is dropped when the PC moves to another.

const (
	chatKeepFor   = 30 * 24 * time.Hour
	chatRoomBytes = 300 << 20
)

var reChatFile = regexp.MustCompile(`^[0-9a-f]{24}$`)

type chatStore struct {
	Server string     `json:"server"`
	Lines  []chatLine `json:"lines"`
}

func (a *Agent) chatPath() string { return filepath.Join(a.cfg.DataDir, "chat.json") }
func (a *Agent) chatDir() string  { return filepath.Join(a.cfg.DataDir, "chatfiles") }

// chatLoad reads the stored conversation once. The caller holds chatMu, as for the next functions.
func (a *Agent) chatLoad() {
	if a.chatRead || a.cfg.DataDir == "" {
		return
	}
	a.chatRead = true
	if left, _ := filepath.Glob(filepath.Join(a.chatDir(), "new-*")); left != nil { // from a transfer that was cut off
		for _, f := range left {
			_ = os.Remove(f)
		}
	}
	b, err := os.ReadFile(a.chatPath())
	if err != nil {
		return
	}
	var st chatStore
	if json.Unmarshal(b, &st) != nil || st.Server != a.cfg.Server {
		_ = os.Remove(a.chatPath())
		_ = os.RemoveAll(a.chatDir())
		return
	}
	a.chat = append(st.Lines, a.chat...)
}

// chatTrim drops what is too old or too much, with its files.
func (a *Agent) chatTrim() {
	cut, n := time.Now().Add(-chatKeepFor), 0
	for n < len(a.chat) && (a.chat[n].At.Before(cut) || len(a.chat)-n > chatKeepLines) {
		if f := a.chat[n].File; f != nil && a.cfg.DataDir != "" {
			_ = os.Remove(filepath.Join(a.chatDir(), f.ID))
		}
		n++
	}
	if n > 0 {
		a.chat = append([]chatLine{}, a.chat[n:]...)
		a.chatSave()
	}
}

func (a *Agent) chatSave() {
	if a.cfg.DataDir == "" {
		return
	}
	b, err := json.Marshal(chatStore{Server: a.cfg.Server, Lines: a.chat})
	if err != nil || os.MkdirAll(a.cfg.DataDir, 0o700) != nil {
		return
	}
	tmp := a.chatPath() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, a.chatPath())
	}
}

// chatRoom keeps the files on this PC within a limit. The oldest go first; the server still has them.
func chatRoom(dir string, limit int64) {
	ents, _ := os.ReadDir(dir)
	var l []os.FileInfo
	var total int64
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && reChatFile.MatchString(e.Name()) {
			l = append(l, fi)
			total += fi.Size()
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].ModTime().Before(l[j].ModTime()) })
	for i := 0; total > limit && i < len(l)-1; i++ {
		if os.Remove(filepath.Join(dir, l[i].Name())) == nil {
			total -= l[i].Size()
		}
	}
}

func (a *Agent) chatMarkRead() {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	a.chatLoad()
	changed := false
	for i := range a.chat {
		if a.chat[i].From == "user" && !a.chat[i].Read {
			a.chat[i].Read, changed = true, true
		}
	}
	if changed {
		a.chatSave()
	}
}

func (a *Agent) chatFileOf(id string) (*proto.ChatFile, []byte) {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	a.chatLoad()
	for _, l := range a.chat {
		if l.File != nil && l.File.ID == id {
			return l.File, l.Key
		}
	}
	return nil, nil
}

// chatFileGet hands a file of the conversation to the window. The first time it comes from the server.
func (a *Agent) chatFileGet(w http.ResponseWriter, r *http.Request) {
	c, key := a.chatFileOf(r.PathValue("id"))
	if c == nil {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(a.chatDir(), c.ID)
	a.chatGetMu.Lock() // the window asks for the same picture again while it is still on its way
	fi, err := os.Stat(path)
	if err != nil || fi.Size() != c.Size {
		err = a.chatFetchFile(r.Context(), c, key, path)
	}
	a.chatGetMu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "the file cannot be read", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Content-Type", "application/octet-stream")
	if c.Image != "" && proto.ImageKind([]byte(headOf(f))) == c.Image && r.URL.Query().Get("save") == "" {
		h.Set("Content-Type", "image/"+c.Image)
	} else {
		h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(c.Name))
	}
	h.Set("Content-Length", strconv.FormatInt(c.Size, 10))
	_, _ = io.Copy(w, f)
}

func headOf(f *os.File) string {
	b := make([]byte, 16)
	n, _ := f.ReadAt(b, 0)
	return string(b[:n])
}

func (a *Agent) chatFetchFile(ctx context.Context, c *proto.ChatFile, key []byte, path string) error {
	a.stMu.Lock()
	online := a.tray.State == "connected"
	a.stMu.Unlock()
	if !online || a.cr == nil {
		return errors.New("this PC is not connected right now")
	}
	if err := os.MkdirAll(a.chatDir(), 0o700); err != nil {
		return errors.New("the file cannot be stored on this PC")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", a.cfg.Server+"/api/agent/chat/file/"+c.ID, nil)
	req.Header = a.authHeader()
	cl := a.httpClient()
	defer cl.CloseIdleConnections()
	resp, err := cl.Do(req)
	if err != nil {
		return errors.New("the file could not be fetched; try again")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New("this file is no longer available")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, c.Size+1024))
	if err == nil && key != nil { // files from before the encryption have none
		b, err = proto.OpenFile(b, key)
	}
	if err != nil || int64(len(b)) != c.Size {
		return errors.New("the file could not be fetched; try again")
	}
	if os.WriteFile(path+".tmp", b, 0o600) != nil {
		_ = os.Remove(path + ".tmp")
		return errors.New("the file cannot be stored on this PC")
	}
	if os.Rename(path+".tmp", path) != nil {
		return errors.New("the file cannot be stored on this PC")
	}
	chatRoom(a.chatDir(), chatRoomBytes)
	return nil
}

// chatFileSend passes a file from the window on to the server and adds it to the conversation.
func (a *Agent) chatFileSend(w http.ResponseWriter, r *http.Request) {
	a.stMu.Lock()
	ok, limit := a.tray.State == "connected" && a.tray.AllowSupport, a.tray.ChatFileMax
	a.stMu.Unlock()
	switch {
	case !ok || a.cr == nil:
		http.Error(w, "this PC is not connected right now", http.StatusServiceUnavailable)
		return
	case limit <= 0:
		http.Error(w, "the Helm server does not take files yet", http.StatusNotImplemented)
		return
	case r.ContentLength <= 0:
		http.Error(w, "the file is empty", http.StatusBadRequest)
		return
	case r.ContentLength > limit:
		http.Error(w, fmt.Sprintf("the file is too large (at most %d MB)", limit>>20), http.StatusRequestEntityTooLarge)
		return
	}
	name, text := proto.CleanFileName(r.URL.Query().Get("name")), cleanText(r.URL.Query().Get("text"), 2000)
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || int64(len(b)) != r.ContentLength {
		http.Error(w, "the file did not arrive completely", http.StatusBadRequest)
		return
	}
	c := proto.ChatFile{Name: name, Size: int64(len(b)), Image: proto.ImageKind(b[:min(16, len(b))])}
	if c.Image != "" {
		if im, _, err := image.DecodeConfig(bytes.NewReader(b)); err == nil {
			c.W, c.H = im.Width, im.Height
		}
	}
	sealed, key, err := proto.SealFile(b)
	l := chatLine{ID: randToken(), From: "user", Text: text, Key: key}
	var seal *proto.ChatSeal
	if err == nil {
		seal, err = a.chatSeal(proto.ChatBody{ID: l.ID, Text: text, File: &proto.ChatBodyFile{Name: c.Name, Size: c.Size, Image: c.Image, W: c.W, H: c.H, Key: key}})
	}
	switch {
	case err != nil:
		http.Error(w, "the file could not be encrypted", http.StatusInternalServerError)
		return
	case seal == nil:
		a.sendFrame(proto.Frame{T: proto.TChat, ID: proto.ChatWaiting})
		http.Error(w, "support cannot take files yet; please write a message instead", http.StatusConflict)
		return
	}
	body := proto.FrameChatFile(seal, sealed)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", a.cfg.Server+"/api/agent/chat/file", bytes.NewReader(body))
	req.Header = a.authHeader()
	req.Header.Set("Content-Type", "application/octet-stream")
	cl := a.httpClient()
	defer cl.CloseIdleConnections()
	resp, rerr := cl.Do(req)
	if rerr != nil {
		http.Error(w, "the file could not be sent; try again", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	ans, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != 200 {
		var e struct{ Error string }
		if json.Unmarshal(ans, &e) != nil || e.Error == "" {
			e.Error = "the file could not be sent; try again"
		}
		code := http.StatusBadGateway
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestEntityTooLarge {
			code = resp.StatusCode
		}
		http.Error(w, e.Error, code)
		return
	}
	var got struct{ ID string }
	if json.Unmarshal(ans, &got) != nil || !reChatFile.MatchString(got.ID) {
		http.Error(w, "the server gave an unexpected answer", http.StatusBadGateway)
		return
	}
	c.ID = got.ID
	// keep a copy, so that the window shows it without fetching it back
	if os.MkdirAll(a.chatDir(), 0o700) == nil && os.WriteFile(filepath.Join(a.chatDir(), c.ID), b, 0o600) == nil {
		chatRoom(a.chatDir(), chatRoomBytes)
	}
	l.At, l.File = time.Now().UTC(), &c
	a.chatAppend(l)
	w.WriteHeader(http.StatusNoContent)
}

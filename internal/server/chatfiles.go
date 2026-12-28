package server

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"helm/internal/proto"
)

// Pictures and files sent in a chat. The sealed content lies in <data>/chatfiles, one file per message, and goes away with its
// message after 30 days. When a PC or all of them together use too much room, the oldest files go first; the message
// then says that the file is no longer there. Backups hold the messages, not these files.

const (
	chatMaxFile = 25 << 20  // one file
	chatDevRoom = 300 << 20 // all files of one PC
	chatAllRoom = 2 << 30   // all files
)

var reChatFile = regexp.MustCompile(`^[0-9a-f]{24}$`)

// ChatFile is the file of a message. Its name and kind are inside the seal; only files from before the encryption have them
// here.
type ChatFile struct {
	proto.ChatFile
	Gone bool `json:"gone,omitempty"` // removed to make room
}

func (s *Server) chatDir() string { return filepath.Join(s.cfg.DataDir, "chatfiles") }

// chatReceive takes the body of a request: a sealed message and the sealed content of its file, which is stored as a new
// chat file. Errors are ready to be shown.
func (s *Server) chatReceive(w http.ResponseWriter, r *http.Request) (*ChatFile, *proto.ChatSeal, int, error) {
	const room = chatMaxFile + proto.ChatSealMax + 1024
	if r.ContentLength > room {
		return nil, nil, http.StatusRequestEntityTooLarge, errors.New("the file is too large (at most 25 MB)")
	}
	if err := os.MkdirAll(s.chatDir(), 0o700); err != nil {
		return nil, nil, 500, errors.New("cannot store the file")
	}
	// a client that trickles its body must not hold the connection open
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(10 * time.Minute))
	defer func() { _ = rc.SetReadDeadline(time.Time{}) }()
	f, err := os.CreateTemp(s.chatDir(), "new-*")
	if err != nil {
		return nil, nil, 500, errors.New("cannot store the file")
	}
	defer os.Remove(f.Name()) // nothing is left there after the rename
	defer f.Close()
	body := http.MaxBytesReader(w, r.Body, room)
	seal, err := proto.ReadChatSeal(body)
	if err != nil {
		return nil, nil, 400, errors.New("the file did not arrive encrypted; reload the page")
	}
	n, err := io.Copy(f, body)
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &big) || n > chatMaxFile+16:
		return nil, nil, http.StatusRequestEntityTooLarge, errors.New("the file is too large (at most 25 MB)")
	case err != nil:
		return nil, nil, 400, errors.New("the file did not arrive completely")
	case n <= 16: // the seal alone
		return nil, nil, 400, errors.New("the file is empty")
	}
	c := &ChatFile{ChatFile: proto.ChatFile{ID: randHex(12), Size: n}}
	if f.Close() != nil || os.Rename(f.Name(), filepath.Join(s.chatDir(), c.ID)) != nil {
		return nil, nil, 500, errors.New("cannot store the file")
	}
	return c, seal, 200, nil
}

// chatMakeRoom removes the oldest files until every PC and the whole store are within their limits.
func (s *Server) chatMakeRoom(perDev, all int64) {
	type entry struct {
		dev string
		f   *ChatFile
		at  time.Time
	}
	var gone []string
	s.db.change(func(d *dbData) bool {
		var files []entry
		var total int64
		used := map[string]int64{}
		for dev, l := range d.Chat {
			for _, m := range l {
				if m.File != nil && !m.File.Gone {
					files = append(files, entry{dev, m.File, m.At})
					used[dev] += m.File.Size
					total += m.File.Size
				}
			}
		}
		sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
		drop := map[string]bool{}
		for _, e := range files {
			if used[e.dev] > perDev || total > all {
				used[e.dev] -= e.f.Size
				total -= e.f.Size
				drop[e.f.ID] = true
				gone = append(gone, e.f.ID)
			}
		}
		for _, l := range d.Chat {
			for i := range l {
				if l[i].File != nil && drop[l[i].File.ID] {
					c := *l[i].File // readers may still hold the old one
					c.Gone = true
					l[i].File = &c
				}
			}
		}
		return len(gone) > 0
	})
	for _, id := range gone {
		_ = os.Remove(filepath.Join(s.chatDir(), id))
	}
}

// chatSweepFiles deletes files whose message is gone. New ones are left alone: their message may be on its way.
func (s *Server) chatSweepFiles() {
	ents, err := os.ReadDir(s.chatDir())
	if err != nil || len(ents) == 0 {
		return
	}
	keep := map[string]bool{}
	s.db.view(func(d *dbData) {
		for _, l := range d.Chat {
			for _, m := range l {
				if m.File != nil && !m.File.Gone {
					keep[m.File.ID] = true
				}
			}
		}
	})
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && !keep[e.Name()] && time.Since(fi.ModTime()) > 15*time.Minute {
			_ = os.Remove(filepath.Join(s.chatDir(), e.Name()))
		}
	}
}

// chatServe sends a file that belongs to the conversation of one PC. Pictures may be shown in place; everything else is
// only ever saved, because it comes from a PC and must not run as a page of the console.
func (s *Server) chatServe(w http.ResponseWriter, r *http.Request, devID string) {
	id := r.PathValue("file")
	var c *ChatFile
	s.db.view(func(d *dbData) {
		for _, m := range d.Chat[devID] {
			if m.File != nil && m.File.ID == id {
				c = m.File
			}
		}
	})
	if c == nil || !reChatFile.MatchString(id) {
		writeErr(w, 404, "no such file")
		return
	}
	f, err := os.Open(filepath.Join(s.chatDir(), id))
	if err != nil {
		writeErr(w, http.StatusGone, "this file is no longer stored")
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Content-Type", "application/octet-stream")
	if c.Image != "" && r.URL.Query().Get("save") == "" {
		h.Set("Content-Type", "image/"+c.Image)
		h.Set("Cache-Control", "private, max-age=86400") // the content of an ID never changes
	} else {
		h.Set("Content-Disposition", contentDisposition(c.Name))
	}
	h.Set("Content-Length", strconv.FormatInt(c.Size, 10))
	_, _ = io.Copy(w, io.LimitReader(f, c.Size))
}

// handleChatFileSend takes a file from the console for the person at a PC. Like Files, putting something on a PC needs a
// fresh check; the server cannot see whether it is only a picture.
func (s *Server) handleChatFileSend(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	dev, ok := s.st.device(id)
	if !ok || !dev.Approved {
		writeErr(w, 404, "no such device")
		return
	}
	if !s.needStepUp(w, sess) {
		return
	}
	c, seal, code, err := s.chatReceive(w, r)
	if err != nil {
		writeErr(w, code, err.Error())
		return
	}
	if e := s.chatSealOK(dev, seal); e != "" {
		_ = os.Remove(filepath.Join(s.chatDir(), c.ID))
		writeErr(w, 409, e)
		return
	}
	m := s.chatPut(id, ChatMsg{From: "admin", Seal: seal, File: c})
	s.chatMakeRoom(chatDevRoom, chatAllRoom)
	s.record(r, "chat_file_sent", id, "")
	go s.chatFlush()
	writeJSON(w, 200, m)
}

func (s *Server) handleChatFileGet(w http.ResponseWriter, r *http.Request, sess *session) {
	s.chatServe(w, r, r.PathValue("id"))
}

// handleAgentChatUpload takes a file from the person at a PC.
func (s *Server) handleAgentChatUpload(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.authAgent(w, r)
	if !ok {
		return
	}
	if !dev.Approved || dev.Profile != nil && dev.Profile.NoSupportBtn {
		writeErr(w, 403, "chat is turned off for this PC")
		return
	}
	if !chatAllowed(dev.ID) {
		writeErr(w, http.StatusTooManyRequests, "too many messages; wait a minute")
		return
	}
	c, seal, code, err := s.chatReceive(w, r)
	if err == nil && !chatSealFromPC(seal) {
		_ = os.Remove(filepath.Join(s.chatDir(), c.ID))
		code, err = 400, errors.New("the file did not arrive encrypted")
	}
	if err != nil {
		writeErr(w, code, err.Error())
		return
	}
	s.chatPut(dev.ID, ChatMsg{From: "user", Seal: seal, File: c})
	s.chatMakeRoom(chatDevRoom, chatAllRoom)
	s.chatAlert(dev.Name + " sent a file in the chat")
	writeJSON(w, 200, map[string]string{"id": c.ID})
}

func (s *Server) handleAgentChatFile(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.authAgent(w, r)
	if !ok {
		return
	}
	if !dev.Approved {
		writeErr(w, 403, "not approved")
		return
	}
	s.chatServe(w, r, dev.ID)
}

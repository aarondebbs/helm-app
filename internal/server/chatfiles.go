package server

import (
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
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

// Pictures and files sent in a chat. The content lies in <data>/chatfiles, one file per message, and goes away with its
// message after 30 days. When a PC or all of them together use too much room, the oldest files go first; the message
// then says that the file is no longer there. Backups hold the messages, not these files.

const (
	chatMaxFile = 25 << 20  // one file
	chatDevRoom = 300 << 20 // all files of one PC
	chatAllRoom = 2 << 30   // all files
)

var reChatFile = regexp.MustCompile(`^[0-9a-f]{24}$`)

// ChatFile is the file of a message.
type ChatFile struct {
	proto.ChatFile
	Gone bool `json:"gone,omitempty"` // removed to make room
}

func (s *Server) chatDir() string { return filepath.Join(s.cfg.DataDir, "chatfiles") }

// chatTakesFiles says whether the agent on a PC is new enough to show files.
func chatTakesFiles(d Device) bool { return d.Hello != nil && d.Hello.ChatFiles }

// chatReceive stores the body of a request as a new chat file. Errors are ready to be shown.
func (s *Server) chatReceive(w http.ResponseWriter, r *http.Request) (*ChatFile, int, error) {
	if r.ContentLength > chatMaxFile {
		return nil, http.StatusRequestEntityTooLarge, errors.New("the file is too large (at most 25 MB)")
	}
	if err := os.MkdirAll(s.chatDir(), 0o700); err != nil {
		return nil, 500, errors.New("cannot store the file")
	}
	// a client that trickles its body must not hold the connection open
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(10 * time.Minute))
	defer func() { _ = rc.SetReadDeadline(time.Time{}) }()
	f, err := os.CreateTemp(s.chatDir(), "new-*")
	if err != nil {
		return nil, 500, errors.New("cannot store the file")
	}
	defer os.Remove(f.Name()) // nothing is left there after the rename
	defer f.Close()
	n, err := io.Copy(f, http.MaxBytesReader(w, r.Body, chatMaxFile))
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &big):
		return nil, http.StatusRequestEntityTooLarge, errors.New("the file is too large (at most 25 MB)")
	case err != nil || r.ContentLength >= 0 && n != r.ContentLength:
		return nil, 400, errors.New("the file did not arrive completely")
	case n == 0:
		return nil, 400, errors.New("the file is empty")
	}
	c := &ChatFile{ChatFile: proto.ChatFile{ID: randHex(12), Name: proto.CleanFileName(r.URL.Query().Get("name")), Size: n}}
	head := make([]byte, 16)
	k, _ := f.ReadAt(head, 0)
	c.Image = proto.ImageKind(head[:k])
	if c.Image != "" {
		_, _ = f.Seek(0, io.SeekStart)
		if im, _, err := image.DecodeConfig(f); err == nil {
			c.W, c.H = im.Width, im.Height
		}
	}
	if f.Close() != nil || os.Rename(f.Name(), filepath.Join(s.chatDir(), c.ID)) != nil {
		return nil, 500, errors.New("cannot store the file")
	}
	return c, 200, nil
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

func fileWord(c *ChatFile) string {
	if c.Image != "" {
		return "sent a picture: " + c.Name
	}
	return "sent a file: " + c.Name
}

// handleChatFileSend takes a file from the console (the body is the file) for the person at a PC.
func (s *Server) handleChatFileSend(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	dev, ok := s.st.device(id)
	if !ok || !dev.Approved {
		writeErr(w, 404, "no such device")
		return
	}
	if !chatTakesFiles(dev) {
		writeErr(w, 409, "the agent on this PC is too old for files; it takes them after its next update")
		return
	}
	c, code, err := s.chatReceive(w, r)
	if err != nil {
		writeErr(w, code, err.Error())
		return
	}
	// like Files, putting a program or document on a PC needs a fresh check; a picture does not
	if c.Image == "" && !s.needStepUp(w, sess) {
		_ = os.Remove(filepath.Join(s.chatDir(), c.ID))
		return
	}
	m := s.chatAddFile(id, "admin", cleanChat(r.URL.Query().Get("text")), c)
	s.chatMakeRoom(chatDevRoom, chatAllRoom)
	s.record(r, "chat_file_sent", id, c.Name)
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
	c, code, err := s.chatReceive(w, r)
	if err != nil {
		writeErr(w, code, err.Error())
		return
	}
	text := cleanChat(r.URL.Query().Get("text"))
	s.chatAddFile(dev.ID, "user", text, c)
	s.chatMakeRoom(chatDevRoom, chatAllRoom)
	s.chatAlert(dev.Name, firstLine(fileWord(c), 300))
	writeJSON(w, 200, c.ChatFile)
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

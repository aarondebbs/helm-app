package server

import (
	"bytes"
	"net/http"
	"time"

	"helm/internal/proto"
)

// The key of support for the end-to-end encrypted chats (see proto/chatseal.go). A browser makes it. The server gets the
// public half, to hand to the PCs, and the private half locked with the chat key that was shown to the administrator
// once. That chat key never comes here, so neither the server nor its backups can open a message.

// ChatKeyRec is support's key as the server keeps it.
type ChatKeyRec struct {
	Pub  []byte    `json:"pub"`
	Salt []byte    `json:"salt"` // with the chat key it makes the key of Box
	Box  []byte    `json:"box"`  // the private half, sealed in the browser
	At   time.Time `json:"at"`
	By   string    `json:"by,omitempty"`
}

func (s *Server) chatKey() (k *ChatKeyRec) {
	s.db.view(func(d *dbData) { k = d.ChatKey })
	return
}

func (s *Server) handleChatKeyGet(w http.ResponseWriter, r *http.Request, sess *session) {
	writeJSON(w, 200, map[string]any{"key": s.chatKey()})
}

// handleChatKeySet stores the first key, or a new one in place of the one named in old.
func (s *Server) handleChatKeySet(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct {
		ChatKeyRec
		Old []byte `json:"old"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !proto.ChatPubKey(req.Pub) || len(req.Salt) != 32 || len(req.Box) < 64 || len(req.Box) > 1024 {
		writeErr(w, 400, "that is not a chat key")
		return
	}
	if !s.needStepUp(w, sess) {
		return
	}
	k := &ChatKeyRec{Pub: req.Pub, Salt: req.Salt, Box: req.Box, At: time.Now().UTC(), By: sess.User}
	taken := false
	s.db.change(func(d *dbData) bool {
		var cur []byte
		if d.ChatKey != nil {
			cur = d.ChatKey.Pub
		}
		if taken = !bytes.Equal(cur, req.Old); taken {
			return false
		}
		d.ChatKey = k
		return true
	})
	if taken {
		writeErr(w, 409, "the chat key was set up in another window in the meantime; reload the page")
		return
	}
	if req.Old == nil {
		s.record(r, "chat_key_made", "", "")
	} else {
		s.record(r, "chat_key_replaced", "", "")
	}
	s.pushConfigs(r)
	writeJSON(w, 200, map[string]any{"key": k})
}

// chatSealOK says whether a message from the console is sealed with the keys in use now, so that the PC can open it.
func (s *Server) chatSealOK(d Device, m *proto.ChatSeal) string {
	k := s.chatKey()
	switch {
	case d.Hello == nil || len(d.Hello.ChatKey) == 0:
		return "the agent on this PC is too old for encrypted messages; update it first"
	case k == nil:
		return "set up the chat key first"
	case m == nil || m.V != 1 || len(m.Salt) != 32 || len(m.Box) == 0 || len(m.Box) > proto.ChatSealMax/2:
		return "messages must be encrypted; reload the page"
	case !bytes.Equal(m.Support, k.Pub) || !bytes.Equal(m.PC, d.Hello.ChatKey):
		return "the keys of this chat have changed; reload the page"
	}
	return ""
}

// chatSealFromPC does the same for a message from a PC. It may still be sealed for the key before.
func chatSealFromPC(m *proto.ChatSeal) bool {
	return m != nil && m.V == 1 && len(m.Salt) == 32 && len(m.Support) == 65 && len(m.PC) == 65 && len(m.Box) > 0 && len(m.Box) <= proto.ChatSealMax/2
}

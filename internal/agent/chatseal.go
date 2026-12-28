package agent

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"helm/internal/proto"
)

// The agent's half of the end-to-end encryption of chats (see proto/chatseal.go). Its private key never leaves this PC.
// The key of support is remembered the first time it arrives; when it changes later, the chat window says so.

type chatKeys struct {
	Server  string    `json:"server"`
	Own     []byte    `json:"own"`
	Support []byte    `json:"support,omitempty"`
	Changed time.Time `json:"changed,omitzero"` // when support's key was replaced by another one
}

func (a *Agent) chatKeyPath() string { return filepath.Join(a.cfg.DataDir, "chatkey.json") }

// chatKeysLoad reads or makes the keys once. The caller holds chatMu, as for the next functions.
func (a *Agent) chatKeysLoad() {
	if a.chatOwn != nil {
		return
	}
	if a.cfg.DataDir != "" {
		b, err := os.ReadFile(a.chatKeyPath())
		if err == nil && json.Unmarshal(b, &a.chatKeys) == nil {
			a.chatOwn, _ = ecdh.P256().NewPrivateKey(a.chatKeys.Own)
		}
		if a.chatOwn != nil && a.chatKeys.Server == a.cfg.Server {
			return
		}
	}
	// a key of its own for every server
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		log.Printf("chat key: %v", err)
		return
	}
	a.chatOwn, a.chatKeys = k, chatKeys{Server: a.cfg.Server, Own: k.Bytes()}
	a.chatKeysSave()
}

func (a *Agent) chatKeysSave() {
	if a.cfg.DataDir == "" {
		return
	}
	b, _ := json.Marshal(a.chatKeys)
	tmp := a.chatKeyPath() + ".tmp"
	err := os.MkdirAll(a.cfg.DataDir, 0o700)
	if err == nil {
		err = os.WriteFile(tmp, b, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, a.chatKeyPath())
	}
	if err != nil {
		log.Printf("chat key: %v", err)
	}
}

// chatPublicKey is what the portal seals messages for this PC with.
func (a *Agent) chatPublicKey() []byte {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	a.chatKeysLoad()
	if a.chatOwn == nil {
		return nil
	}
	return a.chatOwn.PublicKey().Bytes()
}

// chatSetSupport takes the key of support from the portal, and sends what was waiting for one.
func (a *Agent) chatSetSupport(pub []byte) {
	if !proto.ChatPubKey(pub) { // none yet; a known key is never given up for nothing
		return
	}
	a.chatMu.Lock()
	a.chatKeysLoad()
	if !bytes.Equal(pub, a.chatKeys.Support) {
		if a.chatKeys.Support != nil {
			a.chatKeys.Changed = time.Now().UTC()
		}
		a.chatKeys.Support = pub
		a.chatKeysSave()
	}
	a.chatMu.Unlock()
	a.chatSendWaiting()
}

// chatSeal seals a message from this PC. It gives nil without an error while support has no key.
func (a *Agent) chatSeal(b proto.ChatBody) (*proto.ChatSeal, error) {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	a.chatKeysLoad()
	if a.chatOwn == nil {
		return nil, errors.New("this PC has no key for the chat")
	}
	if a.chatKeys.Support == nil {
		return nil, nil
	}
	return proto.SealChat(proto.SealToSupport, a.chatOwn, a.chatKeys.Support, b)
}

func (a *Agent) chatOpen(s *proto.ChatSeal) (*proto.ChatBody, error) {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	a.chatKeysLoad()
	if a.chatOwn == nil || a.chatKeys.Support == nil {
		return nil, errors.New("no key")
	}
	return proto.OpenChat(proto.SealToPC, a.chatOwn, a.chatKeys.Support, s)
}

// chatSendWaiting sends the messages written before support had a key. The portal takes 10 a minute from one PC, so a
// long row goes out in parts.
func (a *Agent) chatSendWaiting() {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	a.chatLoad()
	a.chatKeysLoad()
	if a.chatOwn == nil || a.chatKeys.Support == nil {
		return
	}
	changed, n := false, 0
	for i, l := range a.chat {
		if !l.Wait {
			continue
		}
		if n++; n > 8 {
			time.AfterFunc(70*time.Second, a.chatSendWaiting)
			break
		}
		s, err := proto.SealChat(proto.SealToSupport, a.chatOwn, a.chatKeys.Support, proto.ChatBody{ID: l.ID, Text: l.Text})
		if err != nil || !a.sendFrame(proto.Frame{T: proto.TChat, Data: mustJSON(s)}) {
			break
		}
		a.chat[i].Wait, changed = false, true
	}
	if changed {
		a.chatSave()
	}
}

// chatNote is the line that the window shows above the conversation. The caller holds chatMu.
func (a *Agent) chatNote() string {
	a.chatKeysLoad()
	if a.chatOwn == nil {
		return ""
	}
	if a.chatKeys.Support == nil {
		return "Messages are end-to-end encrypted. They are sent as soon as support has set up its key."
	}
	n := "End-to-end encrypted: only you and support can read this chat.\nSafety code " + proto.SafetyCode(a.chatKeys.Support, a.chatOwn.PublicKey().Bytes())
	if c := a.chatKeys.Changed; time.Since(c) < chatKeepFor {
		n += "\nSupport has used a new key since " + c.Local().Format("2 January") + ". Ask them if you did not expect that."
	}
	return n
}

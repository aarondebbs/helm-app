package proto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Chats are sealed end to end: between the browser of whoever gives support and the agent on the PC. The server in
// between stores and forwards what it cannot open.
//
// Support has one P-256 key pair, made in a browser; every PC has its own. A message is sealed with AES-256-GCM. Its key
// comes from both key pairs (ECDH) and a random salt (HKDF-SHA-256), so each message has a key of its own, and only the
// holder of one of the two private keys can read or write it. The browser's half of this is web/seal.js.

// Directions of a sealed message. They are part of the key, so a message cannot be handed back to its sender.
const (
	SealToPC      = "to-pc"
	SealToSupport = "to-support"
)

// ChatWaiting is the ID of the TChat frame that says somebody at the PC has written while support has no key yet.
const ChatWaiting = "waiting"

// ChatSealMax is the most a sealed message may take as JSON.
const ChatSealMax = 32 << 10

// ChatSeal is a sealed ChatBody.
type ChatSeal struct {
	V       int    `json:"v"`
	Support []byte `json:"a"` // public key of support
	PC      []byte `json:"d"` // public key of the PC
	Salt    []byte `json:"s"`
	Box     []byte `json:"c"`
}

// ChatBody is what a sealed message holds.
type ChatBody struct {
	ID   string        `json:"id"` // random; the same message is not taken twice
	Text string        `json:"text,omitempty"`
	File *ChatBodyFile `json:"file,omitempty"`
}

// ChatBodyFile describes the file of a message and holds the key that its content is sealed with.
type ChatBodyFile struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Image string `json:"image,omitempty"`
	W     int    `json:"w,omitempty"`
	H     int    `json:"h,omitempty"`
	Key   []byte `json:"key"`
}

// ChatPush is the Data of a sealed TChat frame.
type ChatPush struct {
	Seal *ChatSeal `json:"seal"`
	File string    `json:"file,omitempty"` // where the sealed content lies: /api/agent/chat/file/<File>
}

var errSeal = errors.New("the message cannot be opened")

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// sealAEAD derives the cipher and nonce of one message.
func sealAEAD(dir string, own *ecdh.PrivateKey, peer, support, pc, salt []byte) (cipher.AEAD, []byte, error) {
	p, err := ecdh.P256().NewPublicKey(peer)
	if err != nil {
		return nil, nil, err
	}
	shared, err := own.ECDH(p)
	if err != nil {
		return nil, nil, err
	}
	k, err := hkdf.Key(sha256.New, shared, salt, "helm chat 1|"+dir+"|"+b64(support)+"|"+b64(pc), 44)
	if err != nil {
		return nil, nil, err
	}
	g, err := newGCM(k[:32])
	return g, k[32:], err
}

func newGCM(key []byte) (cipher.AEAD, error) {
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(c)
}

// SealChat seals a message for the holder of peer.
func SealChat(dir string, own *ecdh.PrivateKey, peer []byte, body ChatBody) (*ChatSeal, error) {
	s := &ChatSeal{V: 1, Support: own.PublicKey().Bytes(), PC: peer, Salt: make([]byte, 32)}
	if dir == SealToSupport {
		s.Support, s.PC = s.PC, s.Support
	}
	_, _ = rand.Read(s.Salt)
	g, nonce, err := sealAEAD(dir, own, peer, s.Support, s.PC, s.Salt)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	s.Box = g.Seal(nil, nonce, b, nil)
	return s, nil
}

// OpenChat opens a message that peer sent. The caller has checked that peer is who it should be.
func OpenChat(dir string, own *ecdh.PrivateKey, peer []byte, s *ChatSeal) (*ChatBody, error) {
	if s == nil || s.V != 1 || len(s.Salt) != 32 {
		return nil, errSeal
	}
	support, pc := peer, own.PublicKey().Bytes()
	if dir == SealToSupport {
		support, pc = pc, support
	}
	if string(support) != string(s.Support) || string(pc) != string(s.PC) {
		return nil, errSeal
	}
	g, nonce, err := sealAEAD(dir, own, peer, support, pc, s.Salt)
	if err != nil {
		return nil, errSeal
	}
	b, err := g.Open(nil, nonce, s.Box, nil)
	if err != nil {
		return nil, errSeal
	}
	var m ChatBody
	if json.Unmarshal(b, &m) != nil || m.ID == "" || len(m.ID) > 64 {
		return nil, errSeal
	}
	return &m, nil
}

// SealFile seals the content of a file with a fresh key, which goes into the message. A key is used once, so the nonce
// may be fixed.
func SealFile(content []byte) (sealed, key []byte, err error) {
	key = make([]byte, 32)
	_, _ = rand.Read(key)
	g, err := newGCM(key)
	if err != nil {
		return nil, nil, err
	}
	return g.Seal(nil, make([]byte, g.NonceSize()), content, nil), key, nil
}

func OpenFile(sealed, key []byte) ([]byte, error) {
	g, err := newGCM(key)
	if err != nil {
		return nil, errSeal
	}
	b, err := g.Open(sealed[:0], make([]byte, g.NonceSize()), sealed, nil)
	if err != nil {
		return nil, errSeal
	}
	return b, nil
}

// ChatPubKey says whether b is a public key that messages can be sealed for.
func ChatPubKey(b []byte) bool {
	_, err := ecdh.P256().NewPublicKey(b)
	return err == nil
}

// SafetyCode is what both sides compare to be sure that nobody sits in between: six groups of five digits, made from
// both public keys.
func SafetyCode(support, pc []byte) string {
	h := sha256.Sum256([]byte("helm chat code 1|" + b64(support) + "|" + b64(pc)))
	var g []string
	for i := 0; i < 30; i += 5 {
		g = append(g, fmt.Sprintf("%05d", binary.BigEndian.Uint64(append([]byte{0, 0, 0}, h[i:i+5]...))%100000))
	}
	return strings.Join(g, " ")
}

// A message with a file travels as one body: the length of the seal (4 bytes), the seal as JSON, the sealed content.

func FrameChatFile(s *ChatSeal, sealed []byte) []byte {
	j, _ := json.Marshal(s)
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(j))), j...), sealed...)
}

// ReadChatSeal reads the seal in front of the content.
func ReadChatSeal(r io.Reader) (*ChatSeal, error) {
	var n uint32
	if err := binary.Read(r, binary.BigEndian, &n); err != nil {
		return nil, err
	}
	if n > ChatSealMax {
		return nil, errSeal
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	var s ChatSeal
	if json.Unmarshal(b, &s) != nil {
		return nil, errSeal
	}
	return &s, nil
}

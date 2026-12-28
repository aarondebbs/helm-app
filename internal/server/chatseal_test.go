package server

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"helm/internal/proto"
)

// The console's encryption (web/seal.js, run in Node) and the agent's understand each other.
func TestSealInBrowser(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs Node")
	}
	js, _ := webFS.ReadFile("web/seal.js")
	core, _, ok := strings.Cut(string(js), "// ---------- the keys this browser holds")
	if !ok {
		t.Fatal("seal.js has changed its parts")
	}
	support, _ := ecdh.P256().GenerateKey(rand.Reader)
	pc, _ := ecdh.P256().GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(support)
	from, _ := proto.SealChat(proto.SealToSupport, pc, support.PublicKey().Bytes(), proto.ChatBody{ID: "a", Text: "Grüße 👋"})
	content := []byte("\x89PNG\r\n\x1a\ncontent")
	sealed, key, _ := proto.SealFile(bytes.Clone(content))
	in, _ := json.Marshal(map[string]any{"priv": der, "support": support.PublicKey().Bytes(), "pc": pc.PublicKey().Bytes(), "from": from, "file": sealed, "key": key})
	cmd := exec.Command(node, "-e", core+`
(async () => {
  const x = JSON.parse(require('fs').readFileSync(0)), un = s => new Uint8Array(Buffer.from(s, 'base64'));
  const priv = await crypto.subtle.importKey('pkcs8', un(x.priv), { name: 'ECDH', namedCurve: 'P-256' }, false, ['deriveBits']);
  const got = await Seal.open('to-support', priv, x.from), file = new Uint8Array(await Seal.openFile(un(x.file), x.key));
  const f = await Seal.sealFile(file), m = await Seal.seal('to-pc', priv, x.support, x.pc, { id: 'b', text: got.text + '!', file: { name: 'n', size: file.length, image: Seal.imageKind(file), key: f.key } });
  const code = Seal.newCode(), rec = await Seal.make(code), k = await Seal.unlock(rec, ' ' + code.toLowerCase().replace(/-/g, ' '));
  let wrong = ''; try { await Seal.unlock(rec, Seal.newCode()); wrong = 'a wrong chat key was taken'; } catch (e) { /* right */ }
  try { await Seal.open('to-pc', priv, x.from); wrong = 'the direction does not matter'; } catch (e) { /* right */ }
  let out = true; try { await crypto.subtle.exportKey('pkcs8', k); } catch (e) { out = false; }
  console.log(JSON.stringify({ body: Buffer.from(await Seal.frame(m, f.data).arrayBuffer()).toString('base64'), code: await Seal.safetyCode(x.support, x.pc), newCode: code, wrong, out }));
})().catch(e => { console.error(e); process.exit(1); });`)
	cmd.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s", err, stderr.Bytes())
	}
	var r struct {
		Body                 []byte
		Code, NewCode, Wrong string
		Out                  bool
	}
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if r.Wrong != "" || r.Out || len(r.NewCode) != 39 {
		t.Fatalf("%q, readable private key: %v, code %d long", r.Wrong, r.Out, len(r.NewCode))
	}
	if want := proto.SafetyCode(support.PublicKey().Bytes(), pc.PublicKey().Bytes()); r.Code != want {
		t.Fatalf("safety code %s, want %s", r.Code, want)
	}
	rd := bytes.NewReader(r.Body)
	m, err := proto.ReadChatSeal(rd)
	if err != nil {
		t.Fatal(err)
	}
	body, err := proto.OpenChat(proto.SealToPC, pc, support.PublicKey().Bytes(), m)
	if err != nil || body.Text != "Grüße 👋!" || body.File == nil || body.File.Image != "png" {
		t.Fatalf("%v %+v (key %s)", err, body, base64.StdEncoding.EncodeToString(m.PC))
	}
	rest := r.Body[len(r.Body)-rd.Len():]
	if plain, err := proto.OpenFile(rest, body.File.Key); err != nil || !bytes.Equal(plain, content) {
		t.Fatalf("file: %v %q", err, plain)
	}
}

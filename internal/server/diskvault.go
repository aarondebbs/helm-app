package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
)

// The vault holds the recovery keys of the PCs' disks. It has two files of its own, so that a key never appears in
// db.json, in a log or in a list of jobs: vaultFile with every key sealed by AES-256-GCM, and vaultSecret with the key
// for that. Both are in every backup, because a backup without them would leave the owner of a dead Raspberry Pi with
// locked PCs. Unlike everything else the vault is written at once and synced: a PC only starts to encrypt, and only
// removes an old key, after store has returned.
const (
	vaultFile   = "diskkeys.json"
	vaultSecret = "diskkeys.secret"
	maxOldKeys  = 30 // out-of-date keys kept per PC: an old disk image still needs its old key
)

// StoredKey is one recovery key. Sealed is the only place where the key itself is.
type StoredKey struct {
	Ref      string    `json:"ref"` // names the key in the console
	ID       string    `json:"id"`  // what the locked PC shows
	Kind     string    `json:"kind"`
	Sealed   string    `json:"sealed"`
	Stored   time.Time `json:"stored"`
	Gone     time.Time `json:"gone,omitempty"` // it no longer opens the disk since then
	Viewed   time.Time `json:"viewed,omitempty"`
	ViewedBy string    `json:"viewedBy,omitempty"`
	Typed    bool      `json:"typed,omitempty"`   // typed into the console instead of sent by the PC
	Checked  bool      `json:"checked,omitempty"` // a typed key that the PC confirmed
}

type vaultPC struct {
	Name string       `json:"name"`
	Keys []*StoredKey `json:"keys"`
}

type vaultData struct {
	PCs map[string]*vaultPC `json:"pcs"`
}

type vault struct {
	mu     sync.Mutex
	dir    string
	secret []byte // nil until the first key is stored
	d      vaultData
}

func parseVault(js, sec []byte) (vaultData, []byte, error) {
	var d vaultData
	if err := json.Unmarshal(js, &d); err != nil {
		return d, nil, err
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(sec)))
	if err != nil || len(key) != 32 {
		return d, nil, errors.New("the file " + vaultSecret + " is damaged")
	}
	for id, pc := range d.PCs {
		if pc == nil {
			return d, nil, errors.New("the file " + vaultFile + " is damaged")
		}
		for _, k := range pc.Keys {
			if k == nil {
				return d, nil, errors.New("the file " + vaultFile + " is damaged")
			}
			if _, err := unseal(key, id, k.Sealed); err != nil {
				return d, nil, err
			}
		}
	}
	return d, key, nil
}

// openVault loads the vault. Damaged files are moved aside, never deleted, and what the backups hold is put back.
func openVault(dir string) (*vault, *Notice, error) {
	v := &vault{dir: dir, d: vaultData{PCs: map[string]*vaultPC{}}}
	js, err1 := os.ReadFile(filepath.Join(dir, vaultFile))
	sec, err2 := os.ReadFile(filepath.Join(dir, vaultSecret))
	if os.IsNotExist(err1) && os.IsNotExist(err2) {
		return v, nil, nil
	}
	for _, err := range []error{err1, err2} {
		if errors.Is(err, os.ErrPermission) {
			return nil, nil, err // not damage: the wrong user started the server
		}
	}
	if err1 == nil && err2 == nil {
		d, key, err := parseVault(js, sec)
		if err == nil {
			if v.d, v.secret = d, key; v.d.PCs == nil {
				v.d.PCs = map[string]*vaultPC{}
			}
			return v, nil, nil
		}
	}
	if os.IsNotExist(err1) && err2 == nil && len(strings.TrimSpace(string(sec))) == 64 { // the very first save was cut off
		if key, err := hex.DecodeString(strings.TrimSpace(string(sec))); err == nil {
			v.secret = key
			return v, nil, nil
		}
	}
	stamp := ".damaged-" + time.Now().UTC().Format("20060102-150405")
	for _, n := range []string{vaultFile, vaultSecret} {
		p := filepath.Join(dir, n)
		if _, err := os.Lstat(p); err == nil {
			if err := os.Rename(p, p+stamp); err != nil {
				return nil, nil, fmt.Errorf("%s is damaged and could not be moved aside: %w", p, err)
			}
		}
	}
	n := &Notice{Severity: "critical", Title: "Helm repaired the file with the disk recovery keys"}
	from := ""
	bdir := filepath.Join(dir, "backups")
	for _, name := range backupsNewestFirst(bdir) {
		b, err := os.ReadFile(filepath.Join(bdir, name))
		if err != nil {
			continue
		}
		if js, sec := vaultFromBackup(b); js != nil && sec != nil {
			if err := v.merge(js, sec); err == nil {
				from = name
				break
			}
		}
	}
	if from == "" {
		n.Detail = "The stored recovery keys could not be read and no backup holds them. Windows PCs send their keys again when they are online. The damaged files were kept with \u201cdamaged\u201d in their name."
	} else {
		n.Detail = "The stored recovery keys could not be read, so Helm put back those of the backup " + from + ". Windows PCs send newer keys again when they are online. A failing SD card is a common cause: consider replacing it."
	}
	return v, n, nil
}

func vaultCipher(secret []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(secret)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// seal ties a key to its PC, so that a sealed key moved to another PC in the file does not open.
func seal(secret []byte, device, key string) (string, error) {
	g, err := vaultCipher(secret)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return hex.EncodeToString(g.Seal(nonce, nonce, []byte(key), []byte(device))), nil
}

func unseal(secret []byte, device, sealed string) (string, error) {
	g, err := vaultCipher(secret)
	if err != nil {
		return "", err
	}
	b, err := hex.DecodeString(sealed)
	if err != nil || len(b) < g.NonceSize() {
		return "", errors.New("a stored recovery key is damaged")
	}
	p, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], []byte(device))
	if err != nil {
		return "", errors.New("a stored recovery key could not be opened")
	}
	return string(p), nil
}

// change runs fn on a copy and keeps the result only when it is safely on disk.
func (v *vault) change(fn func(d *vaultData, secret []byte) (bool, error)) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.secret == nil {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return err
		}
		if err := writeSynced(filepath.Join(v.dir, vaultSecret), []byte(hex.EncodeToString(key)+"\n"), 0o600); err != nil {
			return err
		}
		v.secret = key
	}
	b, err := json.Marshal(&v.d)
	if err != nil {
		return err
	}
	var next vaultData
	if err := json.Unmarshal(b, &next); err != nil {
		return err
	}
	if next.PCs == nil {
		next.PCs = map[string]*vaultPC{}
	}
	changed, err := fn(&next, v.secret)
	if err != nil || !changed {
		return err
	}
	if b, err = json.Marshal(&next); err != nil {
		return err
	}
	if err := writeSynced(filepath.Join(v.dir, vaultFile), b, 0o600); err != nil {
		return err
	}
	syncDir(v.dir)
	v.d = next
	return nil
}

// syncDir makes a rename survive a power cut. Not every system can do it, so a failure is not an error.
func syncDir(dir string) {
	if f, err := os.Open(dir); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
}

// store adds the keys a PC reported. With all set, keys that the PC did not list are marked as out of date; they are
// kept, because a key that is thrown away can never be got back. It returns how many keys are new.
func (v *vault) store(device, name, kind string, keys []proto.DiskKey, all, typed, checked bool) (int, error) {
	added := 0
	err := v.change(func(d *vaultData, secret []byte) (bool, error) {
		pc := d.PCs[device]
		if pc == nil {
			if len(keys) == 0 {
				return false, nil
			}
			pc = &vaultPC{}
			d.PCs[device] = pc
		}
		changed := pc.Name != name && len(keys) > 0
		if changed {
			pc.Name = name
		}
		now := time.Now().UTC()
		live := map[*StoredKey]bool{}
		for _, k := range keys {
			var at *StoredKey
			for _, x := range pc.Keys {
				if x.Kind == kind && x.ID == k.ID {
					if p, err := unseal(secret, device, x.Sealed); err == nil && p == k.Key {
						at = x
					}
				}
			}
			if at == nil {
				s, err := seal(secret, device, k.Key)
				if err != nil {
					return false, err
				}
				at = &StoredKey{Ref: randHex(8), ID: k.ID, Kind: kind, Sealed: s, Stored: now, Typed: typed, Checked: checked}
				pc.Keys = append(pc.Keys, at)
				added++
				changed = true
			} else if !at.Gone.IsZero() || (checked && at.Typed && !at.Checked) {
				at.Gone, at.Checked = time.Time{}, at.Checked || checked
				changed = true
			}
			live[at] = true
		}
		if all {
			for _, x := range pc.Keys {
				if !live[x] && x.Gone.IsZero() {
					x.Gone, changed = now, true
				}
			}
		}
		pc.trim()
		return changed, nil
	})
	return added, err
}

// trim drops the oldest out-of-date keys, so that a misbehaving PC cannot fill the disk. A key in use is never dropped.
func (pc *vaultPC) trim() {
	old := 0
	for _, k := range pc.Keys {
		if !k.Gone.IsZero() {
			old++
		}
	}
	keep := pc.Keys[:0:0]
	for _, k := range pc.Keys { // oldest first
		if !k.Gone.IsZero() && old > maxOldKeys {
			old--
			continue
		}
		keep = append(keep, k)
	}
	pc.Keys = keep
}

// list returns the keys of a PC without the keys themselves, those in use first and then the newest.
func (v *vault) list(device string) (string, []StoredKey) {
	v.mu.Lock()
	defer v.mu.Unlock()
	pc := v.d.PCs[device]
	if pc == nil {
		return "", nil
	}
	out := make([]StoredKey, 0, len(pc.Keys))
	for _, k := range pc.Keys {
		c := *k
		c.Sealed = ""
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := out[i].Gone.IsZero(), out[j].Gone.IsZero(); a != b {
			return a
		}
		return out[i].Stored.After(out[j].Stored)
	})
	return pc.Name, out
}

func (v *vault) devices() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var ids []string
	for id := range v.d.PCs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// open returns a key and notes who looked at it. The note is on disk before the key is handed out.
func (v *vault) open(device, ref, user string) (StoredKey, string, error) {
	var out StoredKey
	var plain string
	err := v.change(func(d *vaultData, secret []byte) (bool, error) {
		if pc := d.PCs[device]; pc != nil {
			for _, k := range pc.Keys {
				if k.Ref != ref {
					continue
				}
				p, err := unseal(secret, device, k.Sealed)
				if err != nil {
					return false, err
				}
				k.Viewed, k.ViewedBy = time.Now().UTC(), user
				out, plain = *k, p
				out.Sealed = ""
				return true, nil
			}
		}
		return false, errors.New("no such recovery key")
	})
	return out, plain, err
}

func (v *vault) forget(device string) error {
	return v.change(func(d *vaultData, _ []byte) (bool, error) {
		if d.PCs[device] == nil {
			return false, errors.New("no keys are stored for that PC")
		}
		delete(d.PCs, device)
		return true, nil
	})
}

// files returns the two files for a backup, or nil when no key was ever stored.
func (v *vault) files() (js, sec []byte, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.secret == nil || len(v.d.PCs) == 0 {
		return nil, nil, nil
	}
	js, err = json.Marshal(&v.d)
	return js, []byte(hex.EncodeToString(v.secret) + "\n"), err
}

// merge adds the keys of a backup to those that are here. Restoring an old backup must not lose a newer key, so nothing
// is replaced or removed.
func (v *vault) merge(js, sec []byte) error {
	in, key, err := parseVault(js, sec)
	if err != nil {
		return err
	}
	return v.change(func(d *vaultData, secret []byte) (bool, error) {
		changed := false
		for id, pc := range in.PCs {
			mine := d.PCs[id]
			if mine == nil {
				mine = &vaultPC{Name: pc.Name}
				d.PCs[id] = mine
			}
			have := map[string]bool{}
			for _, k := range mine.Keys {
				if p, err := unseal(secret, id, k.Sealed); err == nil {
					have[k.Kind+k.ID+p] = true
				}
			}
			for _, k := range pc.Keys {
				p, err := unseal(key, id, k.Sealed)
				if err != nil {
					return false, err
				}
				if have[k.Kind+k.ID+p] {
					continue
				}
				c := *k
				if c.Sealed, err = seal(secret, id, p); err != nil {
					return false, err
				}
				mine.Keys = append(mine.Keys, &c)
				changed = true
			}
			sort.SliceStable(mine.Keys, func(i, j int) bool { return mine.Keys[i].Stored.Before(mine.Keys[j].Stored) })
		}
		return changed, nil
	})
}

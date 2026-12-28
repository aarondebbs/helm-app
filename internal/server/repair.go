package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Things that can go wrong with the server itself between two runs: a data file damaged by a failing SD card or a power
// cut, work that was cut off by the restart, and problems the owner has to hear about.

// Notice is a message about the server itself. It shows as an alert for noticeDays and is sent like any other alert.
type Notice struct {
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Severity string    `json:"severity"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail"`
}

const (
	RuleServer = "server" // always on: it is about Helm itself
	noticeFor  = 7 * 24 * time.Hour
)

func (d *dbData) addNotice(sev, title, detail string) {
	d.Notices = append(d.Notices, Notice{ID: randHex(6), At: time.Now().UTC(), Severity: sev, Title: title, Detail: detail})
	if len(d.Notices) > 20 {
		d.Notices = d.Notices[len(d.Notices)-20:]
	}
}

// noticeConditions turns the recent notices into alert conditions.
func (s *Server) noticeConditions(now time.Time) []cond {
	var out []cond
	s.db.view(func(d *dbData) {
		for _, n := range d.Notices {
			if now.Sub(n.At) < noticeFor {
				out = append(out, cond{rule: RuleServer, key: "server:" + n.ID, sev: n.Severity, title: n.Title, detail: n.Detail})
			}
		}
	})
	return out
}

// goodState reports whether b is a usable state.json. An empty object is what a server without an administrator writes.
func goodState(b []byte) bool {
	var d data
	return json.Unmarshal(b, &d) == nil
}

func goodDB(b []byte) bool {
	var d dbData
	return json.Unmarshal(b, &d) == nil
}

// repairData looks at the two data files before they are opened. One that cannot be read is moved aside (never deleted)
// and replaced by the copy in the newest good backup, so a damaged SD card block does not keep the server from starting.
// It returns what the owner should be told.
func repairData(dir string) ([]Notice, error) {
	var out []Notice
	for _, f := range []struct {
		name, what string
		good       func([]byte) bool
		pick       func(st, db []byte) []byte
	}{
		{"state.json", "PCs and console users", goodState, func(st, _ []byte) []byte { return st }},
		{"db.json", "settings and history", goodDB, func(_, db []byte) []byte { return db }},
	} {
		path := filepath.Join(dir, f.name)
		b, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil && errors.Is(err, os.ErrPermission) {
			return out, err // not damage: the wrong user started the server
		}
		if err == nil && f.good(b) {
			continue
		}
		from, copyOf := newestGoodBackup(filepath.Join(dir, "backups"), f.pick)
		if copyOf == nil && f.name == "state.json" {
			return out, fmt.Errorf("%s is damaged and there is no backup to repair it from. "+
				"Put a good copy of the file in place, or move it away to start with an empty server", path)
		}
		aside := path + ".damaged-" + time.Now().UTC().Format("20060102-150405")
		if err := os.Rename(path, aside); err != nil {
			return out, fmt.Errorf("%s is damaged and could not be moved aside: %w", path, err)
		}
		n := Notice{Severity: "critical", Title: "Helm repaired a damaged data file"}
		if copyOf == nil {
			n.Detail = fmt.Sprintf("The file with your %s could not be read and there was no backup of it, so Helm started with default settings. The damaged file was kept as %s.", f.what, filepath.Base(aside))
		} else {
			if err := writeSynced(path, copyOf, 0o600); err != nil {
				_ = os.Rename(aside, path)
				return out, err
			}
			n.Detail = fmt.Sprintf("The file with your %s could not be read, so Helm put back the copy from the backup %s. Changes made after that backup are missing. The damaged file was kept as %s. A failing SD card is a common cause: consider replacing it.", f.what, from, filepath.Base(aside))
		}
		out = append(out, n)
	}
	return out, nil
}

// newestGoodBackup returns the wanted part of the newest archive that can be read. Uploaded archives come last: their
// file time says when they were uploaded, not how old their content is.
func newestGoodBackup(dir string, pick func(st, db []byte) []byte) (string, []byte) {
	for _, n := range backupsNewestFirst(dir) {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		st, db, err := readBackup(b)
		if err != nil {
			continue
		}
		return n, pick(st, db)
	}
	return "", nil
}

func backupsNewestFirst(dir string) []string {
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		if reBackupName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	stamp := func(n string) string {
		m := reBackupName.FindStringSubmatch(n)
		if m[1] == "upload" {
			return ""
		}
		return m[2]
	}
	sort.SliceStable(names, func(i, j int) bool { return stamp(names[i]) > stamp(names[j]) })
	return names
}

// writeSynced replaces a file so that a power cut leaves either the old or the new content.
func writeSynced(path string, b []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

const restartedMsg = "The Helm server restarted before this finished."

// closeInterrupted finishes what was still marked as running when the data was saved: nothing survives a restart, so
// those entries would otherwise stay "running" for good. It reports whether anything changed.
func (d *dbData) closeInterrupted() bool {
	changed := false
	now := time.Now().UTC()
	for _, r := range d.Runs {
		if r.Status != "running" {
			continue
		}
		changed = true
		r.Status, r.Finished = "done", now
		for i := range r.Results {
			if r.Results[i].Status == "running" {
				r.Results[i].Status, r.Results[i].Err = "error", restartedMsg
			}
		}
	}
	for _, a := range d.Alerts {
		if a.Repair != nil && a.Repair.State == "running" {
			changed = true
			a.setRepair("failed", "the Helm server restarted before the script finished", time.Time{})
		}
	}
	for _, x := range d.Sessions {
		if x.Result == "active" { // when it ended is not known, so no end time is shown
			changed = true
			x.Result, x.Detail = "interrupted", strings.TrimSpace(x.Detail+" The Helm server restarted during this session.")
		}
	}
	for id, sc := range d.Scans {
		if sc == nil || sc.Status != "running" {
			continue
		}
		changed = true
		if !sc.hasData() {
			delete(d.Scans, id) // never finished one: "not scanned yet" is the truth, and it is scanned again soon
			continue
		}
		// what is kept is the previous scan: give it its own time back, so the next automatic scan is not put off
		sc.Status = "done"
		if len(sc.Errors) > 0 {
			sc.Status = "partial"
		}
		if !sc.Finished.IsZero() {
			sc.At = sc.Finished
		}
	}
	return changed
}

package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The outside alarm. Helm sends every alert itself, so nothing can warn the owner when the server, its power or its
// internet connection is gone. While all is well the server opens a link at a monitoring service every minute (a "check-in"
// link, as Healthchecks.io, Uptime Kuma and others give out). When the check-ins stop, that service sends the message.

// OutsideAlarm is the setting: the check-in link, and whether it is used.
type OutsideAlarm struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`
}

type alarmState struct {
	mu    sync.Mutex
	since time.Time // when check-ins started failing; zero while they work
	ok    time.Time
	err   string
}

const alarmFailAlert = 30 * time.Minute

func checkOutsideURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(raw) > 500 {
		return "", errors.New("the check-in link must be a plain http or https link")
	}
	return raw, nil
}

// selfCheck makes sure the server really works before it says so: the data folder can be written and the web server
// answers. A process that runs but cannot serve anybody must not keep the alarm quiet.
func (s *Server) selfCheck(ctx context.Context) error {
	if err := s.dataWritable(); err != nil {
		return errors.New("Helm's data folder cannot be written")
	}
	host, port, err := net.SplitHostPort(s.cfg.Listen)
	if err != nil || port == "" || port == "0" {
		return nil // not serving on a fixed address
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return errors.New("Helm's own web server does not answer")
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Helm's own health check answered %d", resp.StatusCode)
	}
	return nil
}

func checkIn(ctx context.Context, link string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", link, nil)
	if err != nil {
		return errors.New("the check-in link is not valid")
	}
	req.Header.Set("User-Agent", "Helm-Check-In")
	cl := outsideClient()
	defer cl.CloseIdleConnections()
	resp, err := cl.Do(req)
	if err != nil {
		var ue *url.Error // its text repeats the whole link, which works like a password
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("the monitoring service could not be reached: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.CopyN(io.Discard, resp.Body, 4096)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("the monitoring service answered %d; check the link", resp.StatusCode)
	}
	return nil
}

// alarmTick runs every minute.
func (s *Server) alarmTick() {
	set := s.db.settings().OutsideAlarm
	if !set.Enabled || set.URL == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	err := s.selfCheck(ctx)
	if err == nil {
		err = checkIn(ctx, set.URL)
	}
	s.alarm.note(err, time.Now())
}

func (a *alarmState) note(err error, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil {
		a.ok, a.since, a.err = now, time.Time{}, ""
		return
	}
	if a.since.IsZero() {
		a.since = now
	}
	a.err = err.Error()
}

func (a *alarmState) reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ok, a.since, a.err = time.Time{}, time.Time{}, ""
}

func (s *Server) alarmConditions(set Settings, now time.Time) []cond {
	if !set.OutsideAlarm.Enabled {
		return nil
	}
	s.alarm.mu.Lock()
	defer s.alarm.mu.Unlock()
	if s.alarm.since.IsZero() || now.Sub(s.alarm.since) < alarmFailAlert {
		return nil
	}
	return []cond{{rule: RuleServer, key: "server:outside-alarm", sev: "warning", title: "The outside alarm is not working",
		detail: "Helm could not check in for more than 30 minutes: " + s.alarm.err + ". See Settings, Alerts, Outside alarm."}}
}

// ---- API ----

type alarmView struct {
	OutsideAlarm
	LastOK time.Time `json:"lastOk"`
	Err    string    `json:"err"`
}

func (s *Server) alarmView() alarmView {
	v := alarmView{OutsideAlarm: s.db.settings().OutsideAlarm}
	s.alarm.mu.Lock()
	v.LastOK, v.Err = s.alarm.ok, s.alarm.err
	s.alarm.mu.Unlock()
	return v
}

func (s *Server) handleAlarmGet(w http.ResponseWriter, r *http.Request, sess *session) {
	writeJSON(w, 200, s.alarmView())
}

// handleAlarmPut saves the link. A link that is switched on is tried first, so a typing mistake shows at once.
func (s *Server) handleAlarmPut(w http.ResponseWriter, r *http.Request, sess *session) {
	var req OutsideAlarm
	if !readJSON(w, r, &req) {
		return
	}
	link, err := checkOutsideURL(req.URL)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Enabled && link == "" {
		writeErr(w, 400, "paste the check-in link first")
		return
	}
	if req.Enabled {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if err := checkIn(ctx, link); err != nil {
			writeErr(w, 502, err.Error())
			return
		}
	}
	s.db.update(func(d *dbData) { d.Settings.OutsideAlarm = OutsideAlarm{Enabled: req.Enabled, URL: link} })
	s.alarm.reset()
	if req.Enabled {
		s.alarm.note(nil, time.Now())
	}
	s.record(r, "settings_changed", "", "outside alarm")
	writeJSON(w, 200, s.alarmView())
}

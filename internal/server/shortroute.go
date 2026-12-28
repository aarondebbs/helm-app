package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"helm/internal/direct"
	"helm/internal/portmap"
	"helm/internal/proto"
)

// ShortRoute settings: the viewer and the PC meet at one UDP port of this server instead of sending the picture through the
// web address, which with Tailscale Funnel goes around by Tailscale's own servers.
type ShortRoute struct {
	Enabled bool   `json:"enabled"`
	Port    int    `json:"port"`
	Address string `json:"address"` // name or address of this network on the internet; empty: found out by itself
	Router  bool   `json:"router"`  // ask the router to open the port
}

const defaultShortPort = 47800

var reHostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,62})(\.[A-Za-z0-9][A-Za-z0-9-]{0,62})*$`)

func (r *ShortRoute) clean() string {
	if r.Port == 0 {
		r.Port = defaultShortPort
	}
	r.Address = strings.TrimSpace(r.Address)
	ip := net.ParseIP(r.Address)
	switch {
	case r.Port < 1024 || r.Port > 65535:
		return "choose a port between 1024 and 65535"
	case r.Address == "":
	case len(r.Address) > 253 || ip == nil && !reHostName.MatchString(r.Address):
		return "enter only a name or address, such as home.example.com, without https:// and without a port"
	case ip == nil && !strings.Contains(r.Address, "."):
		return "enter the full name, such as home.example.com"
	case ip != nil && ip.To4() == nil:
		return "enter an IPv4 address or a name"
	case ip != nil && !portmap.Outside(ip):
		return "this address exists only inside your network; leave the field empty and Helm finds the right one"
	}
	return ""
}

// shortRoute is what runs now.
type shortRoute struct {
	work sync.Mutex // one change at a time

	mu        sync.Mutex
	relay     *direct.Relay
	set       ShortRoute // what relay was started with
	err       string
	routerErr string
	routerIP  string // what the router says
	mapped    bool
	public    string
	from      string // where public comes from: "you", "router" or "tailscale"
	lan, tail string
}

func (x *shortRoute) close() {
	x.work.Lock()
	defer x.work.Unlock()
	x.stop()
}

// stop ends the service. work is held.
func (x *shortRoute) stop() {
	x.mu.Lock()
	r, mapped, port := x.relay, x.mapped, x.set.Port
	x.relay, x.mapped, x.err, x.routerErr, x.routerIP, x.public, x.from = nil, false, "", "", "", "", ""
	x.mu.Unlock()
	if r != nil {
		_ = r.Close()
	}
	if mapped {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		portmap.Close(ctx, port)
	}
}

// admit lets the two sides of a new remote screen in.
func (x *shortRoute) admit() ([]proto.ICE, func()) {
	x.mu.Lock()
	r, port := x.relay, x.set.Port
	hosts := []string{x.public, x.lan, x.tail}
	x.mu.Unlock()
	if r == nil {
		return nil, func() {}
	}
	var urls []string
	for _, h := range hosts {
		if h == "" {
			continue
		}
		if u := "turn:" + net.JoinHostPort(h, strconv.Itoa(port)) + "?transport=udp"; !slices.Contains(urls, u) {
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		return nil, func() {}
	}
	user, pass, leave := r.Admit()
	return []proto.ICE{{URLs: urls, User: user, Password: pass}}, leave
}

// keepShortRoute makes what runs match the settings, renews the open port and notices when the address of this network
// changes.
func (s *Server) keepShortRoute() {
	x := &s.short
	x.work.Lock()
	defer x.work.Unlock()
	select {
	case <-s.stop:
		return
	default:
	}
	set := s.db.settings().ShortRoute
	x.mu.Lock()
	running, was := x.relay != nil, x.set
	x.mu.Unlock()
	if running && (!set.Enabled || set.Port != was.Port || was.Router && !set.Router) {
		x.stop()
		running = false
	}
	if !set.Enabled {
		x.mu.Lock()
		x.set, x.err = set, ""
		x.mu.Unlock()
		return
	}
	if !running {
		c, err := net.ListenPacket("udp4", ":"+strconv.Itoa(set.Port))
		var r *direct.Relay
		if err == nil {
			if r, err = direct.NewRelay(c); err != nil {
				_ = c.Close()
			}
		}
		x.mu.Lock()
		x.relay, x.err = r, ""
		if err != nil {
			x.err = fmt.Sprintf("Port %d cannot be used on this server. Another program may have it: choose another port.", set.Port)
			s.log.Printf("short route: %v", err)
		}
		x.mu.Unlock()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var routerIP net.IP
	var routerErr error
	var outside, tail string
	wg.Add(1)
	go func() { defer wg.Done(); outside, tail = tailscaleAddresses(ctx) }()
	if set.Router {
		wg.Add(1)
		go func() { defer wg.Done(); routerIP, routerErr = openPort(ctx, set.Port) }()
	}
	wg.Wait()

	x.mu.Lock()
	defer x.mu.Unlock()
	x.set, x.lan, x.tail = set, lanAddress(), tail
	x.routerIP, x.routerErr = "", ""
	if set.Router {
		if routerErr != nil {
			x.routerErr = routerErr.Error()
		} else {
			x.mapped, x.routerIP = true, routerIP.String()
		}
	}
	switch {
	case set.Address != "":
		x.public, x.from = set.Address, "you"
	case routerIP != nil && portmap.Outside(routerIP):
		x.public, x.from = routerIP.String(), "router"
	case outside != "":
		x.public, x.from = outside, "tailscale"
	default: // what was known before is better than nothing: one question may go unanswered
		if x.from == "you" {
			x.public, x.from = "", ""
		}
	}
}

var openPort = portmap.Open // tests have no router

// lanAddress is this server's address in its own network. Nothing is sent.
func lanAddress() string {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	ip := c.LocalAddr().(*net.UDPAddr).IP
	if ip.IsLoopback() {
		return ""
	}
	return ip.String()
}

// tailscaleAddresses asks Tailscale on this server for the address of this network on the internet, and for this server's own
// Tailscale address.
func tailscaleAddresses(ctx context.Context) (outside, own string) {
	exe := "tailscale"
	if _, err := exec.LookPath(exe); err != nil {
		switch runtime.GOOS {
		case "darwin":
			exe = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
		case "linux":
			exe = "/usr/bin/tailscale"
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "status", "--json", "--peers=false").Output()
	if err != nil {
		return "", ""
	}
	return parseTailscale(out)
}

func parseTailscale(out []byte) (outside, own string) {
	var v struct {
		Self struct {
			TailscaleIPs []string
			Addrs        []string
		}
	}
	if json.Unmarshal(out, &v) != nil {
		return "", ""
	}
	for _, a := range v.Self.TailscaleIPs {
		if ip := net.ParseIP(a); own == "" && ip != nil && ip.To4() != nil {
			own = a
		}
	}
	for _, a := range v.Self.Addrs {
		h, _, _ := net.SplitHostPort(a)
		if ip := net.ParseIP(h); outside == "" && ip != nil && portmap.Outside(ip) {
			outside = h
		}
	}
	return
}

func (s *Server) shortView() map[string]any {
	set := s.db.settings().ShortRoute
	if set.Port == 0 {
		set.Port = defaultShortPort
	}
	x := &s.short
	x.mu.Lock()
	defer x.mu.Unlock()
	v := map[string]any{"enabled": set.Enabled, "port": set.Port, "address": set.Address, "router": set.Router, "running": x.relay != nil, "err": x.err,
		"public": x.public, "publicFrom": x.from, "lan": x.lan, "routerErr": x.routerErr, "routerIP": x.routerIP}
	// the router's own address is not on the internet: the port ends there, whatever is opened
	v["behind"] = x.routerIP != "" && !portmap.Outside(net.ParseIP(x.routerIP))
	if x.relay != nil {
		v["bytes"] = x.relay.Bytes()
	}
	return v
}

func (s *Server) handleShortGet(w http.ResponseWriter, r *http.Request, sess *session) {
	writeJSON(w, 200, s.shortView())
}

func (s *Server) handleShortPut(w http.ResponseWriter, r *http.Request, sess *session) {
	var set ShortRoute
	if !readJSON(w, r, &set) {
		return
	}
	if msg := set.clean(); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if set.Enabled && !s.needStepUp(w, sess) { // it opens a port to the internet
		return
	}
	s.db.update(func(d *dbData) { d.Settings.ShortRoute = set })
	s.record(r, "settings_changed", "", fmt.Sprintf("shorter route for remote screens: on=%v port=%d router=%v", set.Enabled, set.Port, set.Router))
	s.keepShortRoute()
	writeJSON(w, 200, s.shortView())
}

type shortCheck struct {
	Device string  `json:"device"`
	Name   string  `json:"name"`
	MS     float64 `json:"ms,omitempty"`
	Here   bool    `json:"here"` // on the server's own network, so it proves nothing about the way from outside
	Old    bool    `json:"old,omitempty"`
	Err    string  `json:"err,omitempty"`
}

// handleShortCheck has PCs that are online now try the port, and gives the browser a way in for a minute to try it as well.
func (s *Server) handleShortCheck(w http.ResponseWriter, r *http.Request, sess *session) {
	s.keepShortRoute()
	x := &s.short
	x.mu.Lock()
	public, port, on := x.public, x.set.Port, x.relay != nil
	x.mu.Unlock()
	if !on {
		writeErr(w, 409, "switch the shorter route on and save it first")
		return
	}
	if public == "" {
		writeErr(w, 409, "Helm does not know your address on the internet yet; enter it above")
		return
	}
	at := net.JoinHostPort(public, strconv.Itoa(port))
	home := s.networkOf(r.Context(), public)
	var ids []string
	for id, a := range s.hub.onlineIDs() {
		if a.approved.Load() {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	res := make([]shortCheck, min(len(ids), 12))
	var wg sync.WaitGroup
	for i := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i] = s.checkShortFrom(ids[i], at, home, sess.User)
		}()
	}
	wg.Wait()
	ice := []proto.ICE{}
	x.mu.Lock()
	if x.relay != nil {
		user, pass, leave := x.relay.Admit()
		time.AfterFunc(time.Minute, leave)
		ice = append(ice, proto.ICE{URLs: []string{"turn:" + at + "?transport=udp"}, User: user, Password: pass})
	}
	x.mu.Unlock()
	writeJSON(w, 200, map[string]any{"address": at, "pcs": res, "ice": ice})
}

// networkOf is the internet address behind a name.
func (s *Server) networkOf(ctx context.Context, host string) string {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		return host
	}
	return ips[0].String()
}

func (s *Server) checkShortFrom(id, at, home, user string) shortCheck {
	name := id
	if d, ok := s.st.device(id); ok {
		name = d.Name
	}
	res := shortCheck{Device: id, Name: name}
	args, _ := json.Marshal(map[string]string{"addr": at})
	fail := func(err error) shortCheck {
		res.Err = err.Error()
		res.Old = strings.Contains(res.Err, "unknown command")
		return res
	}
	j, err := s.hub.dispatch(id, "route.check", args, user)
	if err != nil {
		return fail(err)
	}
	jid := j.ID
	j = s.hub.wait(jid, 12*time.Second)
	s.hub.forget(jid)
	if j == nil || j.Status != "ok" {
		if j != nil && j.Err != "" {
			return fail(errors.New(j.Err))
		}
		return fail(errors.New("no answer"))
	}
	var got struct {
		MS   float64 `json:"ms"`
		Seen string  `json:"seen"`
	}
	if json.Unmarshal(j.Data, &got) != nil {
		return fail(errors.New("no answer"))
	}
	res.MS, res.Here = got.MS, got.Seen == home || !portmap.Outside(net.ParseIP(got.Seen))
	return res
}

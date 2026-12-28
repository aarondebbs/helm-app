// Package portmap asks the router of this network to pass one UDP port on to this computer, the way games and phones do it:
// with NAT-PMP or with UPnP.
package portmap

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Lease is how long the router keeps the port open without hearing from us again.
const Lease = 2 * time.Hour

const name = "Helm remote screen"

// ErrNone means that no router answered.
var ErrNone = errors.New("the router does not offer to open ports by itself (UPnP or NAT-PMP)")

// Open has the router pass on the port, or renews that, and returns the router's address on the internet.
func Open(ctx context.Context, port int) (net.IP, error) {
	if gw := gateway(); gw != nil {
		if ip, err := pmp(ctx, net.JoinHostPort(gw.String(), "5351"), port, Lease); err == nil {
			return ip, nil
		}
	}
	r, err := findRouter(ctx)
	if err != nil {
		return nil, err
	}
	return r.open(ctx, port)
}

// Close takes it back.
func Close(ctx context.Context, port int) {
	if gw := gateway(); gw != nil {
		_, _ = pmp(ctx, net.JoinHostPort(gw.String(), "5351"), port, 0)
	}
	if r, err := findRouter(ctx); err == nil {
		_, _ = r.call(ctx, "DeletePortMapping", "NewRemoteHost", "", "NewExternalPort", strconv.Itoa(port), "NewProtocol", "UDP")
	}
}

// Outside is true for an address that the internet can reach. A router with any other address sits behind another one, or
// behind the provider's.
func Outside(ip net.IP) bool {
	v4 := ip.To4()
	return v4 != nil && v4.IsGlobalUnicast() && !v4.IsPrivate() && !(v4[0] == 100 && v4[1]&0xc0 == 64)
}

// gateway is the router's address on this network, where the system says so (Linux).
func gateway() net.IP {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return nil
	}
	defer f.Close()
	return parseRoutes(f)
}

func parseRoutes(r io.Reader) net.IP {
	for sc := bufio.NewScanner(r); sc.Scan(); {
		p := strings.Fields(sc.Text())
		if len(p) < 8 || p[1] != "00000000" || p[7] != "00000000" {
			continue
		}
		if b, err := hex.DecodeString(p[2]); err == nil && len(b) == 4 && (b[0]|b[1]|b[2]|b[3]) != 0 {
			return net.IPv4(b[3], b[2], b[1], b[0])
		}
	}
	return nil
}

// ---- NAT-PMP ----

func pmp(ctx context.Context, router string, port int, lease time.Duration) (net.IP, error) {
	c, err := net.Dial("udp4", router)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	ask := func(req []byte, size int) ([]byte, error) {
		buf := make([]byte, 64)
		for wait := 250 * time.Millisecond; wait <= time.Second; wait *= 2 {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if _, err := c.Write(req); err != nil {
				return nil, err
			}
			_ = c.SetReadDeadline(time.Now().Add(wait))
			for {
				n, err := c.Read(buf)
				if err != nil {
					break
				}
				if n < size || buf[0] != 0 || buf[1] != req[1]|0x80 {
					continue
				}
				if code := binary.BigEndian.Uint16(buf[2:]); code != 0 {
					return nil, fmt.Errorf("the router refused (code %d)", code)
				}
				return buf[:n], nil
			}
		}
		return nil, ErrNone
	}
	a, err := ask([]byte{0, 0}, 12)
	if err != nil {
		return nil, err
	}
	ip := net.IPv4(a[8], a[9], a[10], a[11])
	req := make([]byte, 12)
	req[1] = 1 // UDP
	binary.BigEndian.PutUint16(req[4:], uint16(port))
	if lease > 0 {
		binary.BigEndian.PutUint16(req[6:], uint16(port))
	}
	binary.BigEndian.PutUint32(req[8:], uint32(lease/time.Second))
	if a, err = ask(req, 16); err != nil {
		return nil, err
	}
	if got := int(binary.BigEndian.Uint16(a[10:])); lease > 0 && got != port {
		binary.BigEndian.PutUint16(req[6:], 0)
		binary.BigEndian.PutUint32(req[8:], 0)
		_, _ = ask(req, 16)
		return nil, fmt.Errorf("another device already uses port %d on the router", port)
	}
	return ip, nil
}

// ---- UPnP ----

type router struct{ control, service, self string }

const maxReply = 256 << 10

// The router is on this network, so it is asked directly and not through a proxy, and it may not send us elsewhere.
var web = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func findRouter(ctx context.Context) (*router, error) {
	c, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil, err
	}
	defer c.Close()
	to := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	for _, st := range []string{"urn:schemas-upnp-org:device:InternetGatewayDevice:1", "urn:schemas-upnp-org:device:InternetGatewayDevice:2", "upnp:rootdevice"} {
		_, _ = c.WriteTo([]byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: "+st+"\r\n\r\n"), to)
	}
	_ = c.SetReadDeadline(time.Now().Add(2500 * time.Millisecond))
	seen := map[string]bool{}
	buf := make([]byte, 4096)
	for ctx.Err() == nil && len(seen) < 20 {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			break
		}
		resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(buf[:n])), nil)
		if err != nil {
			continue
		}
		loc := resp.Header.Get("Location")
		if seen[loc] {
			continue
		}
		seen[loc] = true
		if r, err := describe(ctx, loc, from.(*net.UDPAddr).IP); err == nil {
			return r, nil
		}
	}
	return nil, ErrNone
}

type device struct {
	Services []struct {
		Type    string `xml:"serviceType"`
		Control string `xml:"controlURL"`
	} `xml:"serviceList>service"`
	Devices []device `xml:"deviceList>device"`
}

func (d device) wan() (service, control string) {
	for _, s := range d.Services {
		if strings.Contains(s.Type, ":WANIPConnection:") || strings.Contains(s.Type, ":WANPPPConnection:") {
			return s.Type, s.Control
		}
	}
	for _, x := range d.Devices {
		if service, control = x.wan(); service != "" {
			return
		}
	}
	return
}

// describe reads what the device that answered from this address can do.
func describe(ctx context.Context, loc string, from net.IP) (*router, error) {
	u, err := url.Parse(loc)
	if err != nil || u.Scheme != "http" || !net.ParseIP(u.Hostname()).Equal(from) {
		return nil, errors.New("not a router on this network")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", loc, nil)
	if err != nil {
		return nil, err
	}
	resp, err := web.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var root struct {
		Base   string `xml:"URLBase"`
		Device device `xml:"device"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, maxReply)).Decode(&root); err != nil {
		return nil, err
	}
	service, control := root.Device.wan()
	if service == "" {
		return nil, ErrNone
	}
	if b, err := url.Parse(root.Base); err == nil && b.Host != "" {
		u = b
	}
	at, err := u.Parse(control)
	if err != nil || at.Scheme != "http" || !net.ParseIP(at.Hostname()).Equal(from) {
		return nil, errors.New("the router names an address elsewhere")
	}
	c, err := net.Dial("udp4", net.JoinHostPort(from.String(), "9")) // only to learn our own address towards it
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return &router{at.String(), service, c.LocalAddr().(*net.UDPAddr).IP.String()}, nil
}

type soapError struct {
	code int
	text string
}

func (e soapError) Error() string { return fmt.Sprintf("the router refused: %s (%d)", e.text, e.code) }

func (r *router) call(ctx context.Context, action string, args ...string) ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:%s xmlns:u="`, action)
	_ = xml.EscapeText(&b, []byte(r.service))
	b.WriteString(`">`)
	for i := 0; i+1 < len(args); i += 2 {
		fmt.Fprintf(&b, "<%s>", args[i])
		_ = xml.EscapeText(&b, []byte(args[i+1]))
		fmt.Fprintf(&b, "</%s>", args[i])
	}
	fmt.Fprintf(&b, "</u:%s></s:Body></s:Envelope>", action)
	req, err := http.NewRequestWithContext(ctx, "POST", r.control, &b)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header["SOAPAction"] = []string{`"` + r.service + "#" + action + `"`} // some routers want exactly this spelling
	resp, err := web.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	d, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		code, _ := strconv.Atoi(field(d, "errorCode"))
		text := field(d, "errorDescription")
		if text == "" {
			text = resp.Status
		}
		return nil, soapError{code, text[:min(len(text), 100)]}
	}
	return d, nil
}

// field is the text of the first element with this name.
func field(d []byte, name string) string {
	for x := xml.NewDecoder(bytes.NewReader(d)); ; {
		t, err := x.Token()
		if err != nil {
			return ""
		}
		if e, ok := t.(xml.StartElement); ok && e.Name.Local == name {
			var s string
			_ = x.DecodeElement(&s, &e)
			return strings.TrimSpace(s)
		}
	}
}

func (r *router) open(ctx context.Context, port int) (net.IP, error) {
	add := func(lease time.Duration) error {
		_, err := r.call(ctx, "AddPortMapping", "NewRemoteHost", "", "NewExternalPort", strconv.Itoa(port), "NewProtocol", "UDP", "NewInternalPort", strconv.Itoa(port),
			"NewInternalClient", r.self, "NewEnabled", "1", "NewPortMappingDescription", name, "NewLeaseDuration", strconv.Itoa(int(lease/time.Second)))
		return err
	}
	err := add(Lease)
	var se soapError
	if errors.As(err, &se) && (se.code == 725 || se.code == 402) { // takes only ones without an end
		err = add(0)
	}
	if errors.As(err, &se) && se.code == 718 {
		return nil, fmt.Errorf("another device already uses port %d on the router", port)
	}
	if err != nil {
		return nil, err
	}
	d, err := r.call(ctx, "GetExternalIPAddress")
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(field(d, "NewExternalIPAddress"))
	if ip == nil {
		return nil, errors.New("the router did not say its own address")
	}
	return ip, nil
}

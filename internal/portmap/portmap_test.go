package portmap

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGateway(t *testing.T) {
	got := parseRoutes(strings.NewReader("Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\neth0\t0001A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\neth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n"))
	if got.String() != "192.168.1.1" {
		t.Fatal(got)
	}
}

func TestOutside(t *testing.T) {
	for a, want := range map[string]bool{"203.0.113.9": true, "192.168.1.2": false, "100.64.3.4": false, "100.128.0.1": true, "10.1.1.1": false, "0.0.0.0": false, "127.0.0.1": false, "2001:db8::1": false} {
		if Outside(net.ParseIP(a)) != want {
			t.Errorf("%s: not %v", a, want)
		}
	}
}

func TestNATPMP(t *testing.T) {
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	taken := 47801
	go func() {
		b := make([]byte, 64)
		for {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			if n == 2 {
				_, _ = c.WriteTo([]byte{0, 128, 0, 0, 0, 0, 0, 1, 203, 0, 113, 9}, from)
				continue
			}
			a := make([]byte, 16)
			a[1] = 129
			copy(a[8:], b[4:8])
			copy(a[12:], b[8:12])
			if int(binary.BigEndian.Uint16(b[4:])) == taken {
				binary.BigEndian.PutUint16(a[10:], 5555)
			}
			_, _ = c.WriteTo(a, from)
		}
	}()
	ip, err := pmp(context.Background(), c.LocalAddr().String(), 47800, Lease)
	if err != nil || ip.String() != "203.0.113.9" {
		t.Fatal(ip, err)
	}
	if _, err := pmp(context.Background(), c.LocalAddr().String(), taken, Lease); err == nil || !strings.Contains(err.Error(), "already uses") {
		t.Fatal(err)
	}
	if _, err := pmp(context.Background(), c.LocalAddr().String(), 47800, 0); err != nil {
		t.Fatal(err)
	}
}

func TestUPnP(t *testing.T) {
	var calls []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /root.xml", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device><deviceType>x</deviceType><deviceList><device><deviceList><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><controlURL>/ctl</controlURL></service></serviceList></device></deviceList></device></deviceList></device></root>`)
	})
	mux.HandleFunc("GET /away.xml", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `<root><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><controlURL>http://203.0.113.1/ctl</controlURL></service></serviceList></device></root>`)
	})
	mux.HandleFunc("POST /ctl", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Header.Get("SOAPAction")+" "+field(b, "NewExternalPort")+" "+field(b, "NewInternalClient")+" "+field(b, "NewLeaseDuration"))
		fail := func(code int) {
			w.WriteHeader(500)
			fmt.Fprintf(w, `<s:Envelope xmlns:s="x"><s:Body><s:Fault><detail><UPnPError><errorCode>%d</errorCode><errorDescription>no</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`, code)
		}
		switch {
		case strings.Contains(string(b), "GetExternalIPAddress"):
			_, _ = io.WriteString(w, `<s:Envelope xmlns:s="x"><s:Body><u:R xmlns:u="y"><NewExternalIPAddress>203.0.113.9</NewExternalIPAddress></u:R></s:Body></s:Envelope>`)
		case field(b, "NewExternalPort") == "47801":
			fail(718)
		case field(b, "NewLeaseDuration") != "0":
			fail(725)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, home := context.Background(), net.IPv4(127, 0, 0, 1)
	r, err := describe(ctx, srv.URL+"/root.xml", home)
	if err != nil {
		t.Fatal(err)
	}
	ip, err := r.open(ctx, 47800)
	if err != nil || ip.String() != "203.0.113.9" {
		t.Fatal(ip, err)
	}
	want := `"urn:schemas-upnp-org:service:WANIPConnection:1#AddPortMapping" 47800 127.0.0.1 `
	if len(calls) != 3 || calls[0] != want+"7200" || calls[1] != want+"0" {
		t.Fatalf("%q", calls)
	}
	if _, err := r.open(ctx, 47801); err == nil || !strings.Contains(err.Error(), "already uses") {
		t.Fatal(err)
	}
	// an answer that points elsewhere is not followed
	if _, err := describe(ctx, srv.URL+"/away.xml", home); err == nil {
		t.Error("a control address elsewhere was taken")
	}
	if _, err := describe(ctx, srv.URL+"/root.xml", net.IPv4(192, 168, 1, 1)); err == nil {
		t.Error("a description from another host was taken")
	}
}

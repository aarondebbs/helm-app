package server

import "testing"

func TestShortRouteSettings(t *testing.T) {
	for a, ok := range map[string]bool{"": true, "home.example.com": true, "203.0.113.9": true, "192.168.1.5": false, "100.90.1.2": false, "https://x.com": false,
		"x.com:47800": false, "pi": false, "2001:db8::1": false, "a b.com": false} {
		if r := (ShortRoute{Address: a}); (r.clean() == "") != ok {
			t.Errorf("%q: %q", a, r.clean())
		}
	}
	for port, ok := range map[int]bool{0: true, 443: false, 47800: true, 70000: false} {
		if r := (ShortRoute{Port: port}); (r.clean() == "") != ok {
			t.Errorf("port %d: %q", port, r.clean())
		}
	}
}

func TestTailscaleAddresses(t *testing.T) {
	out, own := parseTailscale([]byte(`{"Self":{"TailscaleIPs":["fd7a:115c:a1e0::1","100.90.1.2"],"Addrs":["192.168.1.5:41641","[2001:db8::5]:41641","203.0.113.9:41641"]}}`))
	if out != "203.0.113.9" || own != "100.90.1.2" {
		t.Fatal(out, own)
	}
	if out, own = parseTailscale([]byte("nothing")); out+own != "" {
		t.Fatal(out, own)
	}
}

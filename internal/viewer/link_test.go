package viewer

import "testing"

func TestParseLink(t *testing.T) {
	l, err := ParseLink("helm://viewer?server=https%3A%2F%2Fpi.example.ts.net%2F&ticket=abc123&name=Front+desk&viewonly=1")
	if err != nil {
		t.Fatal(err)
	}
	if l.Server != "https://pi.example.ts.net" || l.Ticket != "abc123" || l.Name != "Front desk" || !l.ViewOnly {
		t.Fatalf("%+v", l)
	}
	if got := l.WSURL(); got != "wss://pi.example.ts.net/ws/viewer?ticket=abc123" {
		t.Fatal(got)
	}
	for _, bad := range []string{"https://x", "helm://viewer?ticket=a", "helm://viewer?server=ftp%3A%2F%2Fx&ticket=a", "helm://viewer?server=https%3A%2F%2Fx"} {
		if _, err := ParseLink(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

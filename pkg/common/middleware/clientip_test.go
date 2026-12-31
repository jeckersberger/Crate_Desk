package middleware

import (
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	for name, tc := range map[string]struct {
		peer      string
		forwarded []string
		want      string
	}{
		"direct connection ignores the header":     {"192.0.2.1:1234", []string{"198.51.100.99"}, "192.0.2.1"},
		"direct IPv6 connection":                   {"[2001:db8::1]:1234", nil, "2001:db8::1"},
		"gateway without header":                   {"172.18.0.2:4000", nil, "172.18.0.2"},
		"gateway reports the caller":               {"172.18.0.2:4000", []string{"203.0.113.7"}, "203.0.113.7"},
		"tunnel in front of the gateway":           {"172.18.0.2:4000", []string{"203.0.113.7, 172.18.0.1"}, "203.0.113.7"},
		"invented entries on the left are ignored": {"172.18.0.2:4000", []string{"1.2.3.4, 203.0.113.7, 172.18.0.1"}, "203.0.113.7"},
		"several header lines":                     {"172.18.0.2:4000", []string{"1.2.3.4", "203.0.113.7"}, "203.0.113.7"},
		"device in the local network":              {"172.18.0.2:4000", []string{"192.168.1.20"}, "192.168.1.20"},
		"unreadable entry stops the search":        {"172.18.0.2:4000", []string{"203.0.113.7, nonsense, 172.18.0.1"}, "172.18.0.1"},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/auth/login", nil)
			r.RemoteAddr = tc.peer
			for _, line := range tc.forwarded {
				r.Header.Add("X-Forwarded-For", line)
			}
			if got := ClientIP(r); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestClientNetworkGroupsIPv6(t *testing.T) {
	if ClientNetwork("2001:db8::1") != ClientNetwork("2001:db8::ffff:1") {
		t.Fatal("addresses of one IPv6 connection must share a quota")
	}
	if ClientNetwork("2001:db8::1") == ClientNetwork("2001:db8:0:1::1") {
		t.Fatal("different IPv6 connections must not share a quota")
	}
	if ClientNetwork("203.0.113.7") != "203.0.113.7" {
		t.Fatal("IPv4 addresses stay as they are")
	}
}

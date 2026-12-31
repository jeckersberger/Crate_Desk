package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestAllowedAddresses(t *testing.T) {
	guard, err := New("", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for _, blocked := range []string{
		"127.0.0.1", "127.8.9.10", "::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "10.1.2.3", "172.18.0.4", "192.168.1.1",
		"169.254.169.254", "fe80::1", "fd00::1", "0.0.0.0", "::", "100.64.0.1", "224.0.0.1", "255.255.255.255",
		"64:ff9b::7f00:1", "64:ff9b:1::7f00:1", "::7f00:1", "::a00:1", "2002:7f00:1::1",
	} {
		if guard.Allowed(netip.MustParseAddr(blocked)) {
			t.Errorf("%s must be blocked", blocked)
		}
	}
	for _, public := range []string{"9.9.9.9", "2620:fe::fe"} {
		if !guard.Allowed(netip.MustParseAddr(public)) {
			t.Errorf("%s must be allowed", public)
		}
	}
}

func TestDialBlocksLoopbackUnlessExplicitlyAllowed(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	strict, _ := New("", time.Second)
	// "localhost" proves that the resolved address is checked, not the spelling.
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	for _, address := range []string{listener.Addr().String(), "localhost:" + port} {
		if _, err = strict.DialContext(context.Background(), "tcp", address); !errors.Is(err, ErrBlocked) {
			t.Fatalf("%s: want ErrBlocked, got %v", address, err)
		}
	}
	open, err := New(" 127.0.0.1 , 10.0.0.0/8", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := open.DialContext(context.Background(), "tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if _, err = New("intern", time.Second); err == nil {
		t.Fatal("invalid network accepted")
	}
}

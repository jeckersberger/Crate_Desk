package maildelivery

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestMessageWithSeveralRecipientsAndThread(t *testing.T) {
	message := Message{To: "a@example.test", AdditionalTo: []string{"b@example.test"}, Cc: []string{"c@example.test", "a@example.test"}, Subject: "Re: Test", TextBody: "Text",
		InReplyTo: "zwei@example.test", References: []string{"eins@example.test", "zwei@example.test"}}
	config := testConfig()
	config.BCCEmail = ""
	data, recipients, err := BuildMessage(config, message)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(recipients, []string{"a@example.test", "b@example.test", "c@example.test"}) {
		t.Fatalf("recipients: %v", recipients)
	}
	header, _, _ := strings.Cut(string(data), "\r\n\r\n")
	for _, line := range []string{"To: a@example.test, b@example.test", "Cc: c@example.test, a@example.test", "In-Reply-To: <zwei@example.test>", "References: <eins@example.test>\r\n <zwei@example.test>"} {
		if !strings.Contains(header+"\r\n", line+"\r\n") {
			t.Errorf("missing %q in\n%s", line, header)
		}
	}
	for name, change := range map[string]func(m *Message){
		"cc":         func(m *Message) { m.Cc = []string{"x@example.test\r\nBcc: y@example.test"} },
		"recipient":  func(m *Message) { m.AdditionalTo = []string{"kein-empfaenger"} },
		"reply":      func(m *Message) { m.InReplyTo = "a>\r\nBcc: y@example.test" },
		"references": func(m *Message) { m.References = []string{"a b"} },
		"many":       func(m *Message) { m.Cc = slices.Repeat([]string{"x@example.test"}, 51) },
	} {
		broken := message
		change(&broken)
		if _, _, err := BuildMessage(config, broken); err == nil {
			t.Errorf("%s: invalid value accepted", name)
		}
	}
}

func TestTransportRefusesInternalAddresses(t *testing.T) {
	if _, err := NewGuardedTransport("kein-netz"); err == nil {
		t.Fatal("invalid network list accepted")
	}
	transport, err := NewGuardedTransport("")
	if err != nil {
		t.Fatal(err)
	}
	config := testConfig()
	config.Host = "127.0.0.1"
	if out := transport.Verify(context.Background(), config); out.Code != "address_blocked" {
		t.Fatalf("verify: %+v", out)
	}
	if out := transport.Send(context.Background(), config, Message{To: "a@example.test", Subject: "x", TextBody: "x"}); out.Status != "failure" || out.Code != "address_blocked" {
		t.Fatalf("send: %+v", out)
	}
	permitted, err := NewGuardedTransport("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	config.Port = 1 // nothing listens there: the address itself was accepted
	if out := permitted.Verify(context.Background(), config); out.Code != "connect_failed" {
		t.Fatalf("allowed network: %+v", out)
	}
}

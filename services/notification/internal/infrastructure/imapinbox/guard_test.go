package imapinbox

import (
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
)

func readGuarded(t *testing.T, text string) (string, error) {
	t.Helper()
	server, local := net.Pipe()
	go func() {
		// Small parts: the state must survive any split.
		for rest := text; rest != ""; {
			part := min(7, len(rest))
			if _, err := io.WriteString(server, rest[:part]); err != nil {
				return
			}
			rest = rest[part:]
		}
		_ = server.Close()
	}()
	got, err := io.ReadAll(&guardedConn{Conn: local})
	return string(got), err
}

func TestGuardPassesNormalReplies(t *testing.T) {
	body := strings.Repeat("(", 3000) + "\r\n{99999999999}\r\n"
	text := fmt.Sprintf("* 1 FETCH (UID 5 BODY[] {%d}\r\n%s FLAGS (\\Seen))\r\n", len(body), body) + strings.Repeat("* 2 FETCH (UID 6)\r\n", 1200)
	if got, err := readGuarded(t, text); err != nil || got != text {
		t.Fatalf("normale Antwort abgelehnt: %v", err)
	}
}

func TestGuardStopsHostileReplies(t *testing.T) {
	for name, text := range map[string]string{
		"Verschachtelung":    "* 1 FETCH " + strings.Repeat("(", maxNesting+1),
		"Verteilt":           "* 1 FETCH " + strings.Repeat("(((( {2}\r\nab ", maxNesting),
		"Riesige Angabe":     "* 1 FETCH (BODY[] {4294967295}\r\n",
		"Zahl läuft über":    "* 1 FETCH (BODY[] {99999999999999999999999}\r\n",
		"Als Befehl getarnt": "* X[ {20000000}\r\n" + strings.Repeat("(", 5000),
	} {
		if _, err := readGuarded(t, text); err == nil {
			t.Errorf("%s: nicht erkannt", name)
		}
	}
}

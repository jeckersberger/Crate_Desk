package peer

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
)

func TestConnectAndTalkInBothDirections(t *testing.T) {
	t.Parallel()
	for name, reachable := range map[string]bool{"both reachable": true, "one behind a router": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b, atA, atB := pair(t, reachable)
			a.run()
			b.run()
			viewA, viewB := a.view(atA), b.view(atB)
			if viewA.State != stateConnected || viewB.State != stateConnected || viewA.CheckCode != viewB.CheckCode || len(viewA.CheckCode) != 19 {
				t.Fatalf("views %+v %+v", viewA, viewB)
			}
			if viewA.PeerName != "Ton Nord" || viewB.PeerName != "Licht Süd" || (viewA.PeerAddress != "") != reachable {
				t.Fatalf("names %+v %+v", viewA, viewB)
			}
			a.send(atA, "a1", "a2", "nein", "a3")
			b.send(atB, "b1", "b2")
			eventually(t, "messages arrive in order", func() bool { return b.effects() == "a1,a2,a3" && a.effects() == "b1,b2" })
			eventually(t, "refusal is stored", func() bool {
				return a.count(`federation_outbox WHERE outcome = 'rejected' AND note = 'Das wollen wir nicht.'`) == 1 && a.view(atA).Waiting == 0
			})
			for _, one := range []struct {
				from *side
				to   uuid.UUID
			}{{a, atA}, {b, atB}} {
				if answer, err := one.from.call(one.to, "frage"); err != nil || answer != "erhalten: frage" {
					t.Fatalf("call: %q %v", answer, err)
				}
				if _, err := one.from.call(one.to, "nein"); err == nil || !strings.Contains(err.Error(), "Das wollen wir nicht.") {
					t.Fatalf("refused call: %v", err)
				}
				if err := one.from.link.Call(t.Context(), Partner{TenantID: one.from.tenant, ID: one.to}, "test.unknown", 1, nil); !errors.Is(err, err) || !strings.Contains(err.Error(), "aktualisieren") {
					t.Fatalf("unknown kind: %v", err)
				}
				if result, err := one.from.link.Check(t.Context(), one.from.tenant, one.to); err != nil || !result.OK {
					t.Fatalf("check: %+v %v", result, err)
				}
			}
			// Another company of the same installation cannot use the connection.
			if err := a.link.Call(t.Context(), Partner{TenantID: uuid.New(), ID: atA}, "test.note", "x", nil); !errors.Is(err, ErrNotConnected) {
				t.Fatalf("foreign tenant: %v", err)
			}
		})
	}
}

func TestSendFollowsTheTransaction(t *testing.T) {
	t.Parallel()
	a, _, atA, _ := pair(t, true)
	wanted := errors.New("undo")
	err := database.WithTx(t.Context(), a.pool, func(tx pgx.Tx) error {
		if _, err := a.link.Send(t.Context(), tx, Partner{TenantID: a.tenant, ID: atA}, "test.note", "x"); err != nil {
			return err
		}
		return wanted
	})
	if !errors.Is(err, wanted) || a.count(`federation_outbox`) != 0 {
		t.Fatalf("message survived the rollback: %v", err)
	}
}

func TestOutageDeliversLaterAndOnlyOnce(t *testing.T) {
	t.Parallel()
	for name, reachable := range map[string]bool{"push": true, "poll": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b, atA, _ := pair(t, reachable)
			down := a
			if reachable {
				down = b
			}
			down.tamper(offline)
			a.run()
			b.run()
			a.send(atA, "1", "2", "3")
			if reachable {
				eventually(t, "outage is shown", func() bool {
					v := a.view(atA)
					return v.State == stateUnreachable && v.Waiting == 3 && v.LastError != ""
				})
				if _, err := a.call(atA, "x"); err == nil || !strings.Contains(err.Error(), "PARTNER_UNREACHABLE") {
					t.Fatalf("call during outage: %v", err)
				}
			} else {
				time.Sleep(time.Second)
			}
			// Now the requests are processed, but every other answer gets lost.
			var requests atomic.Int64
			down.tamper(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if requests.Add(1)%2 == 1 {
						next.ServeHTTP(httptest.NewRecorder(), r)
						offline(nil).ServeHTTP(w, r)
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			eventually(t, "all delivered", func() bool { return a.count(`federation_outbox WHERE outcome = 'delivered'`) == 3 })
			if got := b.effects(); got != "1,2,3" {
				t.Fatalf("effects %q after %d requests", got, requests.Load())
			}
			down.tamper(nil)
			eventually(t, "connected again", func() bool { v := a.view(atA); return v.State == stateConnected && v.LastError == "" })
		})
	}
}

func TestSeveralProcessesDoNotSendTwice(t *testing.T) {
	t.Parallel()
	a, b, atA, _ := pair(t, true)
	var messages atomic.Int64
	b.tamper(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/messages") {
				messages.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	})
	var want []string
	for i := range 40 {
		want = append(want, string(rune('A'+i)))
	}
	a.send(atA, want...)
	a.run(a.newLink(), a.newLink(), a.newLink())
	eventually(t, "all delivered", func() bool { return a.count(`federation_outbox WHERE outcome = 'delivered'`) == len(want) })
	if got := b.effects(); got != strings.Join(want, ",") || messages.Load() != int64(len(want)) {
		t.Fatalf("%d requests, effects %q", messages.Load(), got)
	}
}

func TestDisconnectIsImmediateAndAnnounced(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ bReachable, bEnds, partnerOffline bool }{
		"inviter ends":              {bReachable: true},
		"invited ends":              {bReachable: true, bEnds: true},
		"partner without address":   {},
		"side without address ends": {bEnds: true},
		"partner is offline":        {bReachable: true, partnerOffline: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b, atA, atB := pair(t, tt.bReachable)
			from, to, atFrom, atTo := a, b, atA, atB
			if tt.bEnds {
				from, to, atFrom, atTo = b, a, atB, atA
			}
			if tt.partnerOffline {
				to.tamper(offline)
			}
			from.send(atFrom, "zu spät")
			to.send(atTo, "auch zu spät")
			from.must(from.link.Disconnect(t.Context(), from.tenant, atFrom))
			if _, err := from.call(atFrom, "x"); !errors.Is(err, ErrNotConnected) {
				t.Fatalf("call after disconnect: %v", err)
			}
			if v := from.view(atFrom); v.State != stateDisconnected || v.DisconnectedBy != byUs || v.Waiting != 0 {
				t.Fatalf("view %+v", v)
			}
			if from.count(`federation_connections WHERE peer_public_key IS NOT NULL`) != 0 {
				t.Fatal("key was kept")
			}
			from.run()
			if tt.partnerOffline {
				time.Sleep(500 * time.Millisecond)
				to.tamper(nil)
			}
			to.run()
			eventually(t, "partner learns it", func() bool {
				v := to.view(atTo)
				return v.State == stateDisconnected && v.DisconnectedBy == byPartner && v.Waiting == 0
			})
			if from.effects() != "" || to.effects() != "" {
				t.Fatalf("messages took effect after the end: %q %q", from.effects(), to.effects())
			}
		})
	}
}

func TestBlockedPartnerIsCutOffAtOnce(t *testing.T) {
	t.Parallel()
	a, b, atA, atB := pair(t, true)
	a.run()
	b.run()
	a.exec(`UPDATE federation_partners SET status = 'blocked'`)
	if _, err := b.call(atB, "x"); err == nil || !strings.Contains(err.Error(), "getrennt oder gesperrt") {
		t.Fatalf("blocked partner got through: %v", err)
	}
	if _, err := a.call(atA, "x"); !errors.Is(err, ErrPartnerPaused) {
		t.Fatalf("call to blocked partner: %v", err)
	}
	b.send(atB, "später")
	time.Sleep(1500 * time.Millisecond)
	if a.effects() != "" || a.view(atA).State != statePaused {
		t.Fatal("message of a blocked partner took effect")
	}
	a.exec(`UPDATE federation_partners SET status = 'active'`)
	eventually(t, "message after unblocking", func() bool { return a.effects() == "später" })
}

func TestAddressChangeReachesThePartner(t *testing.T) {
	t.Parallel()
	a, b, atA, atB := pair(t, true)
	a.run()
	b.run()
	_, err := b.link.SaveProfile(t.Context(), b.tenant, ProfileInput{Name: "Ton Nord GmbH", AddressMode: addressNone})
	b.must(err)
	eventually(t, "partner knows name and address", func() bool { v := a.view(atA); return v.PeerName == "Ton Nord GmbH" && v.PeerAddress == "" })
	a.send(atA, "per Abholung")
	eventually(t, "message is collected", func() bool { return b.effects() == "per Abholung" })
	// Both without an address: nobody can start, and the list says so.
	_, err = a.link.SaveProfile(t.Context(), a.tenant, ProfileInput{Name: "Licht Süd", AddressMode: addressNone})
	a.must(err)
	eventually(t, "both sides are told", func() bool {
		return a.view(atA).State == stateUnreachable && strings.Contains(b.view(atB).LastError, "Keine der beiden Firmen")
	})
}

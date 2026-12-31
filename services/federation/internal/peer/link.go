package peer

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"regexp"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
)

const (
	callTimeout    = 10 * time.Second
	messageTimeout = 14 * time.Second // below the write timeout of the receiving server
	pollHold       = 25 * time.Second
	// A partner that collects its messages itself is asked nothing after this silence.
	pollSilence = 90 * time.Second
)

// Partner names a connected company. ID is the id of its federation_partners row.
type Partner struct {
	TenantID uuid.UUID
	ID       uuid.UUID
	Name     string
}

// Handler processes a message or answers a question of a partner. Everything it
// writes through tx takes effect together with the receipt, exactly once per
// message. The payload comes from another company and must be checked like user
// input; ownership has to be checked against partner.
type Handler func(ctx context.Context, tx pgx.Tx, partner Partner, payload json.RawMessage) (answer any, err error)

// Config holds the settings of the installation.
type Config struct {
	EncryptionKey string // FEDERATION_ENCRYPTION_KEY, may be empty
	PublicURL     string // PUBLIC_APP_URL, default address of every company
	AllowPrivate  bool   // FEDERATION_ALLOW_PRIVATE
}

// Link connects the companies of this installation with their partners.
type Link struct {
	pool           *pgxpool.Pool
	codec          *maildelivery.Codec // nil without a valid key
	client         *client
	defaultAddress string
	handlers       map[string]Handler
	logger         zerolog.Logger

	questions *bell // rings per partner: something to collect
	answers   *bell // rings per question
	polls     *newest
	slots     *slots
	perPeer   *window
	perDay    *window // messages; every one leaves a receipt in the database
	perClient *window
	stop      chan struct{}

	now     func() time.Time
	backoff func(failures int) time.Duration
	hold    time.Duration
}

// New creates the link. Without a valid encryption key it still works for
// everything that needs no connection and explains the missing setting.
func New(pool *pgxpool.Pool, cfg Config, logger zerolog.Logger) (*Link, error) {
	outgoing, err := newClient(cfg.AllowPrivate)
	if err != nil {
		return nil, err
	}
	l := &Link{
		pool: pool, client: outgoing, handlers: map[string]Handler{}, logger: logger.With().Str("module", "peer").Logger(),
		questions: newBell(), answers: newBell(), polls: newNewest(), slots: newSlots(4),
		perPeer: newWindow(1200, time.Minute), perDay: newWindow(20_000, 24*time.Hour), perClient: newWindow(30, 10*time.Minute),
		stop: make(chan struct{}), now: time.Now, backoff: backoff, hold: pollHold,
	}
	l.defaultAddress, _ = outgoing.normalizeAddress(cfg.PublicURL)
	if l.codec, err = maildelivery.NewCodec(cfg.EncryptionKey); err != nil {
		l.codec = nil
		l.logger.Warn().Msg("FEDERATION_ENCRYPTION_KEY is missing or not 32 bytes in base64: connections between companies are disabled")
	}
	l.handlers[kindCheck] = l.handleCheck
	l.handlers[kindProfile] = l.handleProfile
	return l, nil
}

var validKind = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z0-9_-]+)+$`)

// Handle registers the handler for a kind such as "rental.requested". Call it
// before Run. Messages and questions share the kinds. Kinds starting with
// "peer." belong to this package.
func (l *Link) Handle(kind string, handler Handler) {
	if _, taken := l.handlers[kind]; taken || handler == nil || len(kind) > 100 || !validKind.MatchString(kind) || kind[:min(5, len(kind))] == "peer." {
		panic("peer: invalid or duplicate handler " + kind)
	}
	l.handlers[kind] = handler
}

// Send stores a message in the caller's transaction. It is delivered after the
// commit: in order per partner, repeated until the partner confirms it, and
// effective exactly once there. The returned id names the message.
func (l *Link) Send(ctx context.Context, tx pgx.Tx, partner Partner, kind string, payload any) (uuid.UUID, error) {
	raw, err := encodePayload(payload)
	if err != nil {
		return uuid.Nil, err
	}
	conn, err := lockConnection(ctx, tx, partner)
	if err != nil {
		return uuid.Nil, err
	}
	id := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO federation_outbox (id, tenant_id, partner_id, connection_id, kind, payload)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, conn.TenantID, conn.PartnerID, conn.ConnectionID, kind, string(raw))
	if err != nil {
		return uuid.Nil, fmt.Errorf("peer: store message: %w", err)
	}
	return id, nil
}

// Call asks a partner and waits at most ten seconds. answer may be nil. Without
// an answer it returns an AppError with a text for the user (ErrUnreachable by
// code); a refusal by the partner's handler returns its text as a conflict.
func (l *Link) Call(ctx context.Context, partner Partner, kind string, payload, answer any) error {
	raw, err := encodePayload(payload)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	conn, err := l.connection(ctx, partner.TenantID, partner.ID)
	if err != nil {
		return err
	}
	question := message{ID: uuid.New(), Kind: kind, Payload: raw}
	var got *reply
	if conn.PeerAddress != "" {
		got, err = l.contact(ctx, conn, "/call", question)
	} else {
		got, err = l.askPoller(ctx, conn, question)
	}
	if err != nil {
		return userError(err)
	}
	switch got.Status {
	case statusOK:
		if answer == nil {
			return nil
		}
		if err := json.Unmarshal(got.Answer, answer); err != nil {
			return errors.Wrap(ErrUnreachable, "Die Antwort des Partners ist unlesbar. Bitte beide Seiten aktualisieren.")
		}
		return nil
	case statusRejected:
		return errors.New("PARTNER_REFUSED", got.Text, 409)
	case statusUnsupported:
		return errors.Wrap(ErrUnreachable, textUpdate)
	default:
		return errors.Wrap(ErrUnreachable, textFailed)
	}
}

const (
	textUpdate = "Der Partner kennt diese Funktion noch nicht. Er muss CrateDesk aktualisieren."
	textFailed = "Beim Partner ist ein Fehler aufgetreten. Es wird später erneut versucht."
)

func encodePayload(payload any) (json.RawMessage, error) {
	raw, err := encode(payload)
	if err != nil {
		return nil, fmt.Errorf("peer: encode payload: %w", err)
	}
	if len(raw) > maxPayload {
		return nil, stderrors.New("peer: payload too large")
	}
	return raw, nil
}

// contact sends a signed request over an existing connection and records
// whether the partner could be reached.
func (l *Link) contact(ctx context.Context, conn *connection, path string, body any) (*reply, error) {
	own, err := l.identity(ctx, conn.TenantID)
	if err != nil {
		return nil, err
	}
	sign, err := l.signer(own)
	if err != nil {
		return nil, err
	}
	got, err := l.client.post(ctx, l.now(), own.InstanceID, target{instance: conn.PeerInstance, key: conn.PeerKey, address: conn.PeerAddress}, path, body, sign)
	// The outcome counts even if the caller has given up in the meantime.
	note, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err != nil {
		return nil, stderrors.Join(err, l.contactFailed(note, conn, asLinkError(err)))
	}
	return got, l.contactWorked(note, conn)
}

func backoff(failures int) time.Duration {
	steps := []time.Duration{5 * time.Second, 15 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}
	return steps[min(max(failures, 1), len(steps))-1]
}

// Run delivers messages, collects messages from partners that cannot reach us
// and cleans up, until ctx ends. Several processes may run at the same time.
func (l *Link) Run(ctx context.Context) {
	var wg sync.WaitGroup
	if l.codec != nil {
		wg.Go(func() { l.repeat(ctx, "deliver messages", time.Second, l.deliverDue) })
		wg.Go(func() { l.repeat(ctx, "collect messages", 2*time.Second, l.startPolls) })
		wg.Go(func() { l.repeat(ctx, "announce disconnects", 2*time.Second, l.sendFarewells) })
	}
	wg.Go(func() { l.repeat(ctx, "clean up", time.Minute, l.cleanUp) })
	<-ctx.Done()
	close(l.stop) // answers waiting polls, so the server can shut down
	wg.Wait()
}

func (l *Link) repeat(ctx context.Context, what string, pause time.Duration, work func(context.Context, *sync.WaitGroup) error) {
	var running sync.WaitGroup
	defer running.Wait()
	ticker := time.NewTicker(pause)
	defer ticker.Stop()
	for {
		if err := work(ctx, &running); err != nil && ctx.Err() == nil {
			l.logger.Warn().Err(err).Msg("failed to " + what + ", will be repeated")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (l *Link) cleanUp(ctx context.Context, _ *sync.WaitGroup) error {
	batch := &pgx.Batch{}
	batch.Queue(`DELETE FROM federation_nonces WHERE seen_at < NOW() - INTERVAL '15 minutes'`)
	batch.Queue(`DELETE FROM federation_questions WHERE expires_at < NOW() - INTERVAL '1 minute'`)
	batch.Queue(`DELETE FROM federation_farewells WHERE expires_at < NOW()`)
	batch.Queue(`DELETE FROM federation_outbox WHERE finished_at < NOW() - INTERVAL '30 days'`)
	batch.Queue(`DELETE FROM federation_invitations WHERE used_at IS NULL AND expires_at < NOW() - INTERVAL '30 days'`)
	return l.pool.SendBatch(ctx, batch).Close()
}

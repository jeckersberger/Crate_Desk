package application

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

const (
	initialMessages  = 200              // Newest messages taken over from a new mailbox.
	fetchBatch       = 50               // UIDs requested at once.
	syncBudget       = 3 * time.Minute  // A longer import continues in the next run.
	syncTimeout      = 5 * time.Minute  // Hard limit of one background import.
	syncLease        = 7 * time.Minute  // Longer than any import may take.
	manualSyncLimit  = 75 * time.Second // A user is waiting for the answer.
	sendingExpiry    = 10 * time.Minute // Longer than any send may take.
	maxSyncBackoff   = time.Hour
	parallelSyncs    = 4
	failuresToNotify = 3
)

// MailEvents informs users about results of the import.
type MailEvents interface {
	NewMail(ctx context.Context, m *domain.Mailbox, unread []*domain.MailMessage)
	SyncFailed(ctx context.Context, m *domain.Mailbox, code string)
}

// MailSyncService imports new messages. It only reads from the mail server.
type MailSyncService struct {
	repo      domain.MailSyncRepository
	mailboxes domain.MailboxRepository
	secrets   *MailboxSecrets
	inbox     domain.InboxClient
	events    MailEvents
	interval  time.Duration
	logger    zerolog.Logger
}

func NewMailSyncService(repo domain.MailSyncRepository, mailboxes domain.MailboxRepository, secrets *MailboxSecrets, inbox domain.InboxClient,
	events MailEvents, interval time.Duration, logger zerolog.Logger) *MailSyncService {
	return &MailSyncService{repo: repo, mailboxes: mailboxes, secrets: secrets, inbox: inbox, events: events, interval: interval,
		logger: logger.With().Str("service", "mail_sync").Logger()}
}

// Run imports all due mailboxes until ctx ends and waits for running imports.
func (s *MailSyncService) Run(ctx context.Context) {
	ticker := time.NewTicker(min(s.interval, 15*time.Second))
	defer ticker.Stop()
	slots := make(chan struct{}, parallelSyncs)
	var running sync.WaitGroup
	defer running.Wait()
	for {
		s.startDue(ctx, slots, &running)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *MailSyncService) startDue(ctx context.Context, slots chan struct{}, running *sync.WaitGroup) {
	if _, err := s.repo.ExpireSending(ctx, time.Now().Add(-sendingExpiry)); err != nil && ctx.Err() == nil {
		s.logger.Error().Err(err).Msg("expire interrupted messages")
	}
	due, err := s.repo.Due(ctx, time.Now(), 50)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Error().Err(err).Msg("list due mailboxes")
		}
		return
	}
	for _, id := range due {
		select {
		case slots <- struct{}{}:
		default:
			return // The lease keeps the rest due for the next tick.
		}
		running.Add(1)
		go func() {
			defer running.Done()
			defer func() { <-slots }()
			if _, _, syncErr := s.syncMailbox(ctx, id, syncTimeout); syncErr != nil && ctx.Err() == nil {
				s.logger.Error().Err(syncErr).Str("mailbox_id", id.String()).Msg("mail import")
			}
		}()
	}
}

// SyncNow imports on request of a user and returns the number of new messages.
func (s *MailSyncService) SyncNow(ctx context.Context, actor domain.Actor, id uuid.UUID) (int, error) {
	if _, err := s.mailboxes.Get(ctx, actor, id); err != nil {
		return 0, err
	}
	added, started, err := s.syncMailbox(context.WithoutCancel(ctx), id, manualSyncLimit)
	if err != nil {
		code := inboxCode(err)
		return added, apperrors.New("MAIL_SYNC_FAILED", domain.MailCodeText(code), http.StatusBadGateway)
	}
	if !started {
		return 0, apperrors.New("MAIL_SYNC_RUNNING", "Dieses Postfach wird gerade schon abgerufen.", http.StatusConflict)
	}
	return added, nil
}

func (s *MailSyncService) syncMailbox(ctx context.Context, id uuid.UUID, timeout time.Duration) (added int, started bool, err error) {
	m, err := s.repo.Lease(ctx, id, time.Now().Add(syncLease))
	if err != nil || m == nil {
		return 0, false, err
	}
	initial := m.LastSyncAt == nil
	importCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stored, complete, err := s.importNew(importCtx, m)
	stopping := ctx.Err() != nil
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer stop()
	if stopping && err != nil {
		return len(stored), true, s.repo.Release(ctx, m)
	}
	code, next := "", time.Now().Add(s.interval)
	if err != nil {
		code, next = inboxCode(err), time.Now().Add(syncBackoff(s.interval, m.SyncFailures+1))
	} else if !complete {
		next = time.Now()
	}
	if finishErr := s.repo.Finish(ctx, m, code, next); finishErr != nil {
		return len(stored), true, finishErr
	}
	if unread := unreadOnly(stored); !initial && len(unread) > 0 {
		s.events.NewMail(ctx, m, unread)
	}
	if err != nil && m.SyncFailures+1 == failuresToNotify {
		s.events.SyncFailed(ctx, m, code)
	}
	return len(stored), true, err
}

// importNew stores messages batch by batch, so an interrupted import continues
// where it stopped. It returns the messages that were not known before.
func (s *MailSyncService) importNew(ctx context.Context, m *domain.Mailbox) (stored []*domain.MailMessage, complete bool, err error) {
	password, err := s.secrets.open(m)
	if err != nil {
		return nil, false, err
	}
	session, err := s.inbox.Open(ctx, m.MailboxSettings, password)
	if err != nil {
		return nil, false, err
	}
	defer session.Close()
	if session.UIDValidity() != m.UIDValidity {
		if err = s.repo.StartGeneration(ctx, m, session.UIDValidity()); err != nil {
			return nil, false, err
		}
	}
	uids, err := session.NewUIDs(m.LastUID, initialMessages)
	if err != nil {
		return nil, false, err
	}
	started := time.Now()
	for len(uids) > 0 {
		if time.Since(started) > syncBudget {
			return stored, false, nil
		}
		batch := uids[:min(len(uids), fetchBatch)]
		messages, fetchErr := session.Fetch(batch)
		if fetchErr != nil {
			return stored, false, fetchErr
		}
		last := batch[len(batch)-1]
		if len(messages) > 0 {
			last = messages[len(messages)-1].UID // Fetch may return only the first part.
		}
		if _, err = s.repo.StoreInbound(ctx, m, messages, last); err != nil {
			return stored, false, err
		}
		for _, message := range messages {
			if message.ID != uuid.Nil {
				message.Attachments, message.BodyHTML = nil, "" // Stored; free the memory.
				stored = append(stored, message)
			}
		}
		for len(uids) > 0 && uids[0] <= last {
			uids = uids[1:]
		}
	}
	return stored, true, nil
}

func unreadOnly(messages []*domain.MailMessage) []*domain.MailMessage {
	unread := []*domain.MailMessage{}
	for _, m := range messages {
		if !m.IsRead {
			unread = append(unread, m)
		}
	}
	return unread
}

// syncBackoff doubles the interval per failure so that a wrong password does
// not lock the account at the mail provider.
func syncBackoff(interval time.Duration, failures int) time.Duration {
	delay := interval
	for i := 0; i < failures && delay < maxSyncBackoff; i++ {
		delay *= 2
	}
	return max(interval, min(delay, maxSyncBackoff))
}

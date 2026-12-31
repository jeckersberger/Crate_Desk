package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	backupRunLimit   = time.Hour
	backupRetryAfter = time.Hour
	backupStartDelay = time.Minute
)

// AutomaticBackupState is what survives a restart of the service.
type AutomaticBackupState struct {
	LastSuccessAt   *time.Time `json:"last_success_at,omitempty"`
	LastSuccessFile string     `json:"last_success_file,omitempty"`
	LastFailureAt   *time.Time `json:"last_failure_at,omitempty"`
}

// BackupScheduleStatus is shown to administrators.
type BackupScheduleStatus struct {
	AutomaticBackupState
	Enabled   bool       `json:"enabled"`
	DailyTime string     `json:"daily_time,omitempty"`
	Timezone  string     `json:"timezone,omitempty"`
	Running   bool       `json:"running"`
	NextRunAt *time.Time `json:"next_run_at,omitempty"`
	// StateError is set when the stored result of earlier runs is unreadable.
	StateError bool `json:"state_error"`
}

// AutomaticBackupStore creates automatic backups and keeps their last result.
type AutomaticBackupStore interface {
	CreateAutomatic(context.Context) (BackupEntry, error)
	LoadAutomaticState() (AutomaticBackupState, error)
	SaveAutomaticState(AutomaticBackupState) error
}

// BackupSchedule is the configured daily time. The zero value is disabled.
type BackupSchedule struct {
	Enabled      bool
	Hour, Minute int
	Location     *time.Location
}

// ParseBackupSchedule reads "HH:MM"; "off" disables automatic backups.
func ParseBackupSchedule(value, timezone string) (BackupSchedule, error) {
	value = strings.TrimSpace(value)
	if strings.EqualFold(value, "off") {
		return BackupSchedule{}, nil
	}
	clock, err := time.Parse("15:04", value)
	if err != nil {
		return BackupSchedule{}, fmt.Errorf("backup time must be HH:MM or off: %w", err)
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return BackupSchedule{}, fmt.Errorf("backup timezone: %w", err)
	}
	return BackupSchedule{Enabled: true, Hour: clock.Hour(), Minute: clock.Minute(), Location: location}, nil
}

// next returns the first scheduled time after t in local wall-clock time, so
// the backup keeps its hour across daylight saving changes.
func (s BackupSchedule) next(t time.Time) time.Time {
	local := t.In(s.Location)
	candidate := s.on(local, 0)
	if !candidate.After(t) {
		candidate = s.on(local, 1)
	}
	return candidate
}

// previous returns the latest scheduled time that is not after t.
func (s BackupSchedule) previous(t time.Time) time.Time {
	local := t.In(s.Location)
	candidate := s.on(local, 0)
	if candidate.After(t) {
		candidate = s.on(local, -1)
	}
	return candidate
}

func (s BackupSchedule) on(day time.Time, offset int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day()+offset, s.Hour, s.Minute, 0, 0, s.Location)
}

// BackupScheduler runs one backup per day and remembers the last result.
type BackupScheduler struct {
	store    AutomaticBackupStore
	schedule BackupSchedule
	logger   zerolog.Logger
	now      func() time.Time

	mu         sync.Mutex
	state      AutomaticBackupState
	stateError bool
	running    bool
	nextRun    time.Time
}

// NewBackupScheduler loads the last result. An unreadable state is reported in
// the status instead of preventing backups or the start of the service.
func NewBackupScheduler(store AutomaticBackupStore, schedule BackupSchedule, logger zerolog.Logger) *BackupScheduler {
	scheduler := &BackupScheduler{store: store, schedule: schedule, logger: logger, now: time.Now}
	state, err := store.LoadAutomaticState()
	if err != nil {
		logger.Error().Err(err).Msg("automatic backup state is unreadable")
		scheduler.stateError = true
	}
	scheduler.state = state
	return scheduler
}

// Status returns a snapshot for the administration page.
func (s *BackupScheduler) Status() BackupScheduleStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := BackupScheduleStatus{
		AutomaticBackupState: s.state, Enabled: s.schedule.Enabled,
		Running: s.running, StateError: s.stateError,
	}
	if s.schedule.Enabled {
		status.DailyTime = fmt.Sprintf("%02d:%02d", s.schedule.Hour, s.schedule.Minute)
		status.Timezone = s.schedule.Location.String()
		if !s.nextRun.IsZero() {
			next := s.nextRun.UTC()
			status.NextRunAt = &next
		}
	}
	return status
}

// Run blocks until ctx ends. A run missed while the service was down is made
// up shortly after the start.
func (s *BackupScheduler) Run(ctx context.Context) {
	if !s.schedule.Enabled {
		s.logger.Warn().Msg("automatic backups are disabled")
		return
	}
	next := s.firstRun()
	for {
		s.setNext(next)
		// Waking up regularly keeps the schedule correct after clock changes.
		if !s.waitUntil(ctx, next) {
			return
		}
		succeeded := s.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		next = s.schedule.next(s.now())
		if retry := s.now().Add(backupRetryAfter); !succeeded && retry.Before(next) {
			next = retry
		}
	}
}

func (s *BackupScheduler) firstRun() time.Time {
	s.mu.Lock()
	last := s.state.LastSuccessAt
	s.mu.Unlock()
	now := s.now()
	if last == nil || last.Before(s.schedule.previous(now)) {
		return now.Add(backupStartDelay)
	}
	return s.schedule.next(now)
}

func (s *BackupScheduler) waitUntil(ctx context.Context, target time.Time) bool {
	for {
		remaining := target.Sub(s.now())
		if remaining <= 0 {
			return ctx.Err() == nil
		}
		timer := time.NewTimer(min(remaining, time.Minute))
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
}

func (s *BackupScheduler) runOnce(ctx context.Context) bool {
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()

	runCtx, cancel := context.WithTimeout(ctx, backupRunLimit)
	entry, err := s.store.CreateAutomatic(runCtx)
	cancel()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = false
	if err != nil && ctx.Err() != nil {
		return false // shutdown, not a failed backup
	}
	finished := s.now().UTC()
	if err != nil {
		s.state.LastFailureAt = &finished
		s.logger.Error().Err(err).Msg("automatic backup failed")
	} else {
		s.state.LastSuccessAt, s.state.LastSuccessFile = &finished, entry.Filename
		s.logger.Info().Str("file", entry.Filename).Int64("size", entry.Size).Msg("automatic backup created")
	}
	saveErr := s.store.SaveAutomaticState(s.state)
	s.stateError = saveErr != nil
	if saveErr != nil {
		s.logger.Error().Err(errors.Join(errors.New("automatic backup state not saved"), saveErr)).Send()
	}
	return err == nil
}

func (s *BackupScheduler) setNext(next time.Time) {
	s.mu.Lock()
	s.nextRun = next
	s.mu.Unlock()
}

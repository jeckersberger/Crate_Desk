package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

type backupStoreStub struct {
	state   AutomaticBackupState
	loadErr error
	saved   []AutomaticBackupState
	create  func(context.Context) (BackupEntry, error)
}

func (s *backupStoreStub) CreateAutomatic(ctx context.Context) (BackupEntry, error) {
	return s.create(ctx)
}
func (s *backupStoreStub) LoadAutomaticState() (AutomaticBackupState, error) {
	return s.state, s.loadErr
}
func (s *backupStoreStub) SaveAutomaticState(state AutomaticBackupState) error {
	s.saved = append(s.saved, state)
	return nil
}

func mustSchedule(t *testing.T, value string) BackupSchedule {
	t.Helper()
	schedule, err := ParseBackupSchedule(value, "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return schedule
}

func TestParseBackupSchedule(t *testing.T) {
	if schedule, err := ParseBackupSchedule(" OFF ", "invalid"); err != nil || schedule.Enabled {
		t.Fatalf("off must disable backups: %+v %v", schedule, err)
	}
	for _, value := range []string{"", "25:00", "2 Uhr", "02:61"} {
		if _, err := ParseBackupSchedule(value, "Europe/Berlin"); err == nil {
			t.Errorf("%q must be rejected", value)
		}
	}
	if _, err := ParseBackupSchedule("02:30", "Mond/Krater"); err == nil {
		t.Error("unknown timezone must be rejected")
	}
}

func TestBackupScheduleKeepsLocalHourAcrossDST(t *testing.T) {
	schedule := mustSchedule(t, "03:30")
	// Germany changes to winter time on 2026-10-25.
	before := time.Date(2026, 10, 24, 12, 0, 0, 0, schedule.Location)
	next := schedule.next(before)
	if next.UTC().Format(time.RFC3339) != "2026-10-25T02:30:00Z" {
		t.Fatalf("unexpected next run %s", next.UTC())
	}
	if again := schedule.next(next); !again.After(next) || again.In(schedule.Location).Hour() != 3 {
		t.Fatalf("schedule must advance, got %s", again)
	}
}

func TestBackupSchedulerCatchesUpMissedRun(t *testing.T) {
	schedule := mustSchedule(t, "02:30")
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, schedule.Location)
	recent, old := now.Add(-2*time.Hour), now.Add(-30*time.Hour)
	for _, tc := range []struct {
		name string
		last *time.Time
		want time.Time
	}{
		{"never", nil, now.Add(backupStartDelay)},
		{"missed", &old, now.Add(backupStartDelay)},
		{"done today", &recent, time.Date(2026, 12, 25, 2, 30, 0, 0, schedule.Location)},
	} {
		scheduler := NewBackupScheduler(&backupStoreStub{state: AutomaticBackupState{LastSuccessAt: tc.last}}, schedule, zerolog.Nop())
		scheduler.now = func() time.Time { return now }
		if got := scheduler.firstRun(); !got.Equal(tc.want) {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestBackupSchedulerRecordsFailureAndSuccess(t *testing.T) {
	fail := true
	store := &backupStoreStub{create: func(context.Context) (BackupEntry, error) {
		if fail {
			return BackupEntry{}, errors.New("disk full")
		}
		return BackupEntry{Filename: "cratedesk_auto_20261224_013000000.sql.gz"}, nil
	}}
	scheduler := NewBackupScheduler(store, mustSchedule(t, "02:30"), zerolog.Nop())
	if scheduler.runOnce(context.Background()) {
		t.Fatal("failed run reported as success")
	}
	if status := scheduler.Status(); status.LastFailureAt == nil || status.LastSuccessAt != nil || status.Running {
		t.Fatalf("unexpected status %+v", status)
	}
	fail = false
	if !scheduler.runOnce(context.Background()) {
		t.Fatal("successful run reported as failure")
	}
	status := scheduler.Status()
	if status.LastSuccessAt == nil || status.LastSuccessFile == "" || status.LastFailureAt == nil || len(store.saved) != 2 {
		t.Fatalf("unexpected status %+v", status)
	}
}

func TestBackupSchedulerShutdownIsNoFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &backupStoreStub{create: func(runCtx context.Context) (BackupEntry, error) {
		cancel()
		<-runCtx.Done()
		return BackupEntry{}, runCtx.Err()
	}}
	scheduler := NewBackupScheduler(store, mustSchedule(t, "02:30"), zerolog.Nop())
	scheduler.runOnce(ctx)
	if scheduler.Status().LastFailureAt != nil || len(store.saved) != 0 {
		t.Fatal("shutdown must not be recorded as a failed backup")
	}
}

func TestDisabledBackupSchedulerReturns(t *testing.T) {
	scheduler := NewBackupScheduler(&backupStoreStub{loadErr: errors.New("broken")}, BackupSchedule{}, zerolog.Nop())
	scheduler.Run(context.Background())
	if status := scheduler.Status(); status.Enabled || !status.StateError || status.NextRunAt != nil {
		t.Fatalf("unexpected status %+v", status)
	}
}

package application

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

type releaseStub struct {
	release Release
	err     error
	calls   int
}

func (s *releaseStub) Latest(context.Context) (Release, error) {
	s.calls++
	return s.release, s.err
}

const testChangelog = "# Änderungen\r\n\r\n## 2.10.0 (2027-02-01)\r\n\r\n- Zehn\r\n\r\n## 2.2.0 (2027-01-10)\n\n- Eins\n- Zwei\n\n## Unlesbar\n- ignoriert\n\n## 2.1.0\n- Alt\n"

func newTestChecker(installed string, server, scanner *releaseStub) *UpdateChecker {
	return NewUpdateChecker(installed, server, scanner, true, zerolog.Nop())
}

func TestUpdateSearchComparesNumbersAndListsMissedVersions(t *testing.T) {
	server := &releaseStub{release: Release{Version: "2.10.0\n", Changelog: testChangelog}}
	scanner := &releaseStub{release: Release{Version: "2.4.0", Changelog: "## 2.4.0\n- App\n## 2.3.0\n- Alt\n"}}
	status := newTestChecker("2.1.0", server, scanner).Check(context.Background())
	if status.State != UpdateAvailable || status.Latest != "2.10.0" || status.CheckedAt == nil {
		t.Fatalf("status: %+v", status)
	}
	want := []ReleaseNote{
		{Version: "2.10.0", Date: "2027-02-01", Changes: []string{"Zehn"}},
		{Version: "2.2.0", Date: "2027-01-10", Changes: []string{"Eins", "Zwei"}},
	}
	if !reflect.DeepEqual(status.Notes, want) {
		t.Errorf("notes: %+v", status.Notes)
	}
	if status.ScannerLatest != "2.4.0" || len(status.ScannerNotes) != 1 || status.ScannerNotes[0].Changes[0] != "App" {
		t.Errorf("scanner: %+v", status)
	}
}

func TestUpdateSearchTellsItsAnswersApart(t *testing.T) {
	for _, test := range []struct {
		name, installed string
		source          releaseStub
		want            UpdateState
	}{
		{"same", "2.0.0", releaseStub{release: Release{Version: "2.0.0"}}, UpdateCurrent},
		{"installed is newer", "2.10.0", releaseStub{release: Release{Version: "2.9.9"}}, UpdateCurrent},
		{"installed unknown", "", releaseStub{release: Release{Version: "2.0.0"}}, UpdateUnknown},
		{"nothing published", "2.0.0", releaseStub{err: ErrNoRelease}, UpdateNone},
		{"offline", "2.0.0", releaseStub{err: errors.New("offline")}, UpdateFailed},
		{"unreadable", "2.0.0", releaseStub{release: Release{Version: "<html>"}}, UpdateFailed},
	} {
		if got := newTestChecker(test.installed, &test.source, &releaseStub{err: ErrNoRelease}).Check(context.Background()); got.State != test.want || len(got.Notes) != 0 {
			t.Errorf("%s: %+v", test.name, got)
		}
	}
}

func TestFailedSearchKeepsTheFoundVersionAndRepeatedChecksArePaced(t *testing.T) {
	server := &releaseStub{release: Release{Version: "2.1.0", Changelog: testChangelog}}
	checker := newTestChecker("2.0.0", server, &releaseStub{err: ErrNoRelease})
	now := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)
	checker.now = func() time.Time { return now }
	checker.Check(context.Background())
	checker.Check(context.Background())
	if server.calls != 1 {
		t.Fatalf("asked %d times at once", server.calls)
	}
	now, server.err = now.Add(time.Hour), errors.New("offline")
	status := checker.Check(context.Background())
	if status.State != UpdateFailed || status.Latest != "2.1.0" || len(status.Notes) != 1 {
		t.Errorf("found version was lost: %+v", status)
	}
}

func TestCancelledSearchIsNotReportedAsFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source := &releaseStub{err: context.Canceled}
	if status := newTestChecker("2.0.0", source, source).Check(ctx); status.State != UpdatePending || status.CheckedAt != nil {
		t.Errorf("status: %+v", status)
	}
}

func TestDisabledSearchNeverAsks(t *testing.T) {
	source := &releaseStub{}
	checker := NewUpdateChecker("2.0.0", source, source, false, zerolog.Nop())
	checker.Run(context.Background())
	if source.calls != 0 || checker.Status().Enabled {
		t.Error("disabled search was active")
	}
}

func TestReleaseNotesAreLimited(t *testing.T) {
	text := "## 3.0.0\n" + strings.Repeat("- "+strings.Repeat("ä", 400)+"\n", 40)
	installed, _ := parseVersion("2.0.0")
	latest, _ := parseVersion("3.0.0")
	notes := releaseNotes(text, &installed, latest)
	if len(notes) != 1 || len(notes[0].Changes) != maxNoteChanges || len([]rune(notes[0].Changes[0])) != maxChangeLength+1 {
		t.Errorf("limits not applied: %d", len(notes))
	}
}

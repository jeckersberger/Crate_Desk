package application

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	updateStartDelay  = time.Minute
	updateInterval    = 24 * time.Hour
	updateRetryAfter  = time.Hour
	updateCheckLimit  = 30 * time.Second
	updateManualPause = 30 * time.Second
)

// ErrNoRelease means that the project publishes no version number yet.
var ErrNoRelease = errors.New("no published version")

// ReleaseNote lists the changes of one version.
type ReleaseNote struct {
	Version string   `json:"version"`
	Date    string   `json:"date,omitempty"`
	Changes []string `json:"changes"`
}

// Release is the version a project currently publishes.
type Release struct {
	Version   string
	Changelog string
}

// ReleaseSource reads the published version of one project.
type ReleaseSource interface {
	Latest(context.Context) (Release, error)
}

// UpdateState tells "nothing newer" and "could not check" apart.
type UpdateState string

const (
	UpdatePending   UpdateState = "pending"
	UpdateCurrent   UpdateState = "current"
	UpdateAvailable UpdateState = "available"
	UpdateUnknown   UpdateState = "unknown_installed"
	UpdateNone      UpdateState = "no_release"
	UpdateFailed    UpdateState = "failed"
)

// UpdateStatus is shown to administrators.
type UpdateStatus struct {
	Enabled   bool          `json:"enabled"`
	State     UpdateState   `json:"state"`
	Installed string        `json:"installed"`
	Latest    string        `json:"latest,omitempty"`
	Notes     []ReleaseNote `json:"notes"`
	// ScannerLatest is the published version of the scanner app; empty when unknown.
	ScannerLatest string        `json:"scanner_latest,omitempty"`
	ScannerState  UpdateState   `json:"scanner_state"`
	ScannerNotes  []ReleaseNote `json:"scanner_notes"`
	CheckedAt     *time.Time    `json:"checked_at,omitempty"`
}

// UpdateChecker looks for new versions once a day. It never installs anything.
type UpdateChecker struct {
	server, scanner ReleaseSource
	enabled         bool
	logger          zerolog.Logger
	now             func() time.Time

	checking sync.Mutex
	mu       sync.Mutex
	status   UpdateStatus
}

// NewUpdateChecker prepares the search for the installed version.
func NewUpdateChecker(installed string, server, scanner ReleaseSource, enabled bool, logger zerolog.Logger) *UpdateChecker {
	return &UpdateChecker{
		server: server, scanner: scanner, enabled: enabled, logger: logger, now: time.Now,
		status: UpdateStatus{
			Enabled: enabled, Installed: installed, State: UpdatePending, ScannerState: UpdatePending,
			Notes: []ReleaseNote{}, ScannerNotes: []ReleaseNote{},
		},
	}
}

// Status returns the result of the last search.
func (c *UpdateChecker) Status() UpdateStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Run blocks until ctx ends and searches shortly after the start and then daily.
func (c *UpdateChecker) Run(ctx context.Context) {
	if !c.enabled {
		c.logger.Info().Msg("daily update search is disabled")
		return
	}
	wait := updateStartDelay
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		status := c.search(ctx)
		wait = updateInterval
		if status.State == UpdateFailed || status.ScannerState == UpdateFailed {
			wait = updateRetryAfter
		}
	}
}

// Check searches now. Repeated requests within a short time get the last result.
func (c *UpdateChecker) Check(ctx context.Context) UpdateStatus {
	status := c.Status()
	if status.CheckedAt != nil && c.now().Sub(*status.CheckedAt) < updateManualPause {
		return status
	}
	return c.search(ctx)
}

func (c *UpdateChecker) search(ctx context.Context) UpdateStatus {
	c.checking.Lock()
	defer c.checking.Unlock()
	ctx, cancel := context.WithTimeout(ctx, updateCheckLimit)
	defer cancel()

	next := c.Status()
	c.searchServer(ctx, &next)
	c.searchScanner(ctx, &next)
	if errors.Is(ctx.Err(), context.Canceled) {
		return c.Status() // shutdown or closed page, not a failed search
	}
	checked := c.now().UTC()
	next.CheckedAt = &checked

	c.mu.Lock()
	defer c.mu.Unlock()
	c.status = next
	return next
}

func (c *UpdateChecker) searchServer(ctx context.Context, status *UpdateStatus) {
	latest, release, state := c.read(ctx, "cratedesk", c.server)
	if state != "" {
		status.State = state
		return // a failed search keeps the version that was already found
	}
	status.Latest, status.Notes = latest.String(), []ReleaseNote{}
	installed, known := parseVersion(status.Installed)
	switch {
	case !known:
		status.State = UpdateUnknown
	case latest.newerThan(installed):
		status.State, status.Notes = UpdateAvailable, releaseNotes(release.Changelog, &installed, latest)
	default:
		status.State = UpdateCurrent
	}
}

// The installed scanner versions are known per device, so only the published one is reported here.
func (c *UpdateChecker) searchScanner(ctx context.Context, status *UpdateStatus) {
	latest, release, state := c.read(ctx, "scanner", c.scanner)
	if state != "" {
		status.ScannerState = state
		return
	}
	status.ScannerLatest, status.ScannerState = latest.String(), UpdateCurrent
	status.ScannerNotes = releaseNotes(release.Changelog, nil, latest)
}

func (c *UpdateChecker) read(ctx context.Context, project string, source ReleaseSource) (version, Release, UpdateState) {
	release, err := source.Latest(ctx)
	if errors.Is(err, ErrNoRelease) {
		return version{}, Release{}, UpdateNone
	}
	latest, valid := parseVersion(release.Version)
	if err == nil && !valid {
		err = errors.New("published version number is unreadable")
	}
	if err != nil {
		c.logger.Warn().Err(err).Str("project", project).Msg("update search failed")
		return version{}, Release{}, UpdateFailed
	}
	return latest, release, ""
}

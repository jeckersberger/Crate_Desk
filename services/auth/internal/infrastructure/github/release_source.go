// Package github reads the version that a public project publishes on its main branch.
package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

const (
	rawHost           = "https://raw.githubusercontent.com"
	maxVersionBytes   = 64
	maxChangelogBytes = 512 * 1024
)

// Source reads VERSION and CHANGELOG.md of one branch or folder without an account.
type Source struct {
	client *http.Client
	base   string
}

// New creates a source for a public project such as "owner/name"; path is the
// branch, optionally followed by a folder such as "main/scanner-app".
func New(repository, path string) *Source {
	return newSource(rawHost, repository, path)
}

func newSource(host, repository, path string) *Source {
	return &Source{
		base: fmt.Sprintf("%s/%s/%s/", host, repository, path),
		client: &http.Client{
			Timeout: 10 * time.Second,
			// The files lie directly at the known address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Latest returns the published version; a missing changelog only leaves the notes empty.
func (s *Source) Latest(ctx context.Context) (application.Release, error) {
	version, err := s.read(ctx, "VERSION", maxVersionBytes)
	if err != nil {
		return application.Release{}, err
	}
	changelog, err := s.read(ctx, "CHANGELOG.md", maxChangelogBytes)
	if err != nil && !errors.Is(err, application.ErrNoRelease) {
		return application.Release{}, err
	}
	return application.Release{Version: version, Changelog: changelog}, nil
}

func (s *Source) read(ctx context.Context, file string, limit int64) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+file, nil)
	if err != nil {
		return "", fmt.Errorf("prepare %s: %w", file, err)
	}
	request.Header.Set("User-Agent", "CrateDesk-Update")
	answer, err := s.client.Do(request)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", file, err)
	}
	defer answer.Body.Close()
	if answer.StatusCode == http.StatusNotFound {
		return "", application.ErrNoRelease
	}
	if answer.StatusCode != http.StatusOK {
		return "", fmt.Errorf("read %s: status %d", file, answer.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(answer.Body, limit+1))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", file, err)
	}
	if int64(len(body)) > limit {
		return "", fmt.Errorf("read %s: larger than %d bytes", file, limit)
	}
	return string(body), nil
}

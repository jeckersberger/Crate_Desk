package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

func TestReadsVersionAndChangelogOfTheBranch(t *testing.T) {
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.Header.Get("Authorization") != "" || r.URL.RawQuery != "" {
			t.Error("request carries more than the file name")
		}
		if strings.HasSuffix(r.URL.Path, "/VERSION") {
			_, _ = w.Write([]byte("2.1.0\n"))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	release, err := newSource(server.URL, "owner/project", "main").Latest(context.Background())
	if err != nil || release.Version != "2.1.0\n" || release.Changelog != "" {
		t.Fatalf("release: %+v, %v", release, err)
	}
	if strings.Join(asked, " ") != "/owner/project/main/VERSION /owner/project/main/CHANGELOG.md" {
		t.Errorf("asked: %v", asked)
	}
}

func TestMissingVersionAndBrokenAnswersDiffer(t *testing.T) {
	for _, test := range []struct {
		name      string
		status    int
		body      string
		noRelease bool
	}{
		{"missing", http.StatusNotFound, "", true},
		{"error", http.StatusInternalServerError, "", false},
		{"limited", http.StatusTooManyRequests, "", false},
		{"redirect", http.StatusFound, "", false},
		{"too large", http.StatusOK, strings.Repeat("1", maxVersionBytes+1), false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(test.status)
			_, _ = w.Write([]byte(test.body))
		}))
		_, err := newSource(server.URL, "owner/project", "main").Latest(context.Background())
		server.Close()
		if err == nil || errors.Is(err, application.ErrNoRelease) != test.noRelease {
			t.Errorf("%s: %v", test.name, err)
		}
	}
}

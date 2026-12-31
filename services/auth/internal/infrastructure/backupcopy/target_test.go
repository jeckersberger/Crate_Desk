package backupcopy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

const backupFile = "cratedesk_auto_20261230_023000123.sql.gz"

// useTarget spielt den Lebenslauf einer Kopie an einem echten Speicherort durch.
func useTarget(t *testing.T, target application.BackupTarget) {
	t.Helper()
	ctx := context.Background()
	if err := target.Check(ctx); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"alt", "neuer Inhalt"} {
		if err := target.Write(ctx, backupFile, int64(len(content)), strings.NewReader(content)); err != nil {
			t.Fatal(err)
		}
	}
	files, err := target.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int64{}
	for _, file := range files {
		seen[file.Name] = file.Size
	}
	if seen[backupFile] != 12 || seen[backupFile+".partial"] != 0 || seen[probeFile] != 0 {
		t.Fatalf("unexpected files %v", seen)
	}
	reader, err := target.Read(ctx, backupFile)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || string(content) != "neuer Inhalt" {
		t.Fatalf("read %q, %v", content, err)
	}
	if err := target.Write(ctx, "cratedesk_20261230_030000000.sql.gz", 99, strings.NewReader("zu kurz")); err == nil {
		t.Fatal("a short transfer must fail")
	}
	if err := target.Delete(ctx, backupFile); err != nil {
		t.Fatal(err)
	}
	if _, err := target.Read(ctx, backupFile); !errors.Is(err, application.CopyMissing) {
		t.Fatalf("deleted copy: %v", err)
	}
}

func TestFolder(t *testing.T) {
	path := t.TempDir()
	target, err := Vault{FolderPath: path}.Open(application.BackupCopySettings{Kind: application.CopyFolder})
	if err != nil {
		t.Fatal(err)
	}
	useTarget(t, target)
	// Ist das NAS nicht eingebunden, bleibt nur ein leerer Ordner ohne Kennzeichen.
	if err := os.Remove(filepath.Join(path, marker)); err != nil {
		t.Fatal(err)
	}
	if err := target.Write(context.Background(), backupFile, 1, strings.NewReader("x")); !errors.Is(err, application.CopyNotMounted) {
		t.Fatalf("unmounted folder: %v", err)
	}
	if _, err := (Vault{}).Open(application.BackupCopySettings{Kind: application.CopyFolder}); !errors.Is(err, application.CopyNotMounted) {
		t.Fatalf("no folder configured: %v", err)
	}
}

// davServer ist ein kleiner WebDAV-Server mit einem Ordner /dav/kopien/.
type davServer struct {
	files map[string][]byte
	made  bool
	limit int
}

func (s *davServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if user, password, _ := r.BasicAuth(); user != "sicherung" || password != "geheim" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	const folder = "/dav/kopien/"
	name := strings.TrimPrefix(r.URL.Path, folder)
	content, exists := s.files[name]
	entry := func(name string, size int) string {
		return fmt.Sprintf(`<d:response><d:href>%s%s</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontentlength>%d</d:getcontentlength></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, folder, name, size)
	}
	switch {
	case r.Method == "MKCOL" && r.URL.Path == folder:
		s.made = true
		w.WriteHeader(http.StatusCreated)
	case !s.made || name != "" && !exists && r.Method != http.MethodPut:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == "PROPFIND":
		body := entry(name, len(content))
		if name == "" {
			body = `<d:response><d:href>` + folder + `</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop></d:propstat></d:response>`
			if r.Header.Get("Depth") == "1" {
				for name, content := range s.files {
					body += entry(name, len(content))
				}
			}
		}
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprintf(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">%s</d:multistatus>`, body)
	case r.Method == http.MethodPut:
		data, _ := io.ReadAll(r.Body)
		if s.limit > 0 && len(data) > s.limit {
			w.WriteHeader(http.StatusInsufficientStorage)
			return
		}
		s.files[name] = data
		w.WriteHeader(http.StatusCreated)
	case r.Method == "MOVE":
		delete(s.files, name)
		s.files[r.Header.Get("Destination")[strings.LastIndex(r.Header.Get("Destination"), "/")+1:]] = content
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodDelete:
		delete(s.files, name)
		w.WriteHeader(http.StatusNoContent)
	default:
		_, _ = w.Write(content)
	}
}

func davSettings(address string) application.BackupCopySettings {
	return application.BackupCopySettings{Kind: application.CopyWebDAV, URL: address, Username: "sicherung", Password: "geheim"}
}

func TestWebDAV(t *testing.T) {
	server := httptest.NewServer(&davServer{files: map[string][]byte{}})
	defer server.Close()
	target, err := newWebDAV(davSettings(server.URL + "/dav/kopien"))
	if err != nil {
		t.Fatal(err)
	}
	useTarget(t, target)
}

func TestWebDAVNamesTheReason(t *testing.T) {
	dav := &davServer{files: map[string][]byte{}, made: true, limit: 100}
	server := httptest.NewServer(dav)
	defer server.Close()
	moved := httptest.NewServer(http.RedirectHandler(server.URL+"/dav/kopien/", http.StatusMovedPermanently))
	defer moved.Close()
	website := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") }))
	defer website.Close()
	closed := httptest.NewServer(dav)
	closed.Close()
	wrong := davSettings(server.URL + "/dav/kopien/")
	wrong.Password = "falsch"
	for name, test := range map[string]struct {
		settings application.BackupCopySettings
		want     application.CopyError
	}{
		"wrong password": {wrong, application.CopyLogin},
		"redirect":       {davSettings(moved.URL), application.CopyRedirected},
		"website":        {davSettings(website.URL), application.CopyRejected},
		"offline":        {davSettings(closed.URL), application.CopyUnreachable},
		"metadata":       {davSettings("http://169.254.169.254/"), application.CopyBadAddress},
	} {
		target, err := newWebDAV(test.settings)
		if err == nil {
			err = target.Check(context.Background())
		}
		if !errors.Is(err, test.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, address := range []string{"", "nas", "ftp://nas/", "https://name:kennwort@nas/", "https://nas/?a=1"} {
		if _, err := newWebDAV(davSettings(address)); !errors.Is(err, application.CopyBadAddress) {
			t.Errorf("%q: %v", address, err)
		}
	}
	target, _ := newWebDAV(davSettings(server.URL + "/dav/kopien/"))
	if err := target.Write(context.Background(), backupFile, 200, bytes.NewReader(make([]byte, 200))); !errors.Is(err, application.CopyFull) {
		t.Errorf("full storage: %v", err)
	}
}

func TestWebDAVTrustsOnlyTheChosenCertificate(t *testing.T) {
	server := httptest.NewTLSServer(&davServer{files: map[string][]byte{}, made: true})
	defer server.Close()
	settings := davSettings(server.URL + "/dav/kopien/")
	check := func() error {
		target, err := newWebDAV(settings)
		if err != nil {
			return err
		}
		return target.Check(context.Background())
	}
	var certificate application.CopyCertificateError
	if err := check(); !errors.As(err, &certificate) || certificate.Fingerprint != fingerprint(server.Certificate()) {
		t.Fatalf("unknown certificate: %v", err)
	}
	settings.Fingerprint = strings.Repeat("0", 64)
	if err := check(); !errors.As(err, &certificate) {
		t.Fatalf("other certificate: %v", err)
	}
	settings.Fingerprint = certificate.Fingerprint
	if err := check(); err != nil {
		t.Fatal(err)
	}
}

// Läuft nur gegen einen echten Server, zum Beispiel Apache mit mod_dav.
func TestRealWebDAVServer(t *testing.T) {
	address := os.Getenv("TEST_WEBDAV_URL")
	if address == "" {
		t.Skip("TEST_WEBDAV_URL required")
	}
	settings := davSettings(address)
	target, err := newWebDAV(settings)
	if err != nil {
		t.Fatal(err)
	}
	var certificate application.CopyCertificateError
	if errors.As(target.Check(context.Background()), &certificate) {
		settings.Fingerprint = certificate.Fingerprint
		target, _ = newWebDAV(settings)
	}
	useTarget(t, target)
}

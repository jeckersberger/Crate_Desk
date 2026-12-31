package backupcopy

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

const (
	maxListing = 16 << 20
	probeFile  = ".cratedesk-test"
)

// webDAV spricht mit Nextcloud, NAS-Geräten und Online-Speichern.
type webDAV struct {
	base     *url.URL
	username string
	password string
	client   *http.Client
}

func newWebDAV(settings application.BackupCopySettings) (*webDAV, error) {
	base, err := url.Parse(settings.URL)
	if err != nil || base.Scheme != "https" && base.Scheme != "http" || base.Hostname() == "" ||
		base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, application.CopyBadAddress
	}
	if !strings.HasSuffix(base.Path, "/") {
		base = base.JoinPath("/")
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second, Control: refuseLinkLocal}
	return &webDAV{base: base, username: settings.Username, password: settings.Password, client: &http.Client{
		Transport: &http.Transport{
			DialContext: dialer.DialContext, TLSClientConfig: tlsConfig(settings.Fingerprint), TLSHandshakeTimeout: 15 * time.Second,
			// Nach einer großen Datei prüft und verschiebt der Server sie, bevor er antwortet.
			ResponseHeaderTimeout: 10 * time.Minute, DisableKeepAlives: true,
		},
		// Das Kennwort soll nie an eine andere Adresse weitergehen.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// refuseLinkLocal sperrt Adressen, unter denen Rechenzentren interne Zugangsdaten anbieten.
func refuseLinkLocal(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if ip := net.ParseIP(host); err != nil || ip == nil || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return application.CopyBadAddress
	}
	return nil
}

func fingerprint(certificate *x509.Certificate) string {
	sum := sha256.Sum256(certificate.Raw)
	return hex.EncodeToString(sum[:])
}

// tlsConfig prüft wie üblich, außer der Administrator vertraut genau einem Zertifikat.
func tlsConfig(trusted string) *tls.Config {
	if trusted == "" {
		return &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, VerifyConnection: func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 || fingerprint(state.PeerCertificates[0]) != trusted {
			return application.CopyCertificateCode
		}
		return nil
	}}
}

func (d *webDAV) address(name string) string {
	if name == "" {
		return d.base.String()
	}
	return d.base.JoinPath(name).String()
}

func (d *webDAV) do(ctx context.Context, method, address string, size int64, body io.Reader, header map[string]string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, application.CopyBadAddress
	}
	if body != nil {
		request.ContentLength = size
	}
	for key, value := range header {
		request.Header.Set(key, value)
	}
	if d.username != "" || d.password != "" {
		request.SetBasicAuth(d.username, d.password)
	}
	response, err := d.client.Do(request)
	if err != nil {
		return nil, d.connectionError(ctx, err)
	}
	return response, nil
}

// connectionError nennt bei einem unbekannten Zertifikat dessen Fingerabdruck.
func (d *webDAV) connectionError(ctx context.Context, err error) error {
	var known application.CopyError
	var authority x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &known) && known != application.CopyCertificateCode:
		return errors.Join(known, err)
	case known == application.CopyCertificateCode, errors.As(err, &authority), errors.As(err, &host), errors.As(err, &invalid):
		if found := d.certificate(ctx); found != "" {
			return application.CopyCertificateError{Fingerprint: found}
		}
		return errors.Join(application.CopyCertificateCode, err)
	}
	return errors.Join(application.CopyUnreachable, err)
}

func (d *webDAV) certificate(ctx context.Context) string {
	port := d.base.Port()
	if port == "" {
		port = "443"
	}
	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 10 * time.Second, Control: refuseLinkLocal},
		// Es wird nur das Zertifikat gelesen und nichts gesendet.
		Config: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}}
	connection, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(d.base.Hostname(), port))
	if err != nil {
		return ""
	}
	defer connection.Close()
	certificates := connection.(*tls.Conn).ConnectionState().PeerCertificates
	if len(certificates) == 0 {
		return ""
	}
	return fingerprint(certificates[0])
}

func statusError(status int) error {
	switch {
	case status >= 200 && status < 300:
		return nil
	case status >= 300 && status < 400:
		return application.CopyRedirected
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return application.CopyLogin
	case status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusGone:
		return application.CopyMissing
	case status == http.StatusInsufficientStorage:
		return application.CopyFull
	}
	return errors.Join(application.CopyRejected, fmt.Errorf("unexpected status %d", status))
}

// call sendet eine Anfrage, deren Antwort nur aus dem Status besteht.
func (d *webDAV) call(ctx context.Context, method, address string, size int64, body io.Reader, header map[string]string) error {
	response, err := d.do(ctx, method, address, size, body, header)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	return statusError(response.StatusCode)
}

type multistatus struct {
	Responses []struct {
		Href  string `xml:"DAV: href"`
		Stats []struct {
			Status string `xml:"DAV: status"`
			Prop   struct {
				Length     string    `xml:"DAV: getcontentlength"`
				Collection *struct{} `xml:"DAV: resourcetype>collection"`
			} `xml:"DAV: prop"`
		} `xml:"DAV: propstat"`
	} `xml:"DAV: response"`
}

const propfind = `<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:"><prop><resourcetype/><getcontentlength/></prop></propfind>`

func (d *webDAV) find(ctx context.Context, address, depth string) ([]application.BackupTargetFile, error) {
	response, err := d.do(ctx, "PROPFIND", address, int64(len(propfind)), strings.NewReader(propfind),
		map[string]string{"Depth": depth, "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if err := statusError(response.StatusCode); err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusMultiStatus {
		return nil, application.CopyRejected
	}
	var found multistatus
	if err := xml.NewDecoder(io.LimitReader(response.Body, maxListing)).Decode(&found); err != nil {
		return nil, errors.Join(application.CopyRejected, err)
	}
	files := []application.BackupTargetFile{}
	for _, item := range found.Responses {
		link, err := url.Parse(item.Href)
		if err != nil {
			continue
		}
		for _, stat := range item.Stats {
			if stat.Prop.Collection != nil || stat.Prop.Length == "" {
				continue
			}
			if size, err := strconv.ParseInt(stat.Prop.Length, 10, 64); err == nil {
				files = append(files, application.BackupTargetFile{Name: path.Base(link.Path), Size: size})
			}
		}
	}
	return files, nil
}

func (d *webDAV) List(ctx context.Context) ([]application.BackupTargetFile, error) {
	return d.find(ctx, d.address(""), "1")
}

// Check probiert alles, was eine Sicherung später braucht. Fehlt nur der letzte Ordner, wird er angelegt.
func (d *webDAV) Check(ctx context.Context) error {
	_, err := d.find(ctx, d.address(""), "0")
	if errors.Is(err, application.CopyMissing) {
		if err := d.call(ctx, "MKCOL", d.address(""), 0, nil, nil); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	content := make([]byte, 32)
	if _, err := rand.Read(content); err != nil {
		return err
	}
	if err := d.Write(ctx, probeFile, int64(len(content)), bytes.NewReader(content)); err != nil {
		return err
	}
	reader, err := d.Read(ctx, probeFile)
	if err != nil {
		return err
	}
	stored, err := io.ReadAll(io.LimitReader(reader, 1024))
	_ = reader.Close()
	if err != nil || !bytes.Equal(stored, content) {
		return application.CopyIncomplete
	}
	return d.Delete(ctx, probeFile)
}

// Write lädt unter einem Zwischennamen hoch, damit eine abgebrochene Übertragung nie wie
// eine fertige Sicherung aussieht.
func (d *webDAV) Write(ctx context.Context, name string, size int64, content io.Reader) error {
	partial := d.address(name + ".partial")
	if err := d.call(ctx, http.MethodPut, partial, size, io.NopCloser(content), map[string]string{"Content-Type": "application/octet-stream"}); err != nil {
		return err
	}
	files, err := d.find(ctx, partial, "0")
	if err != nil {
		return err
	}
	if len(files) != 1 || files[0].Size != size {
		_ = d.call(ctx, http.MethodDelete, partial, 0, nil, nil)
		return application.CopyIncomplete
	}
	return d.call(ctx, "MOVE", partial, 0, nil, map[string]string{"Destination": d.address(name), "Overwrite": "T"})
}

func (d *webDAV) Read(ctx context.Context, name string) (io.ReadCloser, error) {
	response, err := d.do(ctx, http.MethodGet, d.address(name), 0, nil, nil)
	if err != nil {
		return nil, err
	}
	if err := statusError(response.StatusCode); err != nil {
		_ = response.Body.Close()
		return nil, err
	}
	return response.Body, nil
}

func (d *webDAV) Delete(ctx context.Context, name string) error {
	return d.call(ctx, http.MethodDelete, d.address(name), 0, nil, nil)
}

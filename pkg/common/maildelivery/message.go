package maildelivery

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"slices"
	"strings"
	"time"
	"unicode"
)

func cleanHeader(v string) bool {
	return !strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) })
}
func ValidAddress(v string) bool {
	a, err := mail.ParseAddress(v)
	return err == nil && a.Address == v && cleanHeader(v) && len(v) <= 254
}
func ValidateConfig(c Config) error {
	if c.Host == "" || len(c.Host) > 253 || strings.ContainsAny(c.Host, " /\\\t\r\n:") || !cleanHeader(c.Host) || c.Port < 1 || c.Port > 65535 {
		return errors.New("invalid SMTP host or port")
	}
	if c.TLSMode != "starttls" && c.TLSMode != "implicit" {
		return errors.New("TLS mode must be starttls or implicit")
	}
	if !ValidAddress(c.SenderEmail) || (c.BCCEmail != "" && !ValidAddress(c.BCCEmail)) || !cleanHeader(c.SenderName) || len(c.SenderName) > 200 {
		return errors.New("invalid sender or BCC address")
	}
	if !cleanHeader(c.Username) || len(c.Username) > 320 || len(c.Password) > 4096 {
		return errors.New("invalid SMTP credentials")
	}
	return nil
}

func BuildMessage(c Config, m Message) ([]byte, []string, error) {
	if err := ValidateConfig(c); err != nil {
		return nil, nil, err
	}
	if !ValidAddress(m.To) || m.Subject == "" || len(m.Subject) > 998 || !cleanHeader(m.Subject) || len(m.MessageID) > 200 || !cleanHeader(m.MessageID) || strings.ContainsAny(m.MessageID, "<>") {
		return nil, nil, errors.New("invalid message headers")
	}
	to, err := recipientList(append([]string{m.To}, m.AdditionalTo...))
	if err != nil {
		return nil, nil, err
	}
	cc, err := recipientList(m.Cc)
	if err != nil {
		return nil, nil, err
	}
	references, err := threadHeaders(m)
	if err != nil {
		return nil, nil, err
	}
	if len(m.HTMLBody)+len(m.TextBody) > 2<<20 || len(m.Attachments) > 10 {
		return nil, nil, errors.New("message exceeds limits")
	}
	var body bytes.Buffer
	mixed := multipart.NewWriter(&body)
	for _, part := range []struct{ kind, body string }{{"text/plain", m.TextBody}, {"text/html", m.HTMLBody}} {
		if part.body == "" {
			continue
		}
		h := textproto.MIMEHeader{}
		h.Set("Content-Type", part.kind+"; charset=utf-8")
		h.Set("Content-Transfer-Encoding", "base64")
		w, err := mixed.CreatePart(h)
		if err != nil {
			return nil, nil, err
		}
		_, _ = w.Write(wrapBase64([]byte(part.body)))
	}
	total := 0
	for _, a := range m.Attachments {
		total += len(a.Data)
		if a.Filename == "" || len(a.Filename) > 200 || !cleanHeader(a.Filename) || strings.ContainsAny(a.Filename, "/\\") || a.Filename == "." || a.Filename == ".." || total > 10<<20 {
			return nil, nil, errors.New("invalid attachment")
		}
		media, _, err := mime.ParseMediaType(a.MIMEType)
		if err != nil || !strings.Contains(media, "/") {
			return nil, nil, errors.New("invalid attachment MIME type")
		}
		h := textproto.MIMEHeader{}
		h.Set("Content-Type", media)
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.Filename}))
		h.Set("Content-Transfer-Encoding", "base64")
		w, err := mixed.CreatePart(h)
		if err != nil {
			return nil, nil, err
		}
		_, _ = w.Write(wrapBase64(a.Data))
	}
	if err := mixed.Close(); err != nil {
		return nil, nil, err
	}
	var result bytes.Buffer
	fmt.Fprintf(&result, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&result, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%q\r\n", (&mail.Address{Name: c.SenderName, Address: c.SenderEmail}).String(), strings.Join(to, ", "), mime.QEncoding.Encode("utf-8", m.Subject), mixed.Boundary())
	if m.MessageID != "" {
		fmt.Fprintf(&result, "Message-ID: <%s>\r\n", m.MessageID)
	}
	if len(cc) > 0 {
		fmt.Fprintf(&result, "Cc: %s\r\n", strings.Join(cc, ", "))
	}
	result.WriteString(references)
	result.WriteString("\r\n")
	result.Write(body.Bytes())
	recipients := append([]string{}, to...)
	for _, extra := range append(append([]string{}, cc...), c.BCCEmail) {
		if extra != "" && !slices.Contains(recipients, extra) {
			recipients = append(recipients, extra)
		}
	}
	return result.Bytes(), recipients, nil
}

const maxRecipients = 50

func recipientList(addresses []string) ([]string, error) {
	if len(addresses) > maxRecipients {
		return nil, errors.New("too many recipients")
	}
	for _, address := range addresses {
		if !ValidAddress(address) {
			return nil, errors.New("invalid recipient")
		}
	}
	return addresses, nil
}

func validMessageID(id string) bool {
	return id != "" && len(id) <= 900 && cleanHeader(id) && !strings.ContainsAny(id, "<> \t")
}

// threadHeaders builds folded In-Reply-To and References headers.
func threadHeaders(m Message) (string, error) {
	var b strings.Builder
	if m.InReplyTo != "" {
		if !validMessageID(m.InReplyTo) {
			return "", errors.New("invalid reply reference")
		}
		fmt.Fprintf(&b, "In-Reply-To: <%s>\r\n", m.InReplyTo)
	}
	if len(m.References) == 0 {
		return b.String(), nil
	}
	if len(m.References) > 50 {
		return "", errors.New("too many references")
	}
	ids := make([]string, 0, len(m.References))
	for _, id := range m.References {
		if !validMessageID(id) {
			return "", errors.New("invalid reference")
		}
		ids = append(ids, "<"+id+">")
	}
	b.WriteString("References: " + strings.Join(ids, "\r\n ") + "\r\n")
	return b.String(), nil
}
func wrapBase64(data []byte) []byte {
	s := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	for len(s) > 76 {
		b.WriteString(s[:76])
		b.WriteString("\r\n")
		s = s[76:]
	}
	b.WriteString(s)
	b.WriteString("\r\n")
	return []byte(b.String())
}

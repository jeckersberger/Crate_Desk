package imapinbox

import (
	"bytes"
	"crypto/sha256"
	"html"
	"io"
	"mime"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // Decodes all common charsets.
	"github.com/emersion/go-message/mail"

	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

const (
	maxParts       = 100
	maxTextBytes   = 4 << 20
	maxHeaderRunes = 2000
)

// parseMessage never fails: unreadable parts are skipped so that one broken
// message cannot block the import of all following ones.
func parseMessage(raw []byte, internalDate time.Time) (result *domain.MailMessage) {
	hash := sha256.Sum256(raw)
	base := func() *domain.MailMessage {
		received := internalDate
		if received.IsZero() {
			received = time.Now()
		}
		return &domain.MailMessage{Direction: "inbound", Status: domain.MailReceived, ContentHash: hash[:], ReceivedAt: &received, To: []string{}, Cc: []string{}, References: []string{}}
	}
	defer func() {
		if recover() != nil {
			result = base()
			result.BodyText = "Der Inhalt dieser Nachricht konnte nicht gelesen werden."
			result.Preview = result.BodyText
		}
	}()
	result = base()
	reader, err := mail.CreateReader(bytes.NewReader(raw))
	if reader == nil || err != nil && !message.IsUnknownCharset(err) {
		result.BodyText = cleanText(string(raw[:min(len(raw), maxTextBytes)]))
		result.Preview = domain.MailPreview(result.BodyText)
		return result
	}
	parseHeader(&reader.Header, result, internalDate)
	for parts := 0; parts < maxParts; parts++ {
		part, partErr := reader.NextPart()
		if partErr != nil && !message.IsUnknownCharset(partErr) || part == nil {
			break
		}
		addPart(result, part)
	}
	text := result.BodyText
	if strings.TrimSpace(text) == "" {
		text = htmlToText(result.BodyHTML)
	}
	result.Preview = domain.MailPreview(text)
	return result
}

func parseHeader(header *mail.Header, m *domain.MailMessage, internalDate time.Time) {
	subject, err := header.Subject()
	if err != nil {
		subject = header.Get("Subject")
	}
	m.Subject = cleanLine(subject)
	if from := addresses(header, "From"); len(from) > 0 {
		m.FromAddress, m.FromName = cleanLine(from[0].Address), cleanLine(from[0].Name)
	} else {
		m.FromName = cleanLine(header.Get("From"))
	}
	if replyTo := addresses(header, "Reply-To"); len(replyTo) > 0 {
		m.ReplyTo = cleanLine(replyTo[0].Address)
	}
	for _, a := range addresses(header, "To") {
		m.To = append(m.To, cleanLine(a.Address))
	}
	for _, a := range addresses(header, "Cc") {
		m.Cc = append(m.Cc, cleanLine(a.Address))
	}
	if ids := messageIDs(header.Get("Message-Id")); len(ids) > 0 {
		m.MessageID = ids[0]
	}
	if ids := messageIDs(header.Get("In-Reply-To")); len(ids) > 0 {
		m.InReplyTo = ids[0]
	}
	m.References = messageIDs(header.Get("References"))
	if internalDate.IsZero() {
		if date, dateErr := header.Date(); dateErr == nil && !date.IsZero() {
			m.ReceivedAt = &date
		}
	}
}

func addresses(header *mail.Header, key string) []*mail.Address {
	list, err := header.AddressList(key)
	if err != nil {
		return nil
	}
	return list[:min(len(list), 200)]
}

var idPattern = regexp.MustCompile(`<([^<>\s]{1,900})>`)

func messageIDs(value string) []string {
	ids := []string{}
	for _, match := range idPattern.FindAllStringSubmatch(value, 50) {
		if id := match[1]; id == cleanLine(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func addPart(m *domain.MailMessage, part *mail.Part) {
	contentType, params, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
	if err != nil || contentType == "" {
		contentType = "text/plain"
	}
	_, isAttachment := part.Header.(*mail.AttachmentHeader)
	name := filename(part, params)
	if !isAttachment && name == "" && (contentType == "text/plain" || contentType == "text/html") {
		body, _ := io.ReadAll(io.LimitReader(part.Body, maxTextBytes))
		if contentType == "text/html" {
			m.BodyHTML += cleanText(string(body))
		} else {
			m.BodyText = strings.TrimPrefix(m.BodyText+"\n"+cleanText(string(body)), "\n")
		}
		return
	}
	data, _ := io.ReadAll(part.Body)
	if len(data) == 0 {
		return
	}
	if name == "" {
		name = "anhang"
		if extensions, _ := mime.ExtensionsByType(contentType); len(extensions) > 0 {
			name += extensions[0]
		}
	}
	m.Attachments = append(m.Attachments, domain.MailAttachment{Filename: name, MIMEType: contentType, Size: int64(len(data)), Data: data})
}

// filename returns a plain file name without any path components.
func filename(part *mail.Part, params map[string]string) string {
	name := params["name"]
	if header, ok := part.Header.(*mail.AttachmentHeader); ok {
		if fromHeader, err := header.Filename(); err == nil && fromHeader != "" {
			name = fromHeader
		}
	} else if _, disposition, err := mime.ParseMediaType(part.Header.Get("Content-Disposition")); err == nil && disposition["filename"] != "" {
		name = disposition["filename"]
	}
	if decoded, err := new(mime.WordDecoder).DecodeHeader(name); err == nil {
		name = decoded
	}
	name = path.Base(strings.ReplaceAll(cleanLine(name), `\`, "/"))
	if name == "." || name == ".." || name == "/" {
		return ""
	}
	if len([]rune(name)) > 180 {
		name = string([]rune(name)[:180])
	}
	return name
}

// cleanText makes text storable in PostgreSQL (valid UTF-8 without NUL).
func cleanText(value string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(strings.ReplaceAll(value, "\r\n", "\n"), "\uFFFD"), "\x00", "")
}

func cleanLine(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, cleanText(value))
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > maxHeaderRunes {
		value = string([]rune(value)[:maxHeaderRunes])
	}
	return value
}

var (
	hiddenHTML = regexp.MustCompile(`(?is)<(head|style|script|title)\b.*?</(head|style|script|title)\s*>|<!--.*?-->`)
	htmlTag    = regexp.MustCompile(`(?s)<[^>]*>`)
)

func htmlToText(value string) string {
	return html.UnescapeString(htmlTag.ReplaceAllString(hiddenHTML.ReplaceAllString(value, " "), " "))
}

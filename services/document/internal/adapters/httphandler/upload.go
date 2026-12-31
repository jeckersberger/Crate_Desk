package httphandler

import (
	stderrors "errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/document/internal/application"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

const (
	defaultBodyLimit = 1 << 20
	// uploadBodyLimit leaves room for the multipart envelope around the file.
	uploadBodyLimit   = domain.MaxAttachmentSize + 64<<10
	photoBodyLimit    = domain.MaxPhotoSize + 64<<10
	maxFieldBytes     = 500
	slowTransferLimit = 3 * time.Minute
)

// limitBody allows large bodies only on the two upload routes.
func limitBody(next http.Handler) http.Handler {
	regular := middleware.MaxBodySize(defaultBodyLimit)(next)
	upload := middleware.MaxBodySize(uploadBodyLimit)(next)
	photo := middleware.MaxBodySize(photoBodyLimit)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSuffix(r.URL.Path, "/")
		switch {
		case r.Method == http.MethodPost && path == "/api/v1/attachments":
			upload.ServeHTTP(w, r)
		case r.Method == http.MethodPost && path == "/api/v1/photos":
			photo.ServeHTTP(w, r)
		default:
			regular.ServeHTTP(w, r)
		}
	})
}

// allowSlowTransfer replaces the short server-wide deadlines for one file
// transfer. Writers without deadline support (tests) keep their behaviour.
func allowSlowTransfer(w http.ResponseWriter) {
	deadline := time.Now().Add(slowTransferLimit)
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
}

// readUpload streams the multipart parts without temporary files. Files above
// limit are answered with tooLarge.
func readUpload(r *http.Request, limit int64, tooLarge error) (application.CreateAttachmentRequest, error) {
	var req application.CreateAttachmentRequest
	reader, err := r.MultipartReader()
	if err != nil {
		return req, errors.Wrap(errors.ErrBadRequest, "Die Datei muss als multipart/form-data gesendet werden")
	}
	hasFile := false
	for {
		part, err := reader.NextPart()
		if stderrors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return req, uploadReadError(err, tooLarge)
		}
		switch part.FormName() {
		case "reference_id":
			value, err := readField(part, tooLarge)
			if err != nil {
				return req, err
			}
			if req.ReferenceID, err = parseUUID(value); err != nil {
				return req, err
			}
		case "reference_type":
			if req.ReferenceType, err = readField(part, tooLarge); err != nil {
				return req, err
			}
		case "label":
			if req.Label, err = readField(part, tooLarge); err != nil {
				return req, err
			}
		case "file":
			if hasFile {
				return req, errors.Wrap(errors.ErrBadRequest, "Pro Anfrage ist genau eine Datei erlaubt")
			}
			hasFile = true
			req.FileName = part.FileName()
			if req.Content, err = io.ReadAll(io.LimitReader(part, limit+1)); err != nil {
				return req, uploadReadError(err, tooLarge)
			}
			if int64(len(req.Content)) > limit {
				return req, tooLarge
			}
		}
		_ = part.Close()
	}
	if !hasFile {
		return req, errors.Wrap(errors.ErrBadRequest, "Es wurde keine Datei gesendet")
	}
	return req, nil
}

func readField(part *multipart.Part, tooLarge error) (string, error) {
	value, err := io.ReadAll(io.LimitReader(part, maxFieldBytes+1))
	if err != nil {
		return "", uploadReadError(err, tooLarge)
	}
	if len(value) > maxFieldBytes {
		return "", errors.Wrap(errors.ErrBadRequest, "Formularfeld ist zu lang")
	}
	return strings.TrimSpace(string(value)), nil
}

func uploadReadError(err, tooLarge error) error {
	var limit *http.MaxBytesError
	if stderrors.As(err, &limit) {
		return tooLarge
	}
	return errors.Wrap(errors.ErrBadRequest, "Die Datei konnte nicht vollständig gelesen werden")
}

// attachmentDisposition always forces a download and carries the original name
// (RFC 6266) plus an ASCII fallback.
func attachmentDisposition(name string) string {
	fallback := strings.Trim(unsafeDownloadName.ReplaceAllString(name, "-"), "-")
	if fallback == "" {
		fallback = "anhang"
	}
	value := mime.FormatMediaType("attachment", map[string]string{"filename": fallback})
	return value + "; filename*=UTF-8''" + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
}

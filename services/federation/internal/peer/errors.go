package peer

import (
	stderrors "errors"
	"net/http"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Meldungen für die Person am Bildschirm; sie tragen ihren HTTP-Status selbst.
var (
	ErrNoEncryptionKey = errors.New("FEDERATION_KEY_MISSING", "Auf diesem Server fehlt der Schlüssel für Verbindungen (FEDERATION_ENCRYPTION_KEY). Er wird beim nächsten Update automatisch angelegt; bis dahin sind keine Verbindungen möglich.", http.StatusServiceUnavailable)
	ErrIdentityLocked  = errors.New("FEDERATION_IDENTITY_LOCKED", "Der gespeicherte Schlüssel dieser Firma lässt sich nicht öffnen, weil FEDERATION_ENCRYPTION_KEY geändert wurde. Bitte den alten Wert wieder eintragen oder die Verbindungen neu einrichten.", http.StatusServiceUnavailable)
	ErrIdentityUsable  = errors.Wrap(errors.ErrConflict, "Der Schlüssel dieser Firma ist in Ordnung. Ein Neuanfang ist nicht nötig.")
	ErrNameRequired    = errors.Wrap(errors.ErrBadRequest, "Bitte zuerst den eigenen Firmennamen eintragen. Der Partner sieht ihn beim Verbinden.")
	ErrInvalidAddress  = errors.Wrap(errors.ErrBadRequest, "Die Adresse muss wie https://lager.example.de aussehen und von außen erreichbar sein.")
	ErrNoAddress       = errors.Wrap(errors.ErrConflict, "Dieses CrateDesk ist nicht von außen erreichbar und kann deshalb nicht einladen. Bitte lassen Sie sich von der anderen Firma einladen und fügen Sie deren Code hier ein.")

	ErrInvalidCode     = errors.Wrap(errors.ErrBadRequest, "Dieser Einladungscode ist unvollständig oder falsch. Bitte den ganzen Code noch einmal kopieren.")
	ErrCodeVersion     = errors.Wrap(errors.ErrBadRequest, "Dieser Einladungscode stammt aus einer anderen CrateDesk-Version. Bitte beide Seiten auf den neuesten Stand bringen.")
	ErrOwnCode         = errors.Wrap(errors.ErrBadRequest, "Das ist Ihr eigener Einladungscode. Bitte geben Sie ihn der anderen Firma.")
	ErrTooManyInvites  = errors.Wrap(errors.ErrConflict, "Es sind schon viele Einladungen offen. Bitte zuerst nicht mehr benötigte zurückziehen.")
	ErrInviteNotFound  = errors.Wrap(errors.ErrNotFound, "Diese Einladung ist nicht mehr offen.")
	ErrPartnerNotFound = errors.Wrap(errors.ErrNotFound, "Partnerfirma nicht gefunden.")
	ErrPartnerPaused   = errors.Wrap(errors.ErrConflict, "Diese Partnerfirma ist inaktiv oder gesperrt. Bitte zuerst aktivieren.")
	ErrPartnerTaken    = errors.Wrap(errors.ErrConflict, "Diese Partnerfirma ist schon mit einem anderen CrateDesk verbunden. Bitte zuerst dort trennen.")
	ErrOtherRecord     = errors.Wrap(errors.ErrConflict, "Dieses CrateDesk ist schon mit einer anderen Partnerfirma in Ihrer Liste verbunden.")
	ErrOtherKey        = errors.Wrap(errors.ErrConflict, "Mit dieser Firma besteht noch eine Verbindung mit einem anderen Schlüssel. Bitte die alte Verbindung zuerst auf beiden Seiten trennen.")
	ErrNotConnected    = errors.New("PARTNER_NOT_CONNECTED", "Mit dieser Partnerfirma besteht keine Verbindung.", http.StatusConflict)

	// ErrUnreachable is what Call returns when no answer arrives in time.
	ErrUnreachable = errors.New("PARTNER_UNREACHABLE", "Der Partner ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)

	errRejected = errors.New("PEER_REJECTED", "Die Anfrage wurde nicht angenommen.", http.StatusUnauthorized)
	errTooMany  = errors.New("RATE_LIMITED", "Zu viele Anfragen. Bitte später erneut versuchen.", http.StatusTooManyRequests)
	errOffline  = errors.New("PEER_UNAVAILABLE", "Verbindungen sind auf diesem Server nicht eingerichtet.", http.StatusServiceUnavailable)
	errVersion  = errors.New("PEER_VERSION", "Diese Version des Verbindungsprotokolls wird nicht unterstützt.", http.StatusUpgradeRequired)
)

// refusal is a handler's final "no" together with a text for the partner.
type refusal struct{ text string }

func (r *refusal) Error() string { return "refused: " + r.text }

// Reject lets a handler refuse a message or question for good. The partner sees
// the text and the message is not repeated. Every other error is temporary: the
// partner only learns that something went wrong and tries again later.
func Reject(text string) error { return &refusal{text: cleanText(text, 500)} }

// linkError describes why talking to a partner failed, in words for the user.
type linkError struct {
	text string
	// reached: the partner answered, so it is not offline.
	reached bool
	gone    bool // the partner ended the connection
	cause   error
}

func (e *linkError) Error() string { return e.text }
func (e *linkError) Unwrap() error { return e.cause }

func asLinkError(err error) *linkError {
	var known *linkError
	if stderrors.As(err, &known) {
		return known
	}
	return &linkError{text: "Der Partner antwortet nicht.", cause: err}
}

// userError turns a failed contact into an answer for the screen.
func userError(err error) error {
	var app *errors.AppError
	if stderrors.As(err, &app) {
		return app
	}
	var link *linkError
	if stderrors.As(err, &link) {
		return errors.Wrap(ErrUnreachable, link.text)
	}
	return err // an own technical problem
}

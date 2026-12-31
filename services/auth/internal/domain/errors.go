package domain

import (
	"net/http"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Domain-specific errors for the auth service.
var (
	ErrInvalidCredentials = apperrors.New("INVALID_CREDENTIALS", "E-Mail oder Passwort falsch", http.StatusUnauthorized)
	ErrAccountLocked      = apperrors.New("ACCOUNT_LOCKED", "Konto gesperrt wegen zu vieler Fehlversuche", http.StatusForbidden)
	ErrAccountDisabled    = apperrors.New("ACCOUNT_DISABLED", "Konto ist deaktiviert", http.StatusForbidden)
	ErrInvalidToken       = apperrors.New("INVALID_TOKEN", "Token ungültig oder abgelaufen", http.StatusUnauthorized)
	ErrEmailTaken         = apperrors.New("EMAIL_TAKEN", "E-Mail-Adresse bereits vergeben", http.StatusConflict)
	ErrSlugTaken          = apperrors.New("SLUG_TAKEN", "Slug bereits vergeben", http.StatusConflict)
	ErrSetupComplete      = apperrors.New("SETUP_COMPLETE", "Setup wurde bereits abgeschlossen", http.StatusConflict)
	ErrInvalidSetupToken  = apperrors.New("INVALID_SETUP_TOKEN", "Setup-Token ungültig", http.StatusForbidden)
	ErrWeakPassword       = apperrors.New("WEAK_PASSWORD", "Passwort muss mind. 8 Zeichen lang sein", http.StatusBadRequest)
	ErrInvitationExpired  = apperrors.New("INVITATION_EXPIRED", "Einladung abgelaufen", http.StatusGone)
	ErrSessionExpired     = apperrors.New("SESSION_EXPIRED", "Sitzung abgelaufen", http.StatusUnauthorized)
	ErrInsufficientRole   = apperrors.New("INSUFFICIENT_ROLE", "Keine Berechtigung für diese Aktion", http.StatusForbidden)
	ErrUserNotFound       = apperrors.New("USER_NOT_FOUND", "Benutzer nicht gefunden", http.StatusNotFound)
	ErrTenantNotFound     = apperrors.New("TENANT_NOT_FOUND", "Mandant nicht gefunden", http.StatusNotFound)
	ErrInvalidEmail       = apperrors.New("INVALID_EMAIL", "Ungültige E-Mail-Adresse", http.StatusBadRequest)
	ErrInvalidLanguage    = apperrors.New("INVALID_LANGUAGE", "Diese Sprache ist unbekannt.", http.StatusBadRequest)
	ErrInvalidRole        = apperrors.New("INVALID_ROLE", "Rolle muss admin, manager, user oder viewer sein", http.StatusBadRequest)
	ErrSelfDeactivation   = apperrors.New("SELF_DEACTIVATION", "Das eigene Konto kann nicht gesperrt werden", http.StatusBadRequest)
	ErrLastAdmin          = apperrors.New("LAST_ADMIN", "Der letzte aktive Administrator kann nicht gesperrt oder herabgestuft werden", http.StatusConflict)
	ErrOldPasswordWrong   = apperrors.New("OLD_PASSWORD_WRONG", "Das aktuelle Passwort ist falsch", http.StatusBadRequest)
	ErrPasswordNeeded     = apperrors.New("PASSWORD_REQUIRED", "Zum Ändern der E-Mail-Adresse bitte das aktuelle Passwort richtig eingeben", http.StatusBadRequest)
	ErrSessionNotFound    = apperrors.New("SESSION_NOT_FOUND", "Sitzung nicht gefunden", http.StatusNotFound)
	ErrSessionUnknown     = apperrors.New("SESSION_UNKNOWN", "Die aktuelle Sitzung ist nicht bekannt. Bitte neu anmelden.", http.StatusConflict)
	ErrSetupNotFound      = apperrors.New("SETUP_NOT_FOUND", "Setup-Status nicht gefunden", http.StatusNotFound)
	ErrQRTokenInvalid     = apperrors.New("QR_TOKEN_INVALID", "QR-Token ungültig oder abgelaufen", http.StatusUnauthorized)
	ErrQRTokenUsed        = apperrors.New("QR_TOKEN_USED", "QR-Token wurde bereits verwendet", http.StatusConflict)
	ErrResetTokenInvalid  = apperrors.New("RESET_TOKEN_INVALID", "Reset-Token ungültig, abgelaufen oder bereits verwendet", http.StatusBadRequest)
)

package domain

import (
	"errors"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func invalid(message string) error  { return apperrors.Wrap(apperrors.ErrBadRequest, message) }
func missing(message string) error  { return apperrors.Wrap(apperrors.ErrNotFound, message) }
func conflict(message string) error { return apperrors.Wrap(apperrors.ErrConflict, message) }

// Fehler der Crew-Verwaltung. Meldung und HTTP-Status gehen unverändert an die Oberfläche.
var (
	ErrCrewMemberNotFound   = missing("Das Crew-Mitglied wurde nicht gefunden.")
	ErrCrewMemberInactive   = conflict("Dieses Crew-Mitglied ist stillgelegt.")
	ErrCrewMemberIDRequired = invalid("Bitte ein Crew-Mitglied auswählen.")
	ErrCrewMemberInUse      = conflict("Für dieses Crew-Mitglied gibt es Einsätze oder Arbeitszeiten. Bitte stilllegen statt löschen.")
	ErrFirstNameRequired    = invalid("Vor- und Nachname sind erforderlich.")

	ErrAssignmentNotFound   = missing("Der Einsatz wurde nicht gefunden.")
	ErrInvalidAssignment    = errors.New("invalid crew assignment")
	ErrAssignmentTransition = conflict("Dieser Statuswechsel ist für den Einsatz nicht möglich. Bitte die Seite neu laden.")
	ErrAssignmentAnswered   = conflict("Der Einsatz ist nicht mehr offen und kann nicht mehr beantwortet werden.")
	ErrAssignmentAnswer     = invalid("Bitte zusagen oder absagen; die Nachricht darf höchstens 2000 Zeichen lang sein.")
	ErrAssignmentTimes      = invalid("Bitte Beginn und Ende angeben. Das Ende muss nach dem Beginn liegen, höchstens ein Jahr später.")
	ErrMemberBusy           = apperrors.New("MEMBER_BUSY", "Diese Person ist in dem Zeitraum schon eingeteilt oder abwesend.", 409)
	ErrMemberBusyDay        = apperrors.New("MEMBER_BUSY_DAY", "Diese Person ist an diesen Tagen schon eingeteilt oder abwesend.", 409)
	ErrOwnAssignmentsOnly   = apperrors.Wrap(apperrors.ErrForbidden, "Dieser Einsatz gehört nicht zum eigenen Benutzerkonto.")

	ErrBookingRequestNotFound = errors.New("crew booking request not found")
	ErrBookingRequestExpired  = errors.New("crew booking request expired")
	ErrBookingAlreadyPending  = errors.New("crew booking request already pending")
	ErrBookingWithdrawn       = errors.New("crew booking request withdrawn")
	ErrBookingAlreadyAnswered = errors.New("crew booking request already answered")
	ErrInvalidBookingRequest  = errors.New("invalid crew booking request")
	ErrInvalidBookingResponse = errors.New("invalid crew booking response")
	ErrBookingEmailRequired   = errors.New("crew member needs a valid email address")

	ErrQualificationNotFound = missing("Die Qualifikation wurde nicht gefunden.")
	ErrQualificationName     = invalid("Bitte eine Bezeichnung für die Qualifikation angeben.")

	// Verfügbarkeit.
	ErrAvailabilityNotFound      = missing("Der Verfügbarkeitseintrag wurde nicht gefunden.")
	ErrInvalidDateFormat         = invalid("Bitte gültige Datumsangaben eintragen (JJJJ-MM-TT).")
	ErrInvalidAvailStatus        = invalid("Dieser Verfügbarkeitsstatus ist nicht bekannt.")
	ErrAvailabilityBlockNotFound = missing("Die Abwesenheit wurde nicht gefunden.")
	ErrInvalidBlockType          = invalid("Diese Art der Abwesenheit ist nicht bekannt.")
	ErrEndBeforeStart            = invalid("Das Ende darf nicht vor dem Beginn liegen.")
	ErrBlockConflict             = conflict("In diesem Zeitraum ist bereits eine Abwesenheit eingetragen.")

	// Suche nach Fähigkeiten.
	ErrNoSkillsRequested = invalid("Bitte mindestens eine Fähigkeit angeben.")
	ErrInvalidSkillCount = invalid("Je Fähigkeit wird mindestens eine Person benötigt.")
	ErrDateFromRequired  = invalid("Bitte ein gültiges Startdatum angeben.")
	ErrDateToRequired    = invalid("Bitte ein gültiges Enddatum angeben.")
)

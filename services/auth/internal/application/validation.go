package application

import (
	"fmt"
	"strings"
	"unicode/utf8"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// userFields are the profile fields shared by creating and updating a user.
type userFields UpdateUserRequest

func (r *CreateUserRequest) normalize() {
	for _, field := range []*string{&r.Email, &r.FirstName, &r.LastName, &r.Phone} {
		*field = strings.TrimSpace(*field)
	}
}

func (r *UpdateUserRequest) normalize() {
	for _, field := range []*string{r.Email, r.FirstName, r.LastName, r.Phone, r.AvatarURL} {
		if field != nil {
			*field = strings.TrimSpace(*field)
		}
	}
}

// validateUserFields rejects values the database columns cannot hold.
func validateUserFields(f userFields) error {
	if f.Email != nil {
		if err := validateEmail(*f.Email); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		value *string
		label string
	}{{f.FirstName, "Vorname"}, {f.LastName, "Nachname"}} {
		if field.value != nil && *field.value == "" {
			return badRequest("%s darf nicht leer sein", field.label)
		}
	}
	return checkLengths(
		lengthRule{"Vorname", f.FirstName, 100},
		lengthRule{"Nachname", f.LastName, 100},
		lengthRule{"Telefonnummer", f.Phone, 50},
		lengthRule{"Bildadresse", f.AvatarURL, 500},
	)
}

type lengthRule struct {
	label string
	value *string
	max   int
}

func checkLengths(rules ...lengthRule) error {
	for _, rule := range rules {
		if rule.value != nil && utf8.RuneCountInString(*rule.value) > rule.max {
			return badRequest("%s darf höchstens %d Zeichen lang sein", rule.label, rule.max)
		}
	}
	return nil
}

func badRequest(format string, args ...any) error {
	return apperrors.Wrap(apperrors.ErrBadRequest, fmt.Sprintf(format, args...))
}

func truncate(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

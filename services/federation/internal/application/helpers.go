package application

import (
	stderrors "errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func pageDefaults(page, perPage int) (int, int) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	return page, perPage
}

// logUnexpected logs technical failures and passes expected domain errors through.
func logUnexpected(logger zerolog.Logger, err error, tenantID uuid.UUID, action string) error {
	var known *apperrors.AppError
	if stderrors.As(err, &known) && known.HTTPStatus < http.StatusInternalServerError {
		return err
	}
	logger.Error().Err(err).Str("tenant_id", tenantID.String()).Msg("failed to " + action)
	return fmt.Errorf("%s: %w", action, err)
}

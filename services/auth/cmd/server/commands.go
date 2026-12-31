package main

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/auditlog"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/infrastructure/postgres"
)

const twoFactorResetUsage = "Aufruf: docker compose exec auth /app/app two-factor-reset <firmenkennung> <e-mail>"

// lookupError trennt einen Tippfehler von einer Störung der Datenbank.
func lookupError(err error, missing string) error {
	if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, domain.ErrUserNotFound) {
		return errors.New(missing)
	}
	return fmt.Errorf("Die Datenbank hat nicht geantwortet: %w", err)
}

// runCommand führt einen Befehl aus, den nur jemand mit Zugang zum Server geben kann.
func runCommand(ctx context.Context, args []string, pool *pgxpool.Pool, privateKey *rsa.PrivateKey, publicKey *rsa.PublicKey) error {
	if len(args) != 3 || args[0] != "two-factor-reset" {
		return errors.New(twoFactorResetUsage)
	}
	users := postgres.NewUserRepo(pool)
	tenant, err := postgres.NewTenantRepo(pool).GetBySlug(ctx, strings.TrimSpace(args[1]))
	if err != nil {
		return lookupError(err, fmt.Sprintf("Firma %q wurde nicht gefunden", args[1]))
	}
	user, err := users.GetByEmail(ctx, tenant.ID, strings.TrimSpace(args[2]))
	if err != nil {
		return lookupError(err, fmt.Sprintf("Benutzer %q wurde in dieser Firma nicht gefunden", args[2]))
	}
	removed, err := postgres.NewTwoFactorRepo(pool).Remove(ctx, tenant.ID, user.ID, uuid.Nil)
	if err != nil {
		return fmt.Errorf("Zurücksetzen fehlgeschlagen: %w", err)
	}
	if !removed {
		fmt.Println("Die Anmeldung in zwei Schritten war für dieses Konto nicht eingeschaltet.")
		return nil
	}
	fmt.Println("Zurückgesetzt. Die Anmeldung geht jetzt nur mit dem Passwort; alle Sitzungen der Person sind beendet.")

	auth := application.NewAuthService(users, nil, nil, nil, privateKey, publicKey, time.Minute, time.Minute, zerolog.Nop())
	token, err := auth.CommandToken(user)
	if err == nil {
		err = auditlog.Default().RecordNow(token, auditlog.Event{Action: auditlog.ActionExecute, EntityType: "user", EntityID: &user.ID,
			Step: "two-factor/reset", Details: map[string]string{"label": "Befehl auf dem Server"}})
	}
	if err != nil {
		return fmt.Errorf("Der Eintrag im Protokoll fehlt (%w). Bitte selbst notieren", err)
	}
	return nil
}

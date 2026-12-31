package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"github.com/rs/zerolog"
)

// lowStockNotifier announces undershot minimums. Without the credential they
// are only shown in the program.
func lowStockNotifier(pool *pgxpool.Pool, log zerolog.Logger) *application.LowStockNotifier {
	var sender notify.Sender
	if client := notify.FromEnv(); client != nil {
		sender = client
	} else {
		log.Warn().Msg("NOTIFICATION_SERVICE_CREDENTIAL missing: nobody is notified when stock falls below the minimum")
	}
	return application.NewLowStockNotifier(postgres.NewLowStockRepo(pool), sender, log)
}

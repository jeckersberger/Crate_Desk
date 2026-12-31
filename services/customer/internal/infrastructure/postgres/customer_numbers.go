package postgres

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

var errNumberTaken = apperrors.New("CUSTOMER_NUMBER_TAKEN", "Die Kundennummer ist bereits vergeben.", http.StatusConflict)

// numberCustomer vergibt die nächste freie Nummer, wenn keine eingetragen ist, und weist
// sonst eine doppelte ab. Die Zeile des Zählers bleibt bis zum Ende der Transaktion gesperrt,
// damit zwei gleichzeitig angelegte Kunden nie dieselbe Nummer erhalten.
func numberCustomer(ctx context.Context, tx pgx.Tx, customer *domain.Customer) error {
	var last int
	if err := tx.QueryRow(ctx, `INSERT INTO customer_number_counters (tenant_id) VALUES ($1)
		ON CONFLICT (tenant_id) DO UPDATE SET last_number = customer_number_counters.last_number RETURNING last_number`, customer.TenantID).Scan(&last); err != nil {
		return fmt.Errorf("customer_repo: number: %w", err)
	}
	if number := strings.TrimSpace(customer.CustomerNumber); number != "" {
		customer.CustomerNumber = number
		taken, err := numberTaken(ctx, tx, customer, number)
		if err == nil && taken {
			err = errNumberTaken
		}
		return err
	}
	for {
		last++
		number := fmt.Sprintf("K-%d", last)
		taken, err := numberTaken(ctx, tx, customer, number)
		if err != nil {
			return err
		}
		if !taken {
			customer.CustomerNumber = number
			break
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE customer_number_counters SET last_number = $2 WHERE tenant_id = $1`, customer.TenantID, last); err != nil {
		return fmt.Errorf("customer_repo: number: %w", err)
	}
	return nil
}

func numberTaken(ctx context.Context, tx pgx.Tx, customer *domain.Customer, number string) (bool, error) {
	var taken bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE tenant_id = $1 AND id <> $2 AND lower(btrim(customer_number)) = lower($3))`,
		customer.TenantID, customer.ID, number).Scan(&taken)
	if err != nil {
		return false, fmt.Errorf("customer_repo: number: %w", err)
	}
	return taken, nil
}

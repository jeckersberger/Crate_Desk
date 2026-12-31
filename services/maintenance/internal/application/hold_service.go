package application

import (
	"context"
	stderrors "errors"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// remoteTimeout begrenzt alle Aufrufe anderer Dienste vor bzw. nach dem Speichern zusammen.
const remoteTimeout = 5 * time.Second

// overviewTimeout ist kürzer, weil die Übersicht auch ohne Abgleich nützlich ist.
const overviewTimeout = 2 * time.Second

// Actor ist der angemeldete Benutzer. Sein Token gilt auch für Aufrufe anderer Dienste.
type Actor struct {
	TenantID      uuid.UUID
	UserID        uuid.UUID
	Authorization string
}

// HoldService setzt und löst Verleihsperren im Inventar.
//
// Reihenfolge: Sperren vor dem Speichern, Aufheben danach. Bricht etwas
// dazwischen ab, bleibt das Gerät gesperrt.
type HoldService struct {
	inventory domain.Inventory
	repo      domain.HoldRepository
	logger    zerolog.Logger
	timeout   time.Duration
}

func NewHoldService(inventory domain.Inventory, repo domain.HoldRepository, logger zerolog.Logger) *HoldService {
	return &HoldService{inventory: inventory, repo: repo, logger: logger.With().Str("service", "hold").Logger(), timeout: remoteTimeout}
}

// place setzt die Sperre im Inventar und liefert die gesperrte Menge.
func (s *HoldService) place(ctx context.Context, actor Actor, lock domain.EquipmentLock, equipment *domain.Equipment, wanted *int) (int, error) {
	quantity, err := equipment.HoldQuantity(wanted)
	if err != nil {
		return 0, err
	}
	return quantity, s.inventory.PlaceHold(ctx, actor.Authorization, lock.Hold(quantity))
}

// Set setzt oder ändert die Sperre für einen bereits gespeicherten Vorgang.
func (s *HoldService) Set(ctx context.Context, actor Actor, referenceID uuid.UUID, wanted *int) (*domain.EquipmentLock, error) {
	lock, err := s.repo.Find(ctx, actor.TenantID, referenceID)
	if err != nil {
		return nil, err
	}
	if !lock.Needed {
		return nil, domain.ErrHoldNotNeeded
	}
	remote, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	equipment, err := s.inventory.Equipment(remote, actor.Authorization, actor.TenantID, lock.EquipmentID)
	if err != nil {
		return nil, err
	}
	if lock.Quantity, err = s.place(remote, actor, *lock, equipment, wanted); err != nil {
		return nil, err
	}
	lock.Active = true
	return lock, s.repo.SetActive(context.WithoutCancel(ctx), actor.TenantID, *lock)
}

// Release hebt eine Sperre auf, deren Grund entfallen ist. equipmentID wird nur
// für Sperren gebraucht, zu denen kein Vorgang gespeichert wurde.
func (s *HoldService) Release(ctx context.Context, actor Actor, referenceID uuid.UUID, equipmentID *uuid.UUID) error {
	lock, err := s.repo.Find(ctx, actor.TenantID, referenceID)
	if stderrors.Is(err, domain.ErrHoldNotFound) && equipmentID != nil {
		ctx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		return s.lift(ctx, actor, *equipmentID, referenceID)
	}
	if err != nil {
		return err
	}
	if lock.Needed {
		return domain.ErrHoldNeeded
	}
	return s.release(ctx, actor, *lock)
}

func (s *HoldService) lift(ctx context.Context, actor Actor, equipmentID, referenceID uuid.UUID) error {
	err := s.inventory.ReleaseHold(ctx, actor.Authorization, equipmentID, referenceID)
	if stderrors.Is(err, domain.ErrInventoryUnavailable) {
		return domain.ErrReleaseFailed
	}
	return err
}

func (s *HoldService) release(ctx context.Context, actor Actor, lock domain.EquipmentLock) error {
	// Der Vorgang ist schon gespeichert; ein Verbindungsabbruch des Browsers darf das Aufheben nicht stoppen.
	ctx = context.WithoutCancel(ctx)
	remote, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if err := s.lift(remote, actor, lock.EquipmentID, lock.ReferenceID); err != nil {
		return err
	}
	lock.Active, lock.Quantity = false, 0
	return s.repo.SetActive(ctx, actor.TenantID, lock)
}

// releaseSaved hebt nach dem Speichern auf. Ein Fehler macht das Speichern nicht
// ungültig: Die Sperre bleibt sichtbar bestehen und kann erneut aufgehoben werden.
func (s *HoldService) releaseSaved(ctx context.Context, actor Actor, lock domain.EquipmentLock) bool {
	if err := s.release(ctx, actor, lock); err != nil {
		s.logger.Warn().Err(err).Str("equipment_id", lock.EquipmentID.String()).Str("reference_id", lock.ReferenceID.String()).
			Msg("equipment hold could not be released")
		return false
	}
	return true
}

// saveFailed meldet einen Speicherfehler. Bleibt dabei eine Sperre stehen, erfährt der Benutzer davon.
func (s *HoldService) saveFailed(err error, lock domain.EquipmentLock) error {
	var expected *apperrors.AppError
	if !lock.Active || stderrors.As(err, &expected) {
		return err
	}
	s.logger.Error().Err(err).Str("equipment_id", lock.EquipmentID.String()).Str("reference_id", lock.ReferenceID.String()).
		Msg("save failed after equipment hold was placed")
	return domain.ErrSaveAfterHold
}

// Device vergleicht die Sperrgründe eines Geräts mit den tatsächlichen Sperren im Inventar.
func (s *HoldService) Device(ctx context.Context, actor Actor, equipmentID uuid.UUID) ([]domain.EquipmentLock, error) {
	known, err := s.repo.List(ctx, actor.TenantID, &equipmentID)
	if err != nil {
		return nil, err
	}
	remote, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	holds, err := s.inventory.ListHolds(remote, actor.Authorization, equipmentID)
	if stderrors.Is(err, domain.ErrInventoryUnavailable) {
		return nil, domain.ErrHoldsUnknown
	}
	if err != nil {
		return nil, err
	}
	return s.reconcile(ctx, actor, known, holds)
}

// All liefert die Sperren aller Geräte. verified ist false, wenn das Inventar nicht
// antwortet; dann gilt der zuletzt bekannte Stand.
func (s *HoldService) All(ctx context.Context, actor Actor) (locks []domain.EquipmentLock, verified bool, err error) {
	known, err := s.repo.List(ctx, actor.TenantID, nil)
	if err != nil {
		return nil, false, err
	}
	remote, cancel := context.WithTimeout(ctx, min(s.timeout, overviewTimeout))
	defer cancel()
	holds, err := s.inventory.ListAllHolds(remote, actor.Authorization)
	if err != nil {
		s.logger.Warn().Err(err).Msg("equipment holds could not be verified")
		return known, false, nil
	}
	locks, err = s.reconcile(ctx, actor, known, holds)
	return locks, err == nil, err
}

// reconcile richtet den eigenen Stand nach dem Inventar, denn Sperren lassen sich
// auch dort aufheben. known muss vor holds gelesen sein, sonst gälte eine
// zwischendurch gesetzte Sperre als aufgehoben.
func (s *HoldService) reconcile(ctx context.Context, actor Actor, known []domain.EquipmentLock, holds []domain.Hold) ([]domain.EquipmentLock, error) {
	placed := make(map[uuid.UUID]domain.Hold, len(holds))
	for _, hold := range holds {
		placed[hold.ReferenceID] = hold
	}
	locks := []domain.EquipmentLock{}
	add := func(lock domain.EquipmentLock, hold domain.Hold, active bool) {
		if lock.Active != active || lock.Quantity != hold.Quantity {
			lock.Active, lock.Quantity = active, hold.Quantity
			if err := s.repo.SetActive(ctx, actor.TenantID, lock); err != nil {
				s.logger.Warn().Err(err).Str("reference_id", lock.ReferenceID.String()).Msg("equipment hold state could not be stored")
			}
		}
		if lock.Needed || lock.Active {
			locks = append(locks, lock)
		}
	}
	for _, lock := range known {
		hold, active := placed[lock.ReferenceID]
		delete(placed, lock.ReferenceID)
		add(lock, hold, active)
	}
	for _, hold := range holds {
		if _, open := placed[hold.ReferenceID]; !open || !hold.IsOurs() {
			continue
		}
		lock, err := s.repo.Find(ctx, actor.TenantID, hold.ReferenceID)
		switch {
		case stderrors.Is(err, domain.ErrHoldNotFound):
			// Kein Vorgang gespeichert, zum Beispiel nach abgebrochenem Speichern.
			locks = append(locks, hold.Lock())
		case err != nil:
			return nil, err
		default:
			add(*lock, hold, true)
		}
	}
	return locks, nil
}

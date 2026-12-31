package application

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

func physicalWorkflowRequired() error {
	return apperrors.New("LOCATION_STOCK_WORKFLOW_REQUIRED", "Bestand kann hier nicht mehr gebucht werden. Bitte die Lagerplatz-Buchung am Gerät verwenden.", 409)
}

func validLabel(value string, max int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= max && strings.IndexFunc(value, unicode.IsControl) < 0
}

func (s *LocationService) validateLocation(ctx context.Context, tenant uuid.UUID, req *CreateLocationRequest) error {
	req.Code = strings.TrimSpace(req.Code)
	req.Barcode = strings.TrimSpace(req.Barcode)
	if req.Code == "" || !validLabel(req.Code, 100) || !validLabel(req.Barcode, 255) {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Der Lagerplatz-Code muss 1 bis 100 Zeichen lang sein, der Barcode höchstens 255. Steuerzeichen sind nicht erlaubt.")
	}
	if req.RackID != nil {
		if *req.RackID == uuid.Nil {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Das Regal ist ungültig. Bitte die Auswahl prüfen.")
		}
		parent, err := s.rackRepo.GetByID(ctx, *req.RackID, tenant)
		if err != nil {
			return err
		}
		if parent == nil || parent.TenantID != tenant {
			return domain.ErrRackNotFound
		}
		if req.ZoneID != nil && *req.ZoneID != parent.ZoneID {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Das Regal gehört nicht zur gewählten Zone. Bitte die Auswahl prüfen.")
		}
		zone := parent.ZoneID
		req.ZoneID = &zone
	}
	if req.ZoneID != nil {
		if *req.ZoneID == uuid.Nil {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Die Zone ist ungültig. Bitte die Auswahl prüfen.")
		}
		zone, err := s.zoneRepo.GetByID(ctx, *req.ZoneID, tenant)
		if err != nil {
			return err
		}
		if zone == nil || zone.TenantID != tenant {
			return domain.ErrZoneNotFound
		}
		if req.WarehouseID != nil && *req.WarehouseID != zone.WarehouseID {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Die Zone gehört nicht zum gewählten Lager. Bitte die Auswahl prüfen.")
		}
		warehouse := zone.WarehouseID
		req.WarehouseID = &warehouse
	}
	if req.WarehouseID != nil {
		warehouse, err := s.warehouseRepo.GetByID(ctx, *req.WarehouseID, tenant)
		if err != nil {
			return err
		}
		if warehouse == nil || warehouse.TenantID != tenant {
			return domain.ErrWarehouseNotFound
		}
	}
	return nil
}

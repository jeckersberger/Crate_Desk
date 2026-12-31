package domain

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
)

type SMTPRepository interface {
	LockTest(context.Context, uuid.UUID, uuid.UUID) (context.Context, func(), error)
	ConfigForTenant(context.Context, uuid.UUID) (maildelivery.Config, int64, error)
	Save(context.Context, uuid.UUID, maildelivery.SaveConfig) (maildelivery.PublicConfig, error)
	ClaimTest(context.Context, uuid.UUID, uuid.UUID, maildelivery.TestCommand) (maildelivery.TestResult, bool, error)
	FinishTest(context.Context, uuid.UUID, uuid.UUID, maildelivery.Outcome) (maildelivery.TestResult, error)
}

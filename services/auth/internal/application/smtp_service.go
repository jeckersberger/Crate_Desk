package application

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

type SMTPService struct {
	repo   domain.SMTPRepository
	sender maildelivery.Sender
}

func NewSMTPService(repo domain.SMTPRepository, sender maildelivery.Sender) *SMTPService {
	return &SMTPService{repo: repo, sender: sender}
}
func (s *SMTPService) ConfigForTenant(ctx context.Context, tenant uuid.UUID) (maildelivery.Config, int64, error) {
	return s.repo.ConfigForTenant(ctx, tenant)
}
func (s *SMTPService) Get(ctx context.Context, tenant uuid.UUID) (maildelivery.PublicConfig, error) {
	c, r, e := s.repo.ConfigForTenant(ctx, tenant)
	return c.Public(r), e
}
func (s *SMTPService) Save(ctx context.Context, tenant uuid.UUID, c maildelivery.SaveConfig) (maildelivery.PublicConfig, error) {
	return s.repo.Save(ctx, tenant, c)
}
func (s *SMTPService) SendRecovery(ctx context.Context, tenant uuid.UUID, m maildelivery.Message) maildelivery.Outcome {
	c, _, err := s.repo.ConfigForTenant(ctx, tenant)
	if err != nil {
		return maildelivery.Outcome{Status: "failure", Code: "configuration_unavailable"}
	}
	// Recovery secrets must never be copied to the invoice BCC recipient.
	c.BCCEmail = ""
	return s.sender.Send(ctx, c, m)
}
func (s *SMTPService) Test(ctx context.Context, tenant, actor uuid.UUID, cmd maildelivery.TestCommand) (maildelivery.TestResult, error) {
	ctx, unlock, err := s.repo.LockTest(ctx, tenant, cmd.OperationID)
	if err != nil {
		return maildelivery.TestResult{}, err
	}
	defer unlock()
	result, claimed, err := s.repo.ClaimTest(ctx, tenant, actor, cmd)
	if err != nil || !claimed {
		return result, err
	}
	c, revision, err := s.repo.ConfigForTenant(ctx, tenant)
	out := maildelivery.Outcome{Status: "failure", Code: "configuration_changed"}
	if err == nil && revision == cmd.ExpectedRevision {
		c.BCCEmail = ""
		out = s.sender.Send(ctx, c, maildelivery.Message{To: cmd.To, Subject: "CrateDesk SMTP-Test", TextBody: "Die gespeicherte SMTP-Konfiguration wurde erfolgreich zum Testversand verwendet.", MessageID: cmd.OperationID.String() + "@cratedesk.invalid"})
	}
	// Even if the HTTP caller disappeared, freeze the transport outcome once.
	return s.repo.FinishTest(context.WithoutCancel(ctx), tenant, cmd.OperationID, out)
}

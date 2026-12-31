package peer

import (
	"context"

	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
)

// PersonalData ruft die Schnittstelle aus personaldata.Routes eines anderen Dienstes auf.
type PersonalData struct {
	client *Client
	prefix string
}

func NewPersonalData(client *Client, prefix string) *PersonalData {
	return &PersonalData{client: client, prefix: prefix + "/personal-data/"}
}

func (p *PersonalData) Preview(ctx context.Context, authorization string, subject personaldata.Subject) (personaldata.Overview, error) {
	var overview personaldata.Overview
	err := p.client.Post(ctx, p.prefix+"preview", authorization, subject, &overview)
	return overview, err
}

func (p *PersonalData) Anonymize(ctx context.Context, authorization string, subject personaldata.Subject) error {
	return p.client.Post(ctx, p.prefix+"anonymize", authorization, subject, nil)
}

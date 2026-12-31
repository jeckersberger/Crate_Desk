package maildelivery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

type RemoteProvider struct {
	base, credential string
	client           *http.Client
}

func NewRemoteProvider(base, credential string) (*RemoteProvider, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(credential) < 32 {
		return nil, errors.New("internal SMTP provider URL and strong credential required")
	}
	return &RemoteProvider{strings.TrimRight(base, "/"), credential, &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (p *RemoteProvider) ConfigForTenant(ctx context.Context, tenant uuid.UUID) (Config, int64, error) {
	var empty Config
	if tenant == uuid.Nil {
		return empty, 0, errors.New("tenant required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/internal/v1/tenant-smtp/"+tenant.String(), nil)
	if err != nil {
		return empty, 0, err
	}
	req.Header.Set("X-Service-Credential", p.credential)
	req.Header.Set("X-Mail-Purpose", "notification")
	res, err := p.client.Do(req)
	if err != nil {
		return empty, 0, errors.New("SMTP configuration unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return empty, 0, errors.New("SMTP configuration unavailable")
	}
	var envelope struct {
		Data struct {
			TenantID uuid.UUID `json:"tenant_id"`
			Purpose  string    `json:"purpose"`
			Revision int64     `json:"revision"`
			Config   Config    `json:"config"`
		} `json:"data"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 16385)).Decode(&envelope)
	if err != nil || envelope.Data.TenantID != tenant || envelope.Data.Purpose != "notification" || envelope.Data.Revision < 0 {
		return empty, 0, errors.New("invalid SMTP configuration scope")
	}
	return envelope.Data.Config, envelope.Data.Revision, nil
}

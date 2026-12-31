package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

func TestParseAccessToken(t *testing.T) {
	userID, tenantID := uuid.New(), uuid.New()
	now := time.Now()
	base := func() *middleware.Claims {
		return &middleware.Claims{
			UserID: userID, TenantID: tenantID, Email: "user@example.test", Role: "user", Use: middleware.TokenUse,
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer: middleware.TokenIssuer, Audience: jwt.ClaimStrings{middleware.TokenAudience}, Subject: userID.String(),
				ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)), IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now),
			},
		}
	}
	cases := []struct {
		name  string
		edit  func(*middleware.Claims)
		valid bool
	}{
		{name: "valid", valid: true},
		{name: "missing expiry", edit: func(c *middleware.Claims) { c.ExpiresAt = nil }},
		{name: "expired", edit: func(c *middleware.Claims) { c.ExpiresAt = jwt.NewNumericDate(now.Add(-time.Minute)) }},
		{name: "missing issuer", edit: func(c *middleware.Claims) { c.Issuer = "" }},
		{name: "wrong audience", edit: func(c *middleware.Claims) { c.Audience = jwt.ClaimStrings{"other-api"} }},
		{name: "missing tenant", edit: func(c *middleware.Claims) { c.TenantID = uuid.Nil }},
		{name: "wrong subject", edit: func(c *middleware.Claims) { c.Subject = uuid.NewString() }},
		{name: "wrong token use", edit: func(c *middleware.Claims) { c.Use = "refresh" }},
		{name: "missing not before", edit: func(c *middleware.Claims) { c.NotBefore = nil }},
		{name: "future issued at", edit: func(c *middleware.Claims) { c.IssuedAt = jwt.NewNumericDate(now.Add(time.Hour)) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := base()
			if tc.edit != nil {
				tc.edit(claims)
			}
			token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(testutil.TestPrivateKey)
			if err != nil {
				t.Fatal(err)
			}
			got, err := middleware.ParseAccessToken(token, testutil.TestPublicKey)
			if tc.valid && (err != nil || got == nil || got.TenantID != tenantID) {
				t.Fatalf("expected valid token, got claims=%v err=%v", got, err)
			}
			if !tc.valid && err == nil {
				t.Fatal("expected token rejection")
			}
		})
	}

	t.Run("rejects HS256", func(t *testing.T) {
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, base()).SignedString([]byte("test-secret"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := middleware.ParseAccessToken(token, testutil.TestPublicKey); err == nil {
			t.Fatal("expected algorithm rejection")
		}
	})
}

func TestJWTAuthWithKeyRejectsIncompleteToken(t *testing.T) {
	userID, tenantID := uuid.New(), uuid.New()
	claims := &middleware.Claims{
		UserID: userID, TenantID: tenantID, Role: "user", Use: middleware.TokenUse,
		RegisteredClaims: jwt.RegisteredClaims{Issuer: middleware.TokenIssuer, Audience: jwt.ClaimStrings{middleware.TokenAudience}, Subject: userID.String()},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(testutil.TestPrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp := httptest.NewRecorder()
	middleware.JWTAuthWithKey(testutil.TestPublicKey)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(resp, req)
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("expected HTTP 401, got %d", resp.Code)
	}
}

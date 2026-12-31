package testutil

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

var (
	// TestPrivateKey is a pre-generated RSA key for tests.
	TestPrivateKey *rsa.PrivateKey
	// TestPublicKey is the corresponding public key.
	TestPublicKey *rsa.PublicKey
)

func init() {
	var err error
	TestPrivateKey, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic("testutil: failed to generate RSA key: " + err.Error())
	}
	TestPublicKey = &TestPrivateKey.PublicKey
}

// TestJWTMiddleware returns a chi-compatible JWT middleware that validates
// tokens signed with TestPrivateKey.
func TestJWTMiddleware() func(http.Handler) http.Handler {
	return middleware.JWTAuthWithKey(TestPublicKey)
}

// MakeTestToken creates a signed JWT for test purposes.
func MakeTestToken(userID, tenantID uuid.UUID, email, role string) string {
	claims := &middleware.Claims{
		UserID:   userID,
		TenantID: tenantID,
		Email:    email,
		Role:     role,
		Use:      middleware.TokenUse,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(1 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now()),
			Issuer:    middleware.TokenIssuer,
			Audience:  jwt.ClaimStrings{middleware.TokenAudience},
			Subject:   userID.String(),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signed, err := token.SignedString(TestPrivateKey)
	if err != nil {
		panic("testutil: failed to sign token: " + err.Error())
	}
	return signed
}

// WithAuth adds a valid JWT Authorization header to the request.
func WithAuth(req *http.Request, userID, tenantID uuid.UUID, email, role string) *http.Request {
	token := MakeTestToken(userID, tenantID, email, role)
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

// InjectClaims adds claims directly to the request context (bypasses JWT parsing).
func InjectClaims(req *http.Request, userID, tenantID uuid.UUID, email, role string) *http.Request {
	claims := &middleware.Claims{
		UserID:   userID,
		TenantID: tenantID,
		Email:    email,
		Role:     role,
	}
	ctx := middleware.WithClaims(req.Context(), claims)
	return req.WithContext(ctx)
}

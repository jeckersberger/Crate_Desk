package middleware

import (
	"context"
	"crypto/rsa"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/auditlog"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

type contextKey string

const claimsKey contextKey = "claims"

const (
	TokenIssuer   = "cratedesk-auth"
	TokenAudience = "cratedesk-api"
	TokenUse      = "access"
)

// Claims represents the JWT token payload used across all services.
type Claims struct {
	UserID   uuid.UUID `json:"user_id"`
	TenantID uuid.UUID `json:"tenant_id"`
	Email    string    `json:"email"`
	Role     string    `json:"role"`
	Use      string    `json:"token_use"`
	jwt.RegisteredClaims
}

// Validate enforces the application-specific access-token claims.
func (c Claims) Validate() error {
	if c.UserID == uuid.Nil || c.TenantID == uuid.Nil || c.Subject != c.UserID.String() ||
		c.Role == "" || c.Use != TokenUse || c.ExpiresAt == nil || c.IssuedAt == nil || c.NotBefore == nil {
		return errors.New("invalid access token claims")
	}
	return nil
}

// ParseAccessToken applies the same JWT validation in the auth service and API middleware.
func ParseAccessToken(tokenString string, pubKey *rsa.PublicKey) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
		return pubKey, nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithIssuer(TokenIssuer),
		jwt.WithAudience(TokenAudience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || !token.Valid {
		return nil, jwt.ErrTokenInvalidClaims
	}
	return claims, nil
}

// JWTAuth returns a chi-compatible middleware that validates RS256 JWT tokens.
// It reads the public key from the given PEM file path. With AUDIT_SERVICE_URL set,
// successful changes of signed-in users are reported to the audit service.
func JWTAuth(publicKeyPath string) func(http.Handler) http.Handler {
	keyData, err := os.ReadFile(publicKeyPath)
	if err != nil {
		panic("middleware: failed to read JWT public key: " + err.Error())
	}

	pubKey, err := jwt.ParseRSAPublicKeyFromPEM(keyData)
	if err != nil {
		panic("middleware: failed to parse JWT public key: " + err.Error())
	}

	return jwtMiddleware(pubKey, auditlog.Default())
}

func jwtMiddleware(pubKey *rsa.PublicKey, recorder *auditlog.Recorder) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				response.Error(w, http.StatusUnauthorized, "MISSING_TOKEN", "Bitte melden Sie sich an.")
				return
			}

			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
				response.Error(w, http.StatusUnauthorized, "INVALID_TOKEN", "Die Anmeldung ist ungültig. Bitte melden Sie sich erneut an.")
				return
			}

			claims, err := ParseAccessToken(parts[1], pubKey)
			if err != nil {
				response.Error(w, http.StatusUnauthorized, "INVALID_TOKEN", "Die Anmeldung ist abgelaufen. Bitte melden Sie sich erneut an.")
				return
			}

			ctx := context.WithValue(r.Context(), claimsKey, claims)
			recorder.Serve(next, w, r.WithContext(ctx), parts[1])
		})
	}
}

// GetClaims extracts the JWT claims from the request context.
// Returns nil if no claims are present.
func GetClaims(ctx context.Context) *Claims {
	claims, _ := ctx.Value(claimsKey).(*Claims)
	return claims
}

// WithClaims returns a new context with the given claims attached.
// Use in tests to inject claims without going through JWT parsing.
func WithClaims(ctx context.Context, claims *Claims) context.Context {
	return context.WithValue(ctx, claimsKey, claims)
}

// JWTAuthWithKey returns a JWT middleware using the given RSA public key directly.
// Useful for tests where the key is generated at runtime.
func JWTAuthWithKey(pubKey *rsa.PublicKey) func(http.Handler) http.Handler {
	return jwtMiddleware(pubKey, nil)
}

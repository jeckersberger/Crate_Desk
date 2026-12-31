package application

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
	"golang.org/x/crypto/argon2"
	"strings"
)

// HashPassword hashes a password using Argon2id and returns the PHC-format string.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argon2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("failed to generate salt: %w", err)
	}

	hash := argon2.IDKey([]byte(password), salt, argon2Time, argon2Memory, argon2Threads, argon2KeyLen)

	saltB64 := base64.RawStdEncoding.EncodeToString(salt)
	hashB64 := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argon2Memory, argon2Time, argon2Threads, saltB64, hashB64,
	), nil
}

// VerifyPassword verifies a password against an Argon2id PHC-format hash.
func VerifyPassword(phcHash, password string) bool {
	parts := strings.Split(phcHash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}

	var m, t, p uint32
	_, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p)
	if err != nil {
		return false
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}

	computed := argon2.IDKey([]byte(password), salt, t, m, uint8(p), uint32(len(expectedHash)))

	if len(computed) != len(expectedHash) {
		return false
	}
	// Constant-time comparison to prevent timing attacks.
	var diff byte
	for i := range computed {
		diff |= computed[i] ^ expectedHash[i]
	}
	return diff == 0
}

func validatePassword(password string) error {
	if len(password) < 8 {
		return domain.ErrWeakPassword
	}
	return nil
}

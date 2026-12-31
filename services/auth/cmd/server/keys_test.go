package main

import (
	"bytes"
	"crypto/rsa"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func keyPaths(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "private.pem"), filepath.Join(dir, "public.pem")
}

func readKeyFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func signTestToken(t *testing.T, key *rsa.PrivateKey) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"sub": "restart-test", "exp": time.Now().Add(time.Hour).Unix()})
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestKeysPersistAcrossRestarts(t *testing.T) {
	t.Setenv("JWT_GENERATE_DEV_KEYS", "true")
	t.Setenv("JWT_PRIVATE_KEY_PATH", "unchanged-private")
	t.Setenv("JWT_PUBLIC_KEY_PATH", "unchanged-public")
	privatePath, publicPath := keyPaths(t)
	privateKey, _, err := loadRSAKeys(privatePath, publicPath)
	if err != nil {
		t.Fatal(err)
	}
	privateBefore, publicBefore := readKeyFile(t, privatePath), readKeyFile(t, publicPath)
	signed := signTestToken(t, privateKey)
	for _, generation := range []string{"true", "false"} {
		t.Setenv("JWT_GENERATE_DEV_KEYS", generation)
		loadedPrivate, loadedPublic, err := loadRSAKeys(privatePath, publicPath)
		if err != nil {
			t.Fatal(err)
		}
		if !privateKey.Equal(loadedPrivate) {
			t.Fatal("signing identity changed on restart")
		}
		if _, err := jwt.Parse(signed, func(*jwt.Token) (interface{}, error) { return loadedPublic, nil }, jwt.WithValidMethods([]string{"RS256"})); err != nil {
			t.Fatalf("pre-restart token rejected: %v", err)
		}
		if !bytes.Equal(privateBefore, readKeyFile(t, privatePath)) || !bytes.Equal(publicBefore, readKeyFile(t, publicPath)) {
			t.Fatal("key files changed on restart")
		}
	}
	if os.Getenv("JWT_PRIVATE_KEY_PATH") != "unchanged-private" || os.Getenv("JWT_PUBLIC_KEY_PATH") != "unchanged-public" {
		t.Fatal("key loading changed configured environment")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(privatePath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0077 != 0 {
			t.Fatal("private key accessible by group or other users")
		}
	}
}

func TestMissingKeysRequireExplicitGeneration(t *testing.T) {
	for _, flag := range []string{"", "false", "TRUE", "1"} {
		t.Run("flag="+flag, func(t *testing.T) {
			t.Setenv("JWT_GENERATE_DEV_KEYS", flag)
			privatePath, publicPath := keyPaths(t)
			if _, _, err := loadRSAKeys(privatePath, publicPath); err == nil {
				t.Fatal("missing keys accepted without explicit development opt-in")
			}
			for _, path := range []string{privatePath, publicPath} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("unexpected key creation")
				}
			}
		})
	}
}

func TestInvalidPairsNeverRegenerate(t *testing.T) {
	t.Setenv("JWT_GENERATE_DEV_KEYS", "true")
	for _, scenario := range []string{"missing-private", "missing-public", "invalid-private", "invalid-public", "mismatched-public", "unreadable-private"} {
		t.Run(scenario, func(t *testing.T) {
			privatePath, publicPath := keyPaths(t)
			if _, _, err := loadRSAKeys(privatePath, publicPath); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "missing-private":
				if err := os.Remove(privatePath); err != nil {
					t.Fatal(err)
				}
			case "missing-public":
				if err := os.Remove(publicPath); err != nil {
					t.Fatal(err)
				}
			case "invalid-private":
				if err := os.WriteFile(privatePath, []byte("invalid"), 0600); err != nil {
					t.Fatal(err)
				}
			case "invalid-public":
				if err := os.WriteFile(publicPath, []byte("invalid"), 0644); err != nil {
					t.Fatal(err)
				}
			case "mismatched-public":
				otherPrivate, otherPublic := keyPaths(t)
				if _, _, err := loadRSAKeys(otherPrivate, otherPublic); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(publicPath, readKeyFile(t, otherPublic), 0644); err != nil {
					t.Fatal(err)
				}
			case "unreadable-private":
				if err := os.Remove(privatePath); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(privatePath, 0700); err != nil {
					t.Fatal(err)
				}
			}
			privateBefore, _ := os.ReadFile(privatePath)
			publicBefore, _ := os.ReadFile(publicPath)
			if _, _, err := loadRSAKeys(privatePath, publicPath); err == nil {
				t.Fatal("invalid key pair accepted")
			}
			privateAfter, _ := os.ReadFile(privatePath)
			publicAfter, _ := os.ReadFile(publicPath)
			if !bytes.Equal(privateBefore, privateAfter) || !bytes.Equal(publicBefore, publicAfter) {
				t.Fatal("failed startup modified keys")
			}
		})
	}
}

func TestExplicitKeyRotationRejectsOldTokens(t *testing.T) {
	t.Setenv("JWT_GENERATE_DEV_KEYS", "true")
	privatePath, publicPath := keyPaths(t)
	oldPrivate, _, err := loadRSAKeys(privatePath, publicPath)
	if err != nil {
		t.Fatal(err)
	}
	oldToken := signTestToken(t, oldPrivate)
	replacementPrivate, replacementPublic := keyPaths(t)
	if _, _, err := loadRSAKeys(replacementPrivate, replacementPublic); err != nil {
		t.Fatal(err)
	}
	for target, source := range map[string]string{privatePath: replacementPrivate, publicPath: replacementPublic} {
		if err := os.WriteFile(target, readKeyFile(t, source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	newPrivate, newPublic, err := loadRSAKeys(privatePath, publicPath)
	if err != nil {
		t.Fatal(err)
	}
	verify := func(token string) error {
		_, err := jwt.Parse(token, func(*jwt.Token) (interface{}, error) { return newPublic, nil }, jwt.WithValidMethods([]string{"RS256"}))
		return err
	}
	if verify(oldToken) == nil {
		t.Fatal("rotated key accepted old token")
	}
	if err := verify(signTestToken(t, newPrivate)); err != nil {
		t.Fatal(err)
	}
}

func TestGenerationNeverOverwritesExistingFiles(t *testing.T) {
	t.Setenv("JWT_GENERATE_DEV_KEYS", "true")
	privatePath, publicPath := keyPaths(t)
	sentinel := []byte("existing public file")
	if err := os.WriteFile(publicPath, sentinel, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := generateDevKeys(privatePath, publicPath); err == nil {
		t.Fatal("generation overwrote existing public file")
	}
	if !bytes.Equal(readKeyFile(t, publicPath), sentinel) {
		t.Fatal("public file changed")
	}
	privateBefore := readKeyFile(t, privatePath)
	if _, _, err := loadRSAKeys(privatePath, publicPath); err == nil {
		t.Fatal("partial generation accepted on restart")
	}
	if _, _, err := generateDevKeys(privatePath, publicPath); err == nil {
		t.Fatal("generation overwrote existing private file")
	}
	if !bytes.Equal(readKeyFile(t, privatePath), privateBefore) {
		t.Fatal("private file changed")
	}
}

func TestInvalidKeyPaths(t *testing.T) {
	t.Setenv("JWT_GENERATE_DEV_KEYS", "true")
	privatePath, _ := keyPaths(t)
	for _, paths := range [][2]string{{"", privatePath}, {privatePath, ""}, {privatePath, privatePath}, {filepath.Join(t.TempDir(), "absent", "private.pem"), filepath.Join(t.TempDir(), "public.pem")}} {
		if _, _, err := loadRSAKeys(paths[0], paths[1]); err == nil {
			t.Fatal("invalid key paths accepted")
		}
	}
}

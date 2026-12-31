package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/golang-jwt/jwt/v5"
)

// loadRSAKeys preserves the configured signing identity. Development generation
// requires an explicit opt-in and two absent files; errors never rotate keys.
func loadRSAKeys(privatePath, publicPath string) (*rsa.PrivateKey, *rsa.PublicKey, error) {
	if privatePath == "" || publicPath == "" {
		return nil, nil, errors.New("RSA key paths must be configured")
	}
	privateAbs, err := filepath.Abs(privatePath)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve private key path: %w", err)
	}
	publicAbs, err := filepath.Abs(publicPath)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve public key path: %w", err)
	}
	if privateAbs == publicAbs {
		return nil, nil, errors.New("RSA private and public key paths must differ")
	}
	privData, privErr := os.ReadFile(privatePath)
	pubData, pubErr := os.ReadFile(publicPath)
	if privErr != nil || pubErr != nil {
		if errors.Is(privErr, os.ErrNotExist) && errors.Is(pubErr, os.ErrNotExist) && os.Getenv("JWT_GENERATE_DEV_KEYS") == "true" {
			return generateDevKeys(privatePath, publicPath)
		}
		return nil, nil, fmt.Errorf("read configured RSA key pair (both files are required): %w", errors.Join(privErr, pubErr))
	}
	privKey, err := jwt.ParseRSAPrivateKeyFromPEM(privData)
	if err != nil {
		return nil, nil, fmt.Errorf("parse RSA private key: %w", err)
	}
	if err := privKey.Validate(); err != nil {
		return nil, nil, fmt.Errorf("validate RSA private key: %w", err)
	}
	pubKey, err := jwt.ParseRSAPublicKeyFromPEM(pubData)
	if err != nil {
		return nil, nil, fmt.Errorf("parse RSA public key: %w", err)
	}
	if !privKey.PublicKey.Equal(pubKey) {
		return nil, nil, errors.New("configured RSA private and public keys do not match")
	}
	return privKey, pubKey, nil
}

// generateDevKeys never overwrites files, including during concurrent startup.
// If writing either file fails, startup fails. Any partial pair is retained so a
// subsequent startup requires deliberate repair instead of silently rotating it.
func generateDevKeys(privatePath, publicPath string) (*rsa.PrivateKey, *rsa.PublicKey, error) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, fmt.Errorf("generate development RSA key: %w", err)
	}
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privKey)})
	pubDER, err := x509.MarshalPKIXPublicKey(&privKey.PublicKey)
	if err != nil {
		return nil, nil, err
	}
	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})
	if err := writeNewKey(privatePath, privPEM, 0600); err != nil {
		return nil, nil, fmt.Errorf("persist development RSA private key: %w", err)
	}
	if err := writeNewKey(publicPath, pubPEM, 0644); err != nil {
		return nil, nil, fmt.Errorf("persist development RSA public key (repair partial pair before restarting): %w", err)
	}
	return privKey, &privKey.PublicKey, nil
}

func writeNewKey(path string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	return errors.Join(writeErr, file.Close())
}

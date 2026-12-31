package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"image"
	_ "image/png"
)

const SignatureMaxBytes = 512 * 1024

func ValidateSignature(value string) (string, error) {
	if len(value) == 0 || len(value) > base64.StdEncoding.EncodedLen(SignatureMaxBytes) {
		return "", apperrors.Wrap(apperrors.ErrBadRequest, "Die Unterschrift fehlt oder ist zu groß. Bitte erneut unterschreiben.")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || len(raw) > SignatureMaxBytes || base64.StdEncoding.EncodeToString(raw) != value {
		return "", apperrors.Wrap(apperrors.ErrBadRequest, "Die Unterschrift ist ungültig. Bitte erneut unterschreiben.")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || format != "png" || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 || int64(config.Width)*int64(config.Height) > 16000000 {
		return "", apperrors.Wrap(apperrors.ErrBadRequest, "Das Bild der Unterschrift hat eine ungültige Größe. Bitte erneut unterschreiben.")
	}
	decoded, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil || format != "png" || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		return "", apperrors.Wrap(apperrors.ErrBadRequest, "Die Unterschrift ist beschädigt. Bitte erneut unterschreiben.")
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

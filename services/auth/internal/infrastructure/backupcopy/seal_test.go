package backupcopy

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"testing"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

const passphrase = "nur-ein-test-kennwort"

func sealed(t *testing.T, content []byte) []byte {
	t.Helper()
	reader, size, err := encrypt(passphrase, int64(len(content)), bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil || int64(len(data)) != size {
		t.Fatalf("announced %d, got %d bytes, %v", size, len(data), err)
	}
	return data
}

func opened(data []byte, passphrase string) ([]byte, error) {
	reader, err := decrypt(passphrase, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(reader)
}

func TestSealKeepsEverySize(t *testing.T) {
	for _, size := range []int{0, 1, blockSize - 1, blockSize, blockSize + 1, 2 * blockSize} {
		content := make([]byte, size)
		_, _ = rand.Read(content)
		data := sealed(t, content)
		if size > 32 && bytes.Contains(data, content[:32]) {
			t.Fatal("content is readable")
		}
		if got, err := opened(data, passphrase); err != nil || !bytes.Equal(got, content) {
			t.Fatalf("size %d: %d bytes, %v", size, len(got), err)
		}
	}
}

func TestSealNoticesEveryChange(t *testing.T) {
	content := make([]byte, 2*blockSize+10)
	data := sealed(t, content)
	header, block := len(sealMagic)+saltSize, blockSize+tagSize
	flipped := bytes.Clone(data)
	flipped[header+5] ^= 1
	swapped := bytes.Clone(data)
	copy(swapped[header:], data[header+block:header+2*block])
	copy(swapped[header+block:], data[header:header+block])
	for name, broken := range map[string][]byte{
		"changed": flipped, "swapped": swapped, "cut at block": data[:header+2*block], "cut inside block": data[:header+block+9],
		"extended": append(bytes.Clone(data), 1), "only header": data[:header], "empty": nil, "not encrypted": content[:100],
	} {
		if _, err := opened(broken, passphrase); !errors.Is(err, application.CopyWrongPassphrase) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := opened(data, passphrase+"x"); !errors.Is(err, application.CopyWrongPassphrase) {
		t.Errorf("wrong passphrase: %v", err)
	}
}

package backupcopy

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// Aufbau einer verschlüsselten Kopie: Kennung, 16 Byte Salz, dann Blöcke zu je 1 MiB mit
// AES-256-GCM. Der Zähler im Nonce und die Marke am letzten Block verhindern, dass Blöcke
// unbemerkt vertauscht, entfernt oder abgeschnitten werden.
const (
	sealMagic  = "CDBK1\n"
	saltSize   = 16
	blockSize  = 1 << 20
	tagSize    = 16
	iterations = 600_000
)

func sealKey(passphrase string, salt []byte) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, iterations, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func nonce(counter uint64, last bool) []byte {
	value := make([]byte, 12)
	binary.BigEndian.PutUint64(value[3:], counter)
	if last {
		value[11] = 1
	}
	return value
}

func encryptedSize(size int64) int64 {
	blocks := max(1, (size+blockSize-1)/blockSize)
	return int64(len(sealMagic)+saltSize) + size + blocks*tagSize
}

// encrypt liefert den verschlüsselten Strom und seine Länge. Close beendet ihn vorzeitig.
func encrypt(passphrase string, size int64, source io.Reader) (io.ReadCloser, int64, error) {
	header := append([]byte(sealMagic), make([]byte, saltSize)...)
	if _, err := io.ReadFull(rand.Reader, header[len(sealMagic):]); err != nil {
		return nil, 0, err
	}
	aead, err := sealKey(passphrase, header[len(sealMagic):])
	if err != nil {
		return nil, 0, err
	}
	reader, writer := io.Pipe()
	go func() {
		if _, err := writer.Write(header); err != nil {
			return
		}
		_ = writer.CloseWithError(blocks(source, blockSize, func(counter uint64, last bool, chunk []byte) error {
			_, err := writer.Write(aead.Seal(nil, nonce(counter, last), chunk, header))
			return err
		}))
	}()
	return reader, encryptedSize(size), nil
}

// decrypt prüft jeden Block, bevor sein Inhalt weitergegeben wird.
func decrypt(passphrase string, source io.Reader) (io.Reader, error) {
	header := make([]byte, len(sealMagic)+saltSize)
	if _, err := io.ReadFull(source, header); err != nil || !bytes.HasPrefix(header, []byte(sealMagic)) {
		return nil, application.CopyWrongPassphrase
	}
	aead, err := sealKey(passphrase, header[len(sealMagic):])
	if err != nil {
		return nil, err
	}
	return &opener{source: bufio.NewReader(source), aead: aead, header: header}, nil
}

type opener struct {
	source  *bufio.Reader
	aead    cipher.AEAD
	header  []byte
	counter uint64
	plain   []byte
	done    bool
}

func (o *opener) Read(p []byte) (int, error) {
	for len(o.plain) == 0 {
		if o.done {
			return 0, io.EOF
		}
		chunk := make([]byte, blockSize+tagSize)
		n, err := io.ReadFull(o.source, chunk)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			return 0, application.CopyWrongPassphrase
		}
		_, peek := o.source.Peek(1)
		o.done = errors.Is(peek, io.EOF)
		if o.plain, err = o.aead.Open(nil, nonce(o.counter, o.done), chunk[:n], o.header); err != nil {
			return 0, application.CopyWrongPassphrase
		}
		o.counter++
	}
	n := copy(p, o.plain)
	o.plain = o.plain[n:]
	return n, nil
}

// blocks zerlegt einen Strom und kennzeichnet den letzten Block, auch bei leerem Inhalt.
func blocks(source io.Reader, size int, handle func(counter uint64, last bool, chunk []byte) error) error {
	buffered := bufio.NewReader(source)
	chunk := make([]byte, size)
	for counter := uint64(0); ; counter++ {
		n, err := io.ReadFull(buffered, chunk)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		_, peek := buffered.Peek(1)
		if peek != nil && !errors.Is(peek, io.EOF) {
			return peek
		}
		last := peek != nil
		if err := handle(counter, last, chunk[:n]); err != nil || last {
			return err
		}
	}
}

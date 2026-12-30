// Package secret menyediakan enkripsi AES-256-GCM untuk kredensial (API key)
// yang disimpan di database. Kunci berasal dari APP_ENCRYPTION_KEY (64 hex /
// base64 32 byte) atau dibuat otomatis di data/master.key dengan izin 0600.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// EnvKey adalah nama environment variable kunci enkripsi.
const EnvKey = "APP_ENCRYPTION_KEY"

// ErrUnavailable dikembalikan bila kunci tidak tersedia.
var ErrUnavailable = errors.New("encryption key unavailable")

// Box mengenkripsi/mendekripsi nilai sensitif.
type Box struct {
	key []byte
}

// Load memuat kunci dari environment atau berkas fallback. Bila keduanya
// tidak ada, kunci acak dibuat bila allowGenerate true.
func Load(fallbackPath string, allowGenerate bool) (*Box, error) {
	var raw []byte
	if v := strings.TrimSpace(os.Getenv(EnvKey)); v != "" {
		k, err := parseKey(v)
		if err != nil {
			return nil, fmt.Errorf("APP_ENCRYPTION_KEY: %w", err)
		}
		raw = k
	} else if data, err := os.ReadFile(fallbackPath); err == nil {
		k, err := parseKey(strings.TrimSpace(string(data)))
		if err != nil {
			return nil, fmt.Errorf("kunci di %s: %w", fallbackPath, err)
		}
		raw = k
	} else if allowGenerate {
		k := make([]byte, 32)
		if _, err := rand.Read(k); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(fallbackPath), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(fallbackPath, []byte(hex.EncodeToString(k)+"\n"), 0o600); err != nil {
			return nil, err
		}
		raw = k
	} else {
		return nil, ErrUnavailable
	}
	return &Box{key: raw}, nil
}

func parseKey(v string) ([]byte, error) {
	v = strings.TrimSpace(v)
	if b, err := hex.DecodeString(v); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(v); err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, errors.New("harus 32 byte (64 karakter hex atau base64)")
}

// Available melaporkan apakah kunci tersedia.
func (b *Box) Available() bool { return b != nil && len(b.key) == 32 }

// Encrypt menghasilkan ciphertext base64url "v1:nonce:ct". Nilai kosong
// dikembalikan apa adanya (tidak ada rahasia).
func (b *Box) Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if !b.Available() {
		return "", ErrUnavailable
	}
	block, err := aes.NewCipher(b.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, []byte(plain), nil)
	return "v1:" + base64.RawURLEncoding.EncodeToString(nonce) + ":" + base64.RawURLEncoding.EncodeToString(ct), nil
}

// Decrypt membuka ciphertext hasil Encrypt.
func (b *Box) Decrypt(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	if !b.Available() {
		return "", ErrUnavailable
	}
	parts := strings.Split(enc, ":")
	if len(parts) != 3 || parts[0] != "v1" {
		return "", errors.New("format ciphertext tidak dikenal")
	}
	nonce, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	ct, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(b.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

// Mask menampilkan petunjuk API key tanpa membocorkan nilainya.
func Mask(plain string) string {
	if plain == "" {
		return ""
	}
	n := len(plain)
	if n <= 8 {
		return strings.Repeat("•", n)
	}
	return plain[:4] + strings.Repeat("•", 6) + plain[n-4:]
}

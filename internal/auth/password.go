// Package auth menyediakan hashing password dan manajemen sesi dasar.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// HashPassword menghasilkan hash bcrypt dengan cost default.
func HashPassword(plain string) (string, error) {
	if len(plain) < 8 {
		return "", errors.New("password minimal 8 karakter")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	return string(b), err
}

// CheckPassword mencocokkan password dengan hash.
func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// NewToken menghasilkan token acak 32 byte heksadesimal.
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// HashToken mengubah token menjadi hash SHA-256 untuk disimpan di database.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NormalizeUsername memangkas dan menormalkan nama pengguna.
func NormalizeUsername(u string) string { return strings.TrimSpace(strings.ToLower(u)) }

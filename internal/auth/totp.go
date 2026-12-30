package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP adalah implementasi HOTP/TOTP (RFC 6238) berbasis SHA-1 6 digit.
type TOTP struct {
	Secret string
	Period uint64
	Digits int
}

// NewTOTP membuat secret acak base32 (160 bit) untuk 2FA.
func NewTOTP() (*TOTP, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return &TOTP{Secret: base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), Period: 30, Digits: 6}, nil
}

// Code menghasilkan kode TOTP untuk waktu t.
func (t *TOTP) Code(at time.Time) (string, error) {
	counter := uint64(at.Unix()) / t.Period
	return t.hotp(counter)
}

func (t *TOTP) hotp(counter uint64) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(t.Secret)))
	if err != nil {
		key, err = base32.StdEncoding.DecodeString(strings.ToUpper(strings.TrimSpace(t.Secret)))
		if err != nil {
			return "", fmt.Errorf("secret 2FA tidak valid: %w", err)
		}
	}
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset]&0x7f) << 24) | (uint32(sum[offset+1]) << 16) | (uint32(sum[offset+2]) << 8) | uint32(sum[offset+3])
	mod := uint32(1)
	for i := 0; i < t.Digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", t.Digits, code%mod), nil
}

// Validate memeriksa kode dengan toleransi satu langkah waktu ke belakang dan
// depan (±30 detik) untuk mengakomodasi selisih jam.
func (t *TOTP) Validate(code string, now time.Time) bool {
	code = strings.TrimSpace(code)
	if len(code) != t.Digits {
		return false
	}
	for _, delta := range []int64{-1, 0, 1} {
		at := time.Unix(now.Unix()+delta*int64(t.Period), 0)
		want, err := t.Code(at)
		if err != nil {
			return false
		}
		if hmac.Equal([]byte(want), []byte(code)) {
			return true
		}
	}
	return false
}

// ProvisioningURI membuat URL otpauth:// untuk QR code aplikasi autentikator.
func (t *TOTP) ProvisioningURI(issuer, account string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", t.Secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(t.Digits))
	q.Set("period", fmt.Sprint(t.Period))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

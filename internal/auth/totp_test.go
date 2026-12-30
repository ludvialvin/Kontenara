package auth

import (
	"strings"
	"testing"
	"time"
)

func TestTOTPRoundTrip(t *testing.T) {
	totp, err := NewTOTP()
	if err != nil {
		t.Fatalf("new totp: %v", err)
	}
	now := time.Unix(1_700_000_000, 0)
	code, err := totp.Code(now)
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	if len(code) != 6 {
		t.Fatalf("code length = %d, want 6", len(code))
	}
	if !totp.Validate(code, now) {
		t.Fatal("current code should validate")
	}
	if totp.Validate(code, now.Add(5*time.Minute)) {
		t.Fatal("code should not validate far in the future")
	}
	if !totp.Validate(code, now.Add(30*time.Second)) {
		t.Fatal("code should validate within one step window")
	}
	if totp.Validate("000000", now) && code != "000000" {
		t.Fatal("wrong code must not validate")
	}
}

func TestTOTPKnownVector(t *testing.T) {
	// RFC 6238 test secret ("12345678901234567890" in base32).
	totp := &TOTP{Secret: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", Period: 30, Digits: 8}
	code, err := totp.Code(time.Unix(59, 0))
	if err != nil {
		t.Fatalf("code: %v", err)
	}
	if code != "94287082" {
		t.Fatalf("known vector = %s, want 94287082", code)
	}
}

func TestProvisioningURI(t *testing.T) {
	totp := &TOTP{Secret: "JBSWY3DPEHPK3PXP", Period: 30, Digits: 6}
	uri := totp.ProvisioningURI("Kontenara", "admin")
	if !strings.HasPrefix(uri, "otpauth://totp/") {
		t.Fatalf("unexpected uri: %s", uri)
	}
	for _, part := range []string{"secret=JBSWY3DPEHPK3PXP", "issuer=Kontenara", "period=30", "digits=6"} {
		if !strings.Contains(uri, part) {
			t.Errorf("uri missing %q: %s", part, uri)
		}
	}
}

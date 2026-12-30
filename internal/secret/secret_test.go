package secret

import (
	"strings"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	box, err := Load(t.TempDir()+"/master.key", true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !box.Available() {
		t.Fatal("box should be available")
	}
	plain := "sk-test-1234567890"
	enc, err := box.Encrypt(plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if strings.Contains(enc, plain) {
		t.Fatal("ciphertext must not contain plaintext")
	}
	if !strings.HasPrefix(enc, "v1:") {
		t.Fatalf("unexpected ciphertext format: %s", enc)
	}
	got, err := box.Decrypt(enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if got != plain {
		t.Fatalf("round trip mismatch: %q != %q", got, plain)
	}
}

func TestEncryptEmpty(t *testing.T) {
	box, _ := Load(t.TempDir()+"/master.key", true)
	enc, err := box.Encrypt("")
	if err != nil || enc != "" {
		t.Fatalf("empty value should stay empty, got %q err %v", enc, err)
	}
}

func TestDecryptRejectsTampered(t *testing.T) {
	box, _ := Load(t.TempDir()+"/master.key", true)
	enc, _ := box.Encrypt("secret")
	parts := strings.Split(enc, ":")
	parts[2] = parts[2][:len(parts[2])-2] + "AA"
	if _, err := box.Decrypt(strings.Join(parts, ":")); err == nil {
		t.Fatal("tampered ciphertext should fail")
	}
}

func TestMask(t *testing.T) {
	if got := Mask("sk-abcdefgh1234"); got != "sk-a••••••1234" {
		t.Fatalf("unexpected mask: %s", got)
	}
	if got := Mask("short"); got != "•••••" {
		t.Fatalf("short mask: %s", got)
	}
}

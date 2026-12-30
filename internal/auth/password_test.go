package auth

import "testing"

func TestHashAndCheckPassword(t *testing.T) {
	hash, err := HashPassword("admin12345")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !CheckPassword(hash, "admin12345") {
		t.Fatal("password should match")
	}
	if CheckPassword(hash, "wrong-password") {
		t.Fatal("wrong password must not match")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short password should be rejected")
	}
}

func TestTokenRoundTrip(t *testing.T) {
	tok := NewToken()
	if len(tok) != 64 {
		t.Fatalf("token length = %d, want 64", len(tok))
	}
	if HashToken(tok) == tok {
		t.Fatal("hash must differ from token")
	}
	if HashToken(tok) != HashToken(tok) {
		t.Fatal("hash must be deterministic")
	}
}

package config

import (
	"strings"
	"testing"
)

func TestDefaults(t *testing.T) {
	// Kosongkan environment yang relevan agar bawaan yang diuji.
	for _, k := range []string{"ADDR", "DB_HOST", "DB_PORT", "DB_NAME", "DB_USER", "DB_PASSWORD",
		"UPLOAD_DIR", "COOKIE_SECURE", "MAX_UPLOAD_MB", "OLLAMA_URL"} {
		t.Setenv(k, "")
	}
	c := Load(nil)
	if c.Addr != ":8080" || c.DBHost != "mysql81" || c.DBPort != "3306" ||
		c.DBName != DefaultName || c.DBUser != "root" || c.DBPassword != "mysql" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.UploadDir != "uploads" || c.MaxUploadMB != 64 || c.CookieSecure {
		t.Fatalf("unexpected upload/cookie defaults: %+v", c)
	}
	if c.OllamaURL != "http://localhost:11434" {
		t.Fatalf("ollama default = %q", c.OllamaURL)
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("ADDR", ":9999")
	t.Setenv("DB_HOST", "db.internal")
	t.Setenv("DB_PORT", "3307")
	t.Setenv("DB_NAME", "mydb")
	t.Setenv("DB_USER", "app")
	t.Setenv("DB_PASSWORD", "s3cret")
	t.Setenv("UPLOAD_DIR", "/var/media")
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("MAX_UPLOAD_MB", "128")
	t.Setenv("APP_ENCRYPTION_KEY", "key-abc")
	t.Setenv("APP_SESSION_KEY", "sess-xyz")

	c := Load(nil)
	if c.Addr != ":9999" || c.DBHost != "db.internal" || c.DBPort != "3307" ||
		c.DBName != "mydb" || c.DBUser != "app" || c.DBPassword != "s3cret" {
		t.Fatalf("env not applied: %+v", c)
	}
	if c.UploadDir != "/var/media" || !c.CookieSecure || c.MaxUploadMB != 128 {
		t.Fatalf("env upload/cookie not applied: %+v", c)
	}
	if c.EncryptionKey != "key-abc" || c.SessionSecret != "sess-xyz" {
		t.Fatalf("secrets not applied: %q / %q", c.EncryptionKey, c.SessionSecret)
	}
}

func TestFlagsOverrideEnv(t *testing.T) {
	t.Setenv("ADDR", ":1111")
	t.Setenv("DB_HOST", "envhost")
	c := Load([]string{"-addr", ":2222", "-db-host", "flaghost"})
	if c.Addr != ":2222" {
		t.Fatalf("flag should win over env: %q", c.Addr)
	}
	if c.DBHost != "flaghost" {
		t.Fatalf("flag db-host: %q", c.DBHost)
	}
}

func TestInvalidMaxUploadFallsBack(t *testing.T) {
	for _, v := range []string{"abc", "-5", "0", " "} {
		t.Setenv("MAX_UPLOAD_MB", v)
		if got := Load(nil).MaxUploadMB; got != 64 {
			t.Errorf("MAX_UPLOAD_MB=%q gave %d, want 64", v, got)
		}
	}
}

func TestDSN(t *testing.T) {
	c := &Config{DBUser: "root", DBPassword: "pw", DBHost: "h", DBPort: "3306", DBName: "db"}
	dsn := c.DSN()
	for _, want := range []string{"root:pw@tcp(h:3306)/db", "parseTime=true", "charset=utf8mb4"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("DSN missing %q: %s", want, dsn)
		}
	}
	if noDB := c.DSNNoDB(); !strings.Contains(noDB, "tcp(h:3306)/?") {
		t.Errorf("DSNNoDB should have empty database path: %s", noDB)
	}
}

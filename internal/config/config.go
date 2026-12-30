// Package config memuat konfigurasi aplikasi dari environment dan flag.
package config

import (
	"flag"
	"os"
	"strconv"
	"strings"
)

// Config menampung seluruh setelan runtime.
type Config struct {
	Addr          string
	DBHost        string
	DBPort        string
	DBName        string
	DBUser        string
	DBPassword    string
	EncryptionKey string
	SessionSecret string
	UploadDir     string
	CookieSecure  bool
	MaxUploadMB   int
	OllamaURL     string
}

// DefaultName adalah nama database bawaan aplikasi.
const DefaultName = "kontenara"

// Load membaca konfigurasi dari flag lalu environment.
func Load(args []string) *Config {
	c := &Config{}
	fs := flag.NewFlagSet("kontenara", flag.ContinueOnError)
	fs.StringVar(&c.Addr, "addr", env("ADDR", ":8080"), "alamat listen HTTP (mis. :8080)")
	fs.StringVar(&c.DBHost, "db-host", env("DB_HOST", "mysql81"), "host MySQL")
	fs.StringVar(&c.DBPort, "db-port", env("DB_PORT", "3306"), "port MySQL")
	fs.StringVar(&c.DBName, "db-name", env("DB_NAME", DefaultName), "nama database")
	fs.StringVar(&c.DBUser, "db-user", env("DB_USER", "root"), "user MySQL")
	fs.StringVar(&c.DBPassword, "db-password", env("DB_PASSWORD", "mysql"), "password MySQL")
	fs.StringVar(&c.UploadDir, "uploads", env("UPLOAD_DIR", "uploads"), "direktori berkas hasil generate")
	fs.BoolVar(&c.CookieSecure, "secure-cookies", envBool("COOKIE_SECURE", false), "wajibkan HTTPS untuk cookie sesi")
	fs.IntVar(&c.MaxUploadMB, "max-upload-mb", envInt("MAX_UPLOAD_MB", 64), "batas ukuran berkas unggahan (MB)")
	_ = fs.Parse(args)

	c.EncryptionKey = os.Getenv("APP_ENCRYPTION_KEY")
	c.SessionSecret = os.Getenv("APP_SESSION_KEY")
	c.OllamaURL = env("OLLAMA_URL", "http://localhost:11434")
	if c.MaxUploadMB <= 0 {
		c.MaxUploadMB = 64
	}
	return c
}

// LegacyDBName adalah nama database bawaan versi sebelumnya. Bila database
// baru belum ada tetapi database lama ada, aplikasi memakai yang lama agar
// data (admin, konten, provider) tidak "hilang".
const LegacyDBName = "contentgen"

// DSN mengembalikan connection string MySQL.
func (c *Config) DSN() string {
	return c.DSNWithName(c.DBName)
}

// DSNWithName mengembalikan connection string untuk nama database tertentu.
func (c *Config) DSNWithName(name string) string {
	return c.DBUser + ":" + c.DBPassword + "@tcp(" + c.DBHost + ":" + c.DBPort + ")/" + name + "?parseTime=true&charset=utf8mb4&collation=utf8mb4_unicode_ci&timeout=8s"
}

// DSNNoDB mengembalikan connection string tanpa nama database untuk membuat database.
func (c *Config) DSNNoDB() string {
	return c.DBUser + ":" + c.DBPassword + "@tcp(" + c.DBHost + ":" + c.DBPort + ")/?parseTime=true&timeout=8s"
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// envInt membaca bilangan bulat dari environment dengan validasi batas.
func envInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func envBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// Package database mengelola koneksi MySQL, migrasi skema, dan repository.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// DB membungkus *sql.DB.
type DB struct {
	*sql.DB
}

// Open membuka koneksi ke MySQL dan memastikan database ada. Mengembalikan DB
// dengan nama database efektif (lihat OpenNamed).
//
// Kompatibilitas: bila DB_NAME masih bawaan ("kontenara") dan database baru
// belum ada tetapi database lama "contentgen" ada, aplikasi memakai database
// lama agar data sebelumnya tetap terpakai. Semantik ini hanya berlaku untuk
// nama bawaan; nama eksplisit selalu dipakai apa adanya.
func Open(ctx context.Context, dsn, dsnNoDB, dbName string) (*DB, error) {
	return openWith(ctx, func(name string) string { return dsn }, dsnNoDB, dbName)
}

// OpenIn seperti Open tetapi membangun DSN dari nama database efektif.
func OpenIn(ctx context.Context, dsnFor func(name string) string, dsnNoDB, dbName string) (*DB, error) {
	return openWith(ctx, dsnFor, dsnNoDB, dbName)
}

func openWith(ctx context.Context, dsnFor func(string) string, dsnNoDB, dbName string) (*DB, error) {
	name := dbName
	if dbName == DefaultConfigDBName {
		exists, err := databaseExists(ctx, dsnNoDB, dbName)
		if err != nil {
			return nil, fmt.Errorf("memeriksa database: %w", err)
		}
		if !exists {
			legacy, err := databaseExists(ctx, dsnNoDB, LegacyConfigDBName)
			if err != nil {
				return nil, fmt.Errorf("memeriksa database lama: %w", err)
			}
			if legacy {
				// Salin isi database lama ke database baru agar tetap konsisten
				// dengan nama baru, lalu pakai database baru.
				if err := cloneDatabase(ctx, dsnNoDB, LegacyConfigDBName, dbName); err != nil {
					return nil, fmt.Errorf("menyalin database lama: %w", err)
				}
			}
		}
	}
	if err := ensureDatabase(ctx, dsnNoDB, name); err != nil {
		return nil, fmt.Errorf("memastikan database: %w", err)
	}
	conn, err := sql.Open("mysql", dsnFor(name))
	if err != nil {
		return nil, err
	}
	conn.SetConnMaxLifetime(3 * time.Minute)
	conn.SetMaxOpenConns(15)
	conn.SetMaxIdleConns(5)
	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("koneksi MySQL gagal: %w", err)
	}
	return &DB{conn}, nil
}

// DefaultConfigDBName dan LegacyConfigDBName diisi oleh main melalui SetNamaDB
// agar paket database tidak bergantung pada paket config.
var (
	DefaultConfigDBName = "kontenara"
	LegacyConfigDBName  = "contentgen"
)

// SetNamaDB mengatur nama database bawaan dan nama lama untuk migrasi.
func SetNamaDB(current, legacy string) {
	if current != "" {
		DefaultConfigDBName = current
	}
	if legacy != "" {
		LegacyConfigDBName = legacy
	}
}

func databaseExists(ctx context.Context, dsnNoDB, name string) (bool, error) {
	conn, err := sql.Open("mysql", dsnNoDB)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	var n int
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?", name).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// cloneDatabase menyalin seluruh tabel dari database lama ke database baru
// (CREATE TABLE ... LIKE + INSERT SELECT). Idempoten: hanya dijalankan saat
// database tujuan belum ada.
func cloneDatabase(ctx context.Context, dsnNoDB, from, to string) error {
	conn, err := sql.Open("mysql", dsnNoDB)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS `"+to+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		return err
	}
	rows, err := conn.QueryContext(ctx, "SHOW TABLES FROM `"+from+"`")
	if err != nil {
		return err
	}
	var tables []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return err
		}
		tables = append(tables, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range tables {
		if _, err := conn.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS `"+to+"`.`"+t+"` LIKE `"+from+"`.`"+t+"`"); err != nil {
			return err
		}
		// Salin data hanya bila tabel tujuan kosong agar tidak menduplikasi.
		var n int
		if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM `"+to+"`.`"+t+"`").Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO `"+to+"`.`"+t+"` SELECT * FROM `"+from+"`.`"+t+"`"); err != nil {
			return err
		}
	}
	return nil
}

func ensureDatabase(ctx context.Context, dsnNoDB, name string) error {
	conn, err := sql.Open("mysql", dsnNoDB)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.PingContext(ctx); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS `"+name+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	return err
}

// schema berisi pernyataan DDL idempoten (CREATE TABLE IF NOT EXISTS).
const schema = `
CREATE TABLE IF NOT EXISTS users (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  username VARCHAR(80) NOT NULL UNIQUE,
  password_hash VARCHAR(255) NOT NULL,
  role VARCHAR(16) NOT NULL DEFAULT 'editor',
  enabled TINYINT(1) NOT NULL DEFAULT 1,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS admins (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  username VARCHAR(80) NOT NULL UNIQUE,
  password_hash VARCHAR(255) NOT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS sessions (
  token_hash CHAR(64) NOT NULL PRIMARY KEY,
  admin_id BIGINT UNSIGNED NOT NULL,
  csrf_token VARCHAR(80) NOT NULL,
  expires_at DATETIME NOT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  ip VARCHAR(64) NOT NULL DEFAULT '',
  user_agent VARCHAR(255) NOT NULL DEFAULT '',
  CONSTRAINT fk_sessions_admin FOREIGN KEY (admin_id) REFERENCES users(id) ON DELETE CASCADE,
  KEY idx_sessions_expires (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS providers (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(120) NOT NULL,
  kind VARCHAR(16) NOT NULL,
  base_url VARCHAR(512) NOT NULL,
  api_key_cipher TEXT NOT NULL,
  api_key_hint VARCHAR(64) NOT NULL DEFAULT '',
  model VARCHAR(160) NOT NULL DEFAULT '',
  mode VARCHAR(16) NOT NULL DEFAULT 'cloud',
  enabled TINYINT(1) NOT NULL DEFAULT 1,
  settings_json TEXT NOT NULL DEFAULT (''),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  KEY idx_providers_kind (kind),
  KEY idx_providers_enabled (enabled)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS contents (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  kind VARCHAR(16) NOT NULL,
  title VARCHAR(255) NOT NULL,
  prompt TEXT NOT NULL DEFAULT (''),
  format VARCHAR(40) NOT NULL DEFAULT '',
  language VARCHAR(8) NOT NULL DEFAULT 'en',
  tone VARCHAR(40) NOT NULL DEFAULT '',
  body LONGTEXT NOT NULL,
  word_count INT NOT NULL DEFAULT 0,
  provider_id BIGINT UNSIGNED NULL,
  provider_name VARCHAR(120) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'draft',
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  KEY idx_contents_kind (kind),
  KEY idx_contents_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS assets (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  kind VARCHAR(16) NOT NULL,
  title VARCHAR(255) NOT NULL,
  prompt TEXT NOT NULL DEFAULT (''),
  provider_id BIGINT UNSIGNED NULL,
  provider_name VARCHAR(120) NOT NULL DEFAULT '',
  model VARCHAR(160) NOT NULL DEFAULT '',
  file_path VARCHAR(512) NOT NULL DEFAULT '',
  mime_type VARCHAR(80) NOT NULL DEFAULT '',
  file_size BIGINT NOT NULL DEFAULT 0,
  duration_seconds INT NOT NULL DEFAULT 0,
  meta_json TEXT NOT NULL DEFAULT (''),
  status VARCHAR(16) NOT NULL DEFAULT 'ready',
  error_message TEXT NOT NULL DEFAULT (''),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  KEY idx_assets_kind (kind),
  KEY idx_assets_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS jobs (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  kind VARCHAR(16) NOT NULL,
  title VARCHAR(255) NOT NULL,
  prompt TEXT NOT NULL DEFAULT (''),
  provider_id BIGINT UNSIGNED NULL,
  provider_name VARCHAR(120) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'queued',
  result_id BIGINT UNSIGNED NULL,
  error_message TEXT NOT NULL DEFAULT (''),
  params_json TEXT NOT NULL DEFAULT (''),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  started_at DATETIME NULL,
  finished_at DATETIME NULL,
  KEY idx_jobs_status (status),
  KEY idx_jobs_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS settings (
  k VARCHAR(80) NOT NULL PRIMARY KEY,
  v TEXT NOT NULL,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS activity_log (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  action VARCHAR(60) NOT NULL,
  detail VARCHAR(500) NOT NULL DEFAULT '',
  username VARCHAR(80) NOT NULL DEFAULT '',
  ip VARCHAR(64) NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY idx_activity_created (created_at),
  KEY idx_activity_action (action)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS password_resets (
  token_hash CHAR(64) NOT NULL PRIMARY KEY,
  user_id BIGINT UNSIGNED NOT NULL,
  expires_at DATETIME NOT NULL,
  used_at DATETIME NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  CONSTRAINT fk_reset_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  KEY idx_reset_expires (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS user_usage (
  user_id BIGINT UNSIGNED NOT NULL,
  period VARCHAR(7) NOT NULL,
  calls INT NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, period),
  CONSTRAINT fk_usage_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS usage_ledger (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  kind VARCHAR(16) NOT NULL,
  action VARCHAR(32) NOT NULL,
  provider_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
  provider_name VARCHAR(120) NOT NULL DEFAULT '',
  model VARCHAR(160) NOT NULL DEFAULT '',
  tokens BIGINT NOT NULL DEFAULT 0,
  cost_usd DECIMAL(12,6) NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY idx_ledger_created (created_at),
  KEY idx_ledger_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS published_posts (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  schedule_id BIGINT UNSIGNED NOT NULL,
  content_id BIGINT UNSIGNED NOT NULL,
  target_url VARCHAR(512) NOT NULL DEFAULT '',
  status_code INT NOT NULL DEFAULT 0,
  response TEXT NOT NULL DEFAULT (''),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY idx_pub_schedule (schedule_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
`

// Migrate menjalankan seluruh DDL skema lalu memastikan default kolom TEXT
// yang dibuat oleh versi skema lebih awal ikut diperbaiki (idempoten).
func (db *DB) Migrate(ctx context.Context) error {
	for _, stmt := range splitStatements(schema) {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrasi: %w", err)
		}
	}
	if err := db.ensureTextDefaults(ctx); err != nil {
		return err
	}
	return db.migrateV2(ctx)
}

// ensureTextDefaults mengubah kolom TEXT NOT NULL tanpa default menjadi
// DEFAULT (”) agar INSERT parsial tidak gagal di MySQL strict mode.
func (db *DB) ensureTextDefaults(ctx context.Context) error {
	tables := []struct {
		table string
		cols  []string
	}{
		{"providers", []string{"settings_json"}},
		{"contents", []string{"prompt", "body"}},
		{"assets", []string{"prompt", "meta_json", "error_message"}},
		{"jobs", []string{"prompt", "error_message", "params_json"}},
		{"settings", []string{"v"}},
	}
	for _, t := range tables {
		for _, col := range t.cols {
			var defaultVal sql.NullString
			err := db.QueryRowContext(ctx,
				"SELECT COLUMN_DEFAULT FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?",
				t.table, col).Scan(&defaultVal)
			if err != nil {
				return fmt.Errorf("cek kolom %s.%s: %w", t.table, col, err)
			}
			if defaultVal.Valid {
				continue
			}
			typeName := "TEXT"
			if col == "body" {
				typeName = "LONGTEXT"
			}
			stmt := fmt.Sprintf("ALTER TABLE `%s` MODIFY COLUMN `%s` %s NOT NULL DEFAULT ('')", t.table, col, typeName)
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("ubah kolom %s.%s: %w", t.table, col, err)
			}
		}
	}
	return nil
}

func splitStatements(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ";") {
		if stmt := strings.TrimSpace(part); stmt != "" {
			out = append(out, stmt)
		}
	}
	return out
}

package database

import (
	"context"
	"database/sql"
	"fmt"
)

// addColumns adalah daftar kolom yang ditambahkan pada v2. Setiap entri
// ditambahkan hanya bila kolom belum ada (idempoten).
var addColumns = []struct {
	table  string
	column string
	ddl    string
}{
	{"users", "two_factor_secret", "VARCHAR(255) NOT NULL DEFAULT ''"},
	{"users", "two_factor_enabled", "TINYINT(1) NOT NULL DEFAULT 0"},
	{"users", "quota_calls", "INT NOT NULL DEFAULT 0"},
	{"users", "quota_period", "VARCHAR(7) NOT NULL DEFAULT ''"},
	{"users", "token_version", "INT NOT NULL DEFAULT 0"},
	{"contents", "template", "VARCHAR(60) NOT NULL DEFAULT ''"},
	{"contents", "meta_title", "VARCHAR(300) NOT NULL DEFAULT ''"},
	{"contents", "meta_description", "VARCHAR(500) NOT NULL DEFAULT ''"},
	{"contents", "keywords", "VARCHAR(500) NOT NULL DEFAULT ''"},
	{"contents", "tags_json", "TEXT NOT NULL DEFAULT ('')"},
	{"contents", "folder", "VARCHAR(80) NOT NULL DEFAULT ''"},
	{"contents", "user_id", "BIGINT UNSIGNED NOT NULL DEFAULT 0"},
	{"assets", "tags_json", "TEXT NOT NULL DEFAULT ('')"},
	{"assets", "folder", "VARCHAR(80) NOT NULL DEFAULT ''"},
	{"assets", "user_id", "BIGINT UNSIGNED NOT NULL DEFAULT 0"},
	{"assets", "reference_image", "VARCHAR(512) NOT NULL DEFAULT ''"},
	{"providers", "price_json", "TEXT NOT NULL DEFAULT ('')"},
	{"providers", "timeout_seconds", "INT NOT NULL DEFAULT 120"},
	{"providers", "max_retries", "INT NOT NULL DEFAULT 0"},
	{"jobs", "progress", "INT NOT NULL DEFAULT 0"},
	{"jobs", "cost_usd", "DECIMAL(12,6) NOT NULL DEFAULT 0"},
	{"jobs", "tokens", "BIGINT NOT NULL DEFAULT 0"},
	{"jobs", "remote_id", "VARCHAR(160) NOT NULL DEFAULT ''"},
	{"jobs", "provider_format", "VARCHAR(32) NOT NULL DEFAULT ''"},
	{"jobs", "model", "VARCHAR(160) NOT NULL DEFAULT ''"},
	{"jobs", "user_id", "BIGINT UNSIGNED NOT NULL DEFAULT 0"},
	{"jobs", "scheduled_at", "DATETIME NULL"},
	{"jobs", "publish_url", "VARCHAR(512) NOT NULL DEFAULT ''"},
	{"jobs", "publish_headers", "TEXT NOT NULL DEFAULT ('')"},
	{"jobs", "published_at", "DATETIME NULL"},
	{"jobs", "publish_status", "VARCHAR(24) NOT NULL DEFAULT ''"},
	{"jobs", "retry_count", "INT NOT NULL DEFAULT 0"},
	// Activity log mendapat kolom audit (user & IP) pada v2. Kolom ini juga ada
	// di DDL CREATE TABLE; entri di sini memastikan database lama ikut ter-upgrade.
	{"activity_log", "username", "VARCHAR(80) NOT NULL DEFAULT ''"},
	{"activity_log", "ip", "VARCHAR(64) NOT NULL DEFAULT ''"},
}

// addIndexes adalah indeks yang ditambahkan pada v2.
var addIndexes = []struct {
	table string
	name  string
	ddl   string
}{
	{"activity_log", "idx_activity_action", "KEY idx_activity_action (action)"},
	{"users", "idx_users_role", "KEY idx_users_role (role)"},
	{"usage_ledger", "idx_ledger_user", "KEY idx_ledger_user (user_id)"},
}

// ensureIndex menambahkan indeks bila belum ada.
func (db *DB) ensureIndex(ctx context.Context, table, name, ddl string) error {
	var n int
	err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?",
		table, name).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE `%s` ADD %s", table, ddl)); err != nil {
		return fmt.Errorf("tambah indeks %s.%s: %w", table, name, err)
	}
	return nil
}

// migrateV2 menambahkan kolom/tabel baru dan menyalin akun admins lama ke users.
func (db *DB) migrateV2(ctx context.Context) error {
	for _, c := range addColumns {
		exists, err := db.columnExists(ctx, c.table, c.column)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		stmt := fmt.Sprintf("ALTER TABLE `%s` ADD COLUMN `%s` %s", c.table, c.column, c.ddl)
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("tambah kolom %s.%s: %w", c.table, c.column, err)
		}
	}
	// Indeks yang ditambahkan pada v2 (CREATE INDEX gagal bila sudah ada di
	// MySQL, jadi keberadaannya diperiksa lebih dulu).
	for _, idx := range addIndexes {
		if err := db.ensureIndex(ctx, idx.table, idx.name, idx.ddl); err != nil {
			return err
		}
	}
	// Pindahkan foreign key sessions.admin_id dari admins ke users agar
	// pengguna non-admin (tabel users) dapat memiliki sesi.
	if err := db.moveSessionForeignKey(ctx); err != nil {
		return err
	}
	// Salin akun admin lama ke tabel users bila belum ada.
	var users int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&users); err != nil {
		return err
	}
	if users == 0 {
		if _, err := db.ExecContext(ctx, `INSERT INTO users (id, username, password_hash, role, enabled) SELECT id, username, password_hash, 'admin', 1 FROM admins`); err != nil {
			return fmt.Errorf("salin admin ke users: %w", err)
		}
	}
	return nil
}

func (db *DB) columnExists(ctx context.Context, table, column string) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?",
		table, column).Scan(&n)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	return n > 0, nil
}

// moveSessionForeignKey memastikan sessions.admin_id mereferensikan users(id).
func (db *DB) moveSessionForeignKey(ctx context.Context) error {
	var refTable string
	err := db.QueryRowContext(ctx, `
		SELECT k.REFERENCED_TABLE_NAME
		FROM information_schema.KEY_COLUMN_USAGE k
		WHERE k.TABLE_SCHEMA = DATABASE() AND k.TABLE_NAME = 'sessions'
		  AND k.COLUMN_NAME = 'admin_id' AND k.REFERENCED_TABLE_NAME IS NOT NULL
		LIMIT 1`).Scan(&refTable)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if refTable == "users" {
		return nil
	}
	// Cari nama constraint lalu hapus.
	var constraint string
	err = db.QueryRowContext(ctx, `
		SELECT k.CONSTRAINT_NAME
		FROM information_schema.KEY_COLUMN_USAGE k
		WHERE k.TABLE_SCHEMA = DATABASE() AND k.TABLE_NAME = 'sessions'
		  AND k.COLUMN_NAME = 'admin_id' AND k.REFERENCED_TABLE_NAME = ?
		LIMIT 1`, refTable).Scan(&constraint)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	// Hapus sesi yatim sebelum menambah ulang foreign key.
	if _, err := db.ExecContext(ctx, "DELETE FROM sessions WHERE admin_id NOT IN (SELECT id FROM users)"); err != nil {
		return err
	}
	if constraint != "" {
		if _, err := db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE sessions DROP FOREIGN KEY `%s`", constraint)); err != nil {
			return fmt.Errorf("hapus foreign key sesi: %w", err)
		}
	}
	if _, err := db.ExecContext(ctx, "ALTER TABLE sessions ADD CONSTRAINT fk_sessions_user FOREIGN KEY (admin_id) REFERENCES users(id) ON DELETE CASCADE"); err != nil {
		return fmt.Errorf("tambah foreign key sesi: %w", err)
	}
	return nil
}

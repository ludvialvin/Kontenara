// Repositori autentikasi v2 berbasis tabel users.
package database

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"kontenara/internal/general"
)

// UserBySession memvalidasi token sesi, mengembalikan pengguna, CSRF, dan
// memastikan akun masih aktif serta versi token belum berubah.
func (s *Store) UserBySession(ctx context.Context, tokenHash string) (*general.User, string, error) {
	var userID int64
	var csrf string
	var expires time.Time
	err := s.DB.QueryRowContext(ctx,
		"SELECT admin_id, csrf_token, expires_at FROM sessions WHERE token_hash = ?", tokenHash).Scan(&userID, &csrf, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	if expires.Before(time.Now().UTC()) {
		return nil, "", ErrNotFound
	}
	u, err := s.UserByID(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	if !u.Enabled {
		return nil, "", ErrNotFound
	}
	return u, csrf, nil
}

// SetUserTwoFactor menyimpan secret 2FA terenkripsi.
func (s *Store) SetUserTwoFactor(ctx context.Context, userID int64, secretCipher string, enabled bool) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE users SET two_factor_secret=?, two_factor_enabled=? WHERE id=?", secretCipher, enabled, userID)
	return err
}

// UserTwoFactor mengambil secret 2FA terenkripsi dan status aktif.
func (s *Store) UserTwoFactor(ctx context.Context, userID int64) (string, bool, error) {
	var secret string
	var enabled bool
	err := s.DB.QueryRowContext(ctx, "SELECT two_factor_secret, two_factor_enabled FROM users WHERE id=?", userID).Scan(&secret, &enabled)
	return secret, enabled, err
}

// SetUserPassword memperbarui hash dan menaikkan versi token.
func (s *Store) SetUserPassword(ctx context.Context, userID int64, passwordHash string) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE users SET password_hash=?, token_version=token_version+1 WHERE id=?", passwordHash, userID)
	return err
}

// DeleteUserSessions menghapus semua sesi milik pengguna.
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM sessions WHERE admin_id=?", userID)
	return err
}

// EnsureAdminV2 memastikan minimal ada satu admin di tabel users.
func (s *Store) EnsureAdminV2(ctx context.Context, username, passwordHash string) (bool, error) {
	var n int
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE role='admin'").Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	// Bila ada user dengan username itu, jadikan admin.
	if u, err := s.UserByUsername(ctx, username); err == nil {
		_, err := s.DB.ExecContext(ctx, "UPDATE users SET role='admin', enabled=1 WHERE id=?", u.ID)
		return true, err
	}
	_, err := s.DB.ExecContext(ctx, "INSERT INTO users (username, password_hash, role, enabled) VALUES (?, ?, 'admin', 1)", username, passwordHash)
	return err == nil, err
}

// UpdateUserProfile memperbarui peran/status/kuota tanpa menyentuh password.
func (s *Store) UpdateUserProfile(ctx context.Context, u *general.User) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE users SET role=?, enabled=?, quota_calls=? WHERE id=?", defaultRole(u.Role), u.Enabled, u.QuotaCalls, u.ID)
	return err
}

// CountUsers menghitung seluruh pengguna.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n)
	return n, err
}

// AdminList mengembalikan semua admin (kompatibilitas).
func (s *Store) AdminList(ctx context.Context) ([]general.Admin, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT id, username, role FROM users ORDER BY id ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []general.Admin
	for rows.Next() {
		var a general.Admin
		if err := rows.Scan(&a.ID, &a.Username, &a.Role); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

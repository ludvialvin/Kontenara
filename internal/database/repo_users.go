// Repositori v2: pengguna, peran, 2FA, kuota, reset password, audit, jadwal.
package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"kontenara/internal/general"
)

// ---------------------------------------------------------------- pengguna

const userCols = `id, username, role, enabled, password_hash, two_factor_enabled, quota_calls, created_at, updated_at`

func (s *Store) scanUser(r rowScanner) (*general.User, error) {
	var u general.User
	err := r.Scan(&u.ID, &u.Username, &u.Role, &u.Enabled, &u.PasswordHash, &u.TwoFAEnabled, &u.QuotaCalls, &u.CreatedAt, &u.UpdatedAt)
	return &u, err
}

// UserByUsername mengambil pengguna berdasarkan username.
func (s *Store) UserByUsername(ctx context.Context, username string) (*general.User, error) {
	u, err := s.scanUser(s.DB.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE username = ?", username))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

// UserByID mengambil pengguna berdasarkan id.
func (s *Store) UserByID(ctx context.Context, id int64) (*general.User, error) {
	u, err := s.scanUser(s.DB.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

// ListUsers mengambil seluruh pengguna.
func (s *Store) ListUsers(ctx context.Context) ([]general.User, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+userCols+" FROM users ORDER BY id ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []general.User
	for rows.Next() {
		u, err := s.scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// CreateUser membuat pengguna baru.
func (s *Store) CreateUser(ctx context.Context, u *general.User) (int64, error) {
	res, err := s.DB.ExecContext(ctx,
		"INSERT INTO users (username, password_hash, role, enabled, quota_calls) VALUES (?, ?, ?, ?, ?)",
		u.Username, u.PasswordHash, defaultRole(u.Role), u.Enabled, u.QuotaCalls)
	if err != nil {
		if isDuplicate(err) {
			return 0, ErrDuplicate
		}
		return 0, err
	}
	return res.LastInsertId()
}

// ErrDuplicate dikembalikan bila data unik sudah ada.
var ErrDuplicate = errors.New("data sudah ada")

func isDuplicate(err error) bool {
	return err != nil && strings.Contains(err.Error(), "Duplicate entry")
}

// UpdateUser memperbarui peran/status/kuota pengguna.
func (s *Store) UpdateUser(ctx context.Context, u *general.User, passwordHash string) error {
	if passwordHash != "" {
		_, err := s.DB.ExecContext(ctx,
			"UPDATE users SET role=?, enabled=?, quota_calls=?, password_hash=? WHERE id=?",
			defaultRole(u.Role), u.Enabled, u.QuotaCalls, passwordHash, u.ID)
		return err
	}
	_, err := s.DB.ExecContext(ctx, "UPDATE users SET role=?, enabled=?, quota_calls=? WHERE id=?",
		defaultRole(u.Role), u.Enabled, u.QuotaCalls, u.ID)
	return err
}

// DeleteUser menghapus pengguna.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, "DELETE FROM users WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CountAdmins menghitung admin yang aktif (mencegah penghapusan admin terakhir).
func (s *Store) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE role='admin' AND enabled=1").Scan(&n)
	return n, err
}

// SetTwoFactor menyimpan secret 2FA (terenkripsi oleh pemanggil) dan status.
func (s *Store) SetTwoFactor(ctx context.Context, userID int64, secretCipher string, enabled bool) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE users SET two_factor_secret=?, two_factor_enabled=? WHERE id=?", secretCipher, enabled, userID)
	return err
}

// TwoFactorSecret mengambil secret 2FA terenkripsi.
func (s *Store) TwoFactorSecret(ctx context.Context, userID int64) (string, bool, error) {
	var sec string
	var enabled bool
	err := s.DB.QueryRowContext(ctx, "SELECT two_factor_secret, two_factor_enabled FROM users WHERE id=?", userID).Scan(&sec, &enabled)
	return sec, enabled, err
}

// BumpTokenVersion menaikkan versi token sehingga sesi lama tidak valid setelah
// perubahan password.
func (s *Store) BumpTokenVersion(ctx context.Context, userID int64) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE users SET token_version = token_version + 1 WHERE id=?", userID)
	return err
}

func defaultRole(r string) string {
	if r == general.RoleAdmin {
		return r
	}
	return general.RoleEditor
}

// ---------------------------------------------------------------- reset password

// CreatePasswordReset menyimpan token reset (hash).
func (s *Store) CreatePasswordReset(ctx context.Context, tokenHash string, userID int64, expires time.Time) error {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO password_resets (token_hash, user_id, expires_at) VALUES (?, ?, ?)", tokenHash, userID, expires.UTC())
	return err
}

// ConsumePasswordReset memvalidasi token reset sekali pakai.
func (s *Store) ConsumePasswordReset(ctx context.Context, tokenHash string) (int64, error) {
	var userID int64
	err := s.DB.QueryRowContext(ctx, "SELECT user_id FROM password_resets WHERE token_hash=? AND used_at IS NULL AND expires_at > ?", tokenHash, time.Now().UTC()).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	_, err = s.DB.ExecContext(ctx, "UPDATE password_resets SET used_at=? WHERE token_hash=?", time.Now().UTC(), tokenHash)
	return userID, err
}

// ---------------------------------------------------------------- pemakaian & kuota

// RecordUsage mencatat satu panggilan AI dan menambah kuota periode.
func (s *Store) RecordUsage(ctx context.Context, e *general.UsageEntry) error {
	period := e.CreatedAt.Format("2006-01")
	if _, err := s.DB.ExecContext(ctx,
		"INSERT INTO usage_ledger (user_id, kind, action, provider_id, provider_name, model, tokens, cost_usd, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		e.UserID, e.Kind, e.Action, e.ProviderID, e.ProviderName, e.Model, e.Tokens, e.CostUSD, e.CreatedAt.UTC()); err != nil {
		return err
	}
	if e.UserID > 0 {
		_, err := s.DB.ExecContext(ctx,
			"INSERT INTO user_usage (user_id, period, calls) VALUES (?, ?, 1) ON DUPLICATE KEY UPDATE calls = calls + 1", e.UserID, period)
		return err
	}
	return nil
}

// UsageCount mengembalikan jumlah panggilan pengguna pada periode (YYYY-MM).
func (s *Store) UsageCount(ctx context.Context, userID int64, period string) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, "SELECT COALESCE((SELECT calls FROM user_usage WHERE user_id=? AND period=?),0)", userID, period).Scan(&n)
	return n, err
}

// UsageTotal mengembalikan total biaya dan token.
func (s *Store) UsageTotal(ctx context.Context) (tokens int64, cost float64, err error) {
	err = s.DB.QueryRowContext(ctx, "SELECT COALESCE(SUM(tokens),0), COALESCE(SUM(cost_usd),0) FROM usage_ledger").Scan(&tokens, &cost)
	return
}

// UsageStats mengembalikan total per jenis untuk dashboard biaya.
func (s *Store) UsageBreakdown(ctx context.Context) (map[string]float64, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT kind, COALESCE(SUM(cost_usd),0) FROM usage_ledger GROUP BY kind")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var k string
		var c float64
		if err := rows.Scan(&k, &c); err != nil {
			return nil, err
		}
		out[k] = c
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- jadwal publikasi

// CreatePublishSchedule menyimpan jadwal publikasi. Menyimpan juga sebagai job
// dengan scheduled_at agar diproses worker penjadwal.
func (s *Store) CreatePublishSchedule(ctx context.Context, contentID, providerID int64, target string, headersJSON string, at time.Time, title string) (int64, error) {
	j := &general.Job{
		Kind: general.JobPublish, Title: title, Prompt: "publish", ProviderName: "schedule",
		Status: general.JobPending, Params: map[string]string{"target": target, "content_id": fmt.Sprint(contentID)},
		ScheduledAt: &at, PublishURL: target, PublishHeaders: headersJSON,
	}
	return s.CreateJob(ctx, j)
}

// ListPendingPublish mengembalikan job publikasi yang sudah waktunya.
func (s *Store) ListPendingPublish(ctx context.Context, before time.Time, limit int) ([]general.Job, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+jobCols+" FROM jobs WHERE kind=? AND status=? AND scheduled_at IS NOT NULL AND scheduled_at <= ? ORDER BY scheduled_at ASC LIMIT ?",
		general.JobPublish, general.JobPending, before.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []general.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// ListSchedules mengambil seluruh jadwal publikasi.
func (s *Store) ListSchedules(ctx context.Context, limit int) ([]general.Job, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+jobCols+" FROM jobs WHERE kind=? ORDER BY COALESCE(scheduled_at, created_at) DESC LIMIT ?", general.JobPublish, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []general.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// RecordPublish menyimpan hasil publikasi.
func (s *Store) RecordPublish(ctx context.Context, scheduleID, contentID int64, target string, statusCode int, response string) error {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO published_posts (schedule_id, content_id, target_url, status_code, response) VALUES (?, ?, ?, ?, ?)",
		scheduleID, contentID, target, statusCode, truncate(response, 4000))
	return err
}

// ListPublished mengambil riwayat publikasi.
func (s *Store) ListPublished(ctx context.Context, limit int) ([]PublishedPost, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT id, schedule_id, content_id, target_url, status_code, response, created_at FROM published_posts ORDER BY created_at DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublishedPost
	for rows.Next() {
		var p PublishedPost
		if err := rows.Scan(&p.ID, &p.ScheduleID, &p.ContentID, &p.TargetURL, &p.StatusCode, &p.Response, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PublishedPost adalah riwayat publikasi.
type PublishedPost struct {
	ID         int64     `json:"id"`
	ScheduleID int64     `json:"schedule_id"`
	ContentID  int64     `json:"content_id"`
	TargetURL  string    `json:"target_url"`
	StatusCode int       `json:"status_code"`
	Response   string    `json:"response"`
	CreatedAt  time.Time `json:"created_at"`
}

// ---------------------------------------------------------------- audit log

// AuditFilter memfilter log audit.
type AuditFilter struct {
	Query  string
	Action string
	From   *time.Time
	To     *time.Time
	Limit  int
	Offset int
}

// AuditLog mencatat aksi dengan username dan IP.
func (s *Store) AuditLog(ctx context.Context, action, detail, username, ip string) error {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO activity_log (action, detail, username, ip) VALUES (?, ?, ?, ?)",
		action, truncate(detail, 500), truncate(username, 80), truncate(ip, 64))
	return err
}

// QueryAudit mengambil log audit dengan filter dan total.
func (s *Store) QueryAudit(ctx context.Context, f AuditFilter) ([]general.AuditEntry, int, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	where := []string{"1=1"}
	args := []any{}
	if f.Query != "" {
		// Pencarian mencakup IP agar investigasi keamanan bisa menelusuri sumber.
		where = append(where, "(action LIKE ? OR detail LIKE ? OR username LIKE ? OR ip LIKE ?)")
		q := "%" + f.Query + "%"
		args = append(args, q, q, q, q)
	}
	if f.Action != "" {
		where = append(where, "action = ?")
		args = append(args, f.Action)
	}
	if f.From != nil {
		where = append(where, "created_at >= ?")
		args = append(args, f.From.UTC())
	}
	if f.To != nil {
		where = append(where, "created_at <= ?")
		args = append(args, f.To.UTC())
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM activity_log WHERE "+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := s.DB.QueryContext(ctx,
		"SELECT id, action, detail, username, ip, created_at FROM activity_log WHERE "+cond+" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []general.AuditEntry
	for rows.Next() {
		var a general.AuditEntry
		if err := rows.Scan(&a.ID, &a.Action, &a.Detail, &a.Username, &a.IP, &a.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// AuditActions mengembalikan daftar aksi yang tercatat (untuk filter).
func (s *Store) AuditActions(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT DISTINCT action FROM activity_log ORDER BY action ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PruneAudit menghapus log lama (retensi).
func (s *Store) PruneAudit(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, "DELETE FROM activity_log WHERE created_at < ?", before.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---------------------------------------------------------------- jumlah tabel (metrics)

// TableCounts mengembalikan jumlah baris tiap tabel utama untuk metrik.
func (s *Store) TableCounts(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	for _, t := range []string{"users", "providers", "contents", "assets", "jobs", "activity_log", "published_posts", "usage_ledger"} {
		var n int64
		if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+t).Scan(&n); err != nil {
			return out, err
		}
		out[t] = n
	}
	return out, nil
}

// SettingJSON adalah helper menulis nilai JSON ke settings.
func (s *Store) SettingJSON(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.SetSetting(ctx, key, string(b))
}

// ---------------------------------------------------------------- pengaturan tambahan

// GetSettingsV2 melengkapi GetSettings dengan opsi baru.
func (s *Store) GetSettingsV2(ctx context.Context) (*general.Settings, error) {
	out, err := s.GetSettings(ctx)
	if err != nil {
		return out, err
	}
	if v, err := s.GetSetting(ctx, "allow_registration", "false"); err == nil {
		out.AllowRegistration = v == "true" || v == "1"
	}
	if v, err := s.GetSetting(ctx, "default_role", general.RoleEditor); err == nil {
		out.DefaultRole = defaultRole(v)
	}
	if v, err := s.GetSetting(ctx, "prices", ""); err == nil && v != "" {
		_ = json.Unmarshal([]byte(v), &out.Prices)
	}
	if out.Prices == nil {
		out.Prices = general.PriceTable{}
	}
	out.DefaultLanguage = normalizeLang(out.DefaultLanguage)
	return out, nil
}

func normalizeLang(l string) string {
	if strings.HasPrefix(strings.ToLower(l), "id") {
		return "id"
	}
	return "en"
}

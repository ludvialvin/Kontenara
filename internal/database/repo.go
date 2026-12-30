// Repositori untuk seluruh entitas aplikasi.
package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"kontenara/internal/general"
)

// ErrNotFound dikembalikan bila baris tidak ditemukan.
var ErrNotFound = errors.New("data tidak ditemukan")

// Store membungkus DB dengan operasi repository.
type Store struct {
	DB *DB
	// Kunci enkripsi disuntikkan lewat fungsi agar paket ini bebas ketergantungan.
	Encrypt func(string) (string, error)
	Decrypt func(string) (string, error)
}

// NewStore membuat store baru.
func NewStore(db *DB, encrypt func(string) (string, error), decrypt func(string) (string, error)) *Store {
	return &Store{DB: db, Encrypt: encrypt, Decrypt: decrypt}
}

// ---------------------------------------------------------------- admin

// AdminByUsername mengambil admin berdasarkan username.
func (s *Store) AdminByUsername(ctx context.Context, username string) (*general.Admin, string, error) {
	var a general.Admin
	var hash string
	err := s.DB.QueryRowContext(ctx, "SELECT id, username, password_hash FROM admins WHERE username = ?", username).Scan(&a.ID, &a.Username, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	return &a, hash, err
}

// AdminByID mengambil admin berdasarkan id.
func (s *Store) AdminByID(ctx context.Context, id int64) (*general.Admin, error) {
	var a general.Admin
	err := s.DB.QueryRowContext(ctx, "SELECT id, username FROM admins WHERE id = ?", id).Scan(&a.ID, &a.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &a, err
}

// EnsureAdmin membuat akun admin bila belum ada sama sekali.
func (s *Store) EnsureAdmin(ctx context.Context, username, passwordHash string) (bool, error) {
	var n int
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM admins").Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	_, err := s.DB.ExecContext(ctx, "INSERT INTO admins (username, password_hash) VALUES (?, ?)", username, passwordHash)
	return err == nil, err
}

// UpdateAdminPassword mengganti hash password admin.
func (s *Store) UpdateAdminPassword(ctx context.Context, id int64, passwordHash string) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE admins SET password_hash = ? WHERE id = ?", passwordHash, id)
	return err
}

// ---------------------------------------------------------------- sesi

// CreateSession menyimpan sesi baru (token sudah di-hash).
func (s *Store) CreateSession(ctx context.Context, tokenHash string, adminID int64, csrf string, expires time.Time, ip, ua string) error {
	_, err := s.DB.ExecContext(ctx,
		"INSERT INTO sessions (token_hash, admin_id, csrf_token, expires_at, ip, user_agent) VALUES (?, ?, ?, ?, ?, ?)",
		tokenHash, adminID, csrf, expires.UTC(), ip, truncate(ua, 255))
	return err
}

// SessionValid memeriksa sesi masih berlaku dan mengembalikan admin id + csrf.
func (s *Store) SessionValid(ctx context.Context, tokenHash string) (int64, string, error) {
	var adminID int64
	var csrf string
	err := s.DB.QueryRowContext(ctx,
		"SELECT admin_id, csrf_token FROM sessions WHERE token_hash = ? AND expires_at > ?",
		tokenHash, time.Now().UTC()).Scan(&adminID, &csrf)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	return adminID, csrf, err
}

// DeleteSession menghapus satu sesi.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash)
	return err
}

// PurgeExpiredSessions menghapus sesi kedaluwarsa.
func (s *Store) PurgeExpiredSessions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", time.Now().UTC())
	return err
}

// ---------------------------------------------------------------- provider

// ListProviders mengambil seluruh provider (termasuk API key terdekripsi).
func (s *Store) ListProviders(ctx context.Context) ([]general.Provider, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, kind, base_url, api_key_cipher, api_key_hint, model, mode, enabled, settings_json, price_json, timeout_seconds, max_retries, created_at, updated_at FROM providers ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []general.Provider
	for rows.Next() {
		p, err := s.scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProvider mengambil satu provider berdasarkan id.
func (s *Store) GetProvider(ctx context.Context, id int64) (*general.Provider, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, name, kind, base_url, api_key_cipher, api_key_hint, model, mode, enabled, settings_json, price_json, timeout_seconds, max_retries, created_at, updated_at FROM providers WHERE id = ?`, id)
	p, err := s.scanProvider(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (s *Store) scanProvider(r rowScanner) (general.Provider, error) {
	var p general.Provider
	var cipher, hint, settingsJSON, priceJSON string
	var enabled bool
	if err := r.Scan(&p.ID, &p.Name, &p.Kind, &p.BaseURL, &cipher, &hint, &p.Model, &p.Mode, &enabled, &settingsJSON, &priceJSON, &p.TimeoutSeconds, &p.MaxRetries, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return p, err
	}
	p.Enabled = enabled
	p.APIKeyHint = hint
	p.HasKey = cipher != ""
	if cipher != "" && s.Decrypt != nil {
		if key, err := s.Decrypt(cipher); err == nil {
			p.APIKey = key
		}
	}
	p.Settings = map[string]string{}
	if settingsJSON != "" {
		_ = json.Unmarshal([]byte(settingsJSON), &p.Settings)
	}
	p.Prices = map[string]general.ModelPrice{}
	if priceJSON != "" {
		_ = json.Unmarshal([]byte(priceJSON), &p.Prices)
	}
	if p.TimeoutSeconds <= 0 {
		p.TimeoutSeconds = 120
	}
	return p, nil
}

// CreateProvider menyimpan provider baru (apiKey dienkripsi).
func (s *Store) CreateProvider(ctx context.Context, p *general.Provider, apiKey string) (int64, error) {
	cipher, hint, err := s.seal(apiKey)
	if err != nil {
		return 0, err
	}
	settingsJSON, _ := json.Marshal(p.Settings)
	priceJSON, _ := json.Marshal(p.Prices)
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO providers (name, kind, base_url, api_key_cipher, api_key_hint, model, mode, enabled, settings_json, price_json, timeout_seconds, max_retries) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.Kind, p.BaseURL, cipher, hint, p.Model, p.Mode, p.Enabled, string(settingsJSON), string(priceJSON), p.TimeoutSeconds, p.MaxRetries)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateProvider memperbarui provider. apiKey kosong berarti tidak diubah;
// clearKey true menghapus API key yang tersimpan.
func (s *Store) UpdateProvider(ctx context.Context, p *general.Provider, apiKey string, clearKey bool) error {
	cipher, hint, err := s.seal(apiKey)
	if err != nil {
		return err
	}
	settingsJSON, _ := json.Marshal(p.Settings)
	priceJSON, _ := json.Marshal(p.Prices)
	update := func(c, h string) error {
		_, err := s.DB.ExecContext(ctx,
			`UPDATE providers SET name=?, kind=?, base_url=?, api_key_cipher=?, api_key_hint=?, model=?, mode=?, enabled=?, settings_json=?, price_json=?, timeout_seconds=?, max_retries=? WHERE id=?`,
			p.Name, p.Kind, p.BaseURL, c, h, p.Model, p.Mode, p.Enabled, string(settingsJSON), string(priceJSON), p.TimeoutSeconds, p.MaxRetries, p.ID)
		return err
	}
	switch {
	case clearKey:
		return update("", "")
	case apiKey != "":
		return update(cipher, hint)
	default:
		_, err := s.DB.ExecContext(ctx,
			`UPDATE providers SET name=?, kind=?, base_url=?, model=?, mode=?, enabled=?, settings_json=?, price_json=?, timeout_seconds=?, max_retries=? WHERE id=?`,
			p.Name, p.Kind, p.BaseURL, p.Model, p.Mode, p.Enabled, string(settingsJSON), string(priceJSON), p.TimeoutSeconds, p.MaxRetries, p.ID)
		return err
	}
}

// SetProviderEnabled mengubah status aktif provider.
func (s *Store) SetProviderEnabled(ctx context.Context, id int64, enabled bool) error {
	res, err := s.DB.ExecContext(ctx, "UPDATE providers SET enabled = ? WHERE id = ?", enabled, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteProvider menghapus provider.
func (s *Store) DeleteProvider(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM providers WHERE id = ?", id)
	return err
}

func (s *Store) seal(apiKey string) (string, string, error) {
	if apiKey == "" {
		return "", "", nil
	}
	if s.Encrypt == nil {
		return "", "", errors.New("enkripsi tidak tersedia")
	}
	cipher, err := s.Encrypt(apiKey)
	if err != nil {
		return "", "", err
	}
	return cipher, hintOf(apiKey), nil
}

func hintOf(v string) string {
	if len(v) <= 8 {
		return strings.Repeat("•", len(v))
	}
	return v[:4] + "••••" + v[len(v)-4:]
}

// ---------------------------------------------------------------- konten

const contentCols = `id, kind, title, prompt, format, template, language, tone, body, word_count, COALESCE(provider_id,0), provider_name, status, meta_title, meta_description, keywords, tags_json, folder, created_at, updated_at`

// CreateContent menyimpan konten teks baru.
func (s *Store) CreateContent(ctx context.Context, c *general.Content) (int64, error) {
	tagsJSON, _ := json.Marshal(stringSlice(c.Tags))
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO contents (kind, title, prompt, format, template, language, tone, body, word_count, provider_id, provider_name, status, meta_title, meta_description, keywords, tags_json, folder) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.Kind, c.Title, c.Prompt, c.Format, c.Template, c.Language, c.Tone, c.Body, c.WordCount, nullableID(c.ProviderID), c.ProviderName, c.Status, c.MetaTitle, c.MetaDesc, c.Keywords, string(tagsJSON), c.Folder)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateContent memperbarui konten teks.
func (s *Store) UpdateContent(ctx context.Context, c *general.Content) error {
	tagsJSON, _ := json.Marshal(stringSlice(c.Tags))
	res, err := s.DB.ExecContext(ctx,
		`UPDATE contents SET title=?, prompt=?, format=?, template=?, language=?, tone=?, body=?, word_count=?, status=?, meta_title=?, meta_description=?, keywords=?, tags_json=?, folder=? WHERE id=?`,
		c.Title, c.Prompt, c.Format, c.Template, c.Language, c.Tone, c.Body, c.WordCount, c.Status, c.MetaTitle, c.MetaDesc, c.Keywords, string(tagsJSON), c.Folder, c.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetContent(ctx, c.ID); err != nil {
			return err
		}
	}
	return nil
}

// GetContent mengambil konten teks berdasarkan id.
func (s *Store) GetContent(ctx context.Context, id int64) (*general.Content, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+contentCols+` FROM contents WHERE id = ?`, id)
	c, err := scanContent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// ListContents mengambil daftar konten dengan pencarian sederhana.
func (s *Store) ListContents(ctx context.Context, query string, limit int) ([]general.Content, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+contentCols+`
		 FROM contents WHERE (? = '' OR title LIKE ? OR body LIKE ? OR tags_json LIKE ? OR folder LIKE ?) ORDER BY created_at DESC, id DESC LIMIT ?`,
		query, "%"+query+"%", "%"+query+"%", "%"+query+"%", "%"+query+"%", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []general.Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func scanContent(r rowScanner) (*general.Content, error) {
	var c general.Content
	var tagsJSON string
	err := r.Scan(&c.ID, &c.Kind, &c.Title, &c.Prompt, &c.Format, &c.Template, &c.Language, &c.Tone, &c.Body, &c.WordCount,
		&c.ProviderID, &c.ProviderName, &c.Status, &c.MetaTitle, &c.MetaDesc, &c.Keywords, &tagsJSON, &c.Folder, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return &c, err
	}
	c.Tags = parseTags(tagsJSON)
	return &c, nil
}

func parseTags(s string) []string {
	out := []string{}
	if s != "" {
		_ = json.Unmarshal([]byte(s), &out)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func stringSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// DeleteContent menghapus konten teks.
func (s *Store) DeleteContent(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, "DELETE FROM contents WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------- aset

// CreateAsset menyimpan aset video/audio.
func (s *Store) CreateAsset(ctx context.Context, a *general.Asset) (int64, error) {
	metaJSON, _ := json.Marshal(a.Meta)
	tagsJSON, _ := json.Marshal(stringSlice(a.Tags))
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO assets (kind, title, prompt, provider_id, provider_name, model, file_path, mime_type, file_size, duration_seconds, meta_json, status, error_message, tags_json, folder, reference_image) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.Kind, a.Title, a.Prompt, nullableID(a.ProviderID), a.ProviderName, a.Model, a.FilePath, a.MimeType, a.FileSize, a.DurationSeconds, string(metaJSON), a.Status, a.ErrorMessage, string(tagsJSON), a.Folder, a.ReferenceImage)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetAsset mengambil aset berdasarkan id.
func (s *Store) GetAsset(ctx context.Context, id int64) (*general.Asset, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+assetCols+` FROM assets WHERE id = ?`, id)
	a, err := scanAsset(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

// ListAssets mengambil daftar aset berdasarkan jenis.
func (s *Store) ListAssets(ctx context.Context, kind, query string, limit int) ([]general.Asset, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+assetCols+`
		 FROM assets WHERE kind = ? AND (? = '' OR title LIKE ? OR prompt LIKE ? OR tags_json LIKE ? OR folder LIKE ?) ORDER BY created_at DESC, id DESC LIMIT ?`,
		kind, query, "%"+query+"%", "%"+query+"%", "%"+query+"%", "%"+query+"%", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []general.Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

const assetCols = `id, kind, title, prompt, COALESCE(provider_id,0), provider_name, model, file_path, mime_type, file_size, duration_seconds, meta_json, status, error_message, tags_json, folder, reference_image, created_at, updated_at`

func scanAsset(r rowScanner) (*general.Asset, error) {
	var a general.Asset
	var metaJSON, tagsJSON string
	err := r.Scan(&a.ID, &a.Kind, &a.Title, &a.Prompt, &a.ProviderID, &a.ProviderName, &a.Model, &a.FilePath,
		&a.MimeType, &a.FileSize, &a.DurationSeconds, &metaJSON, &a.Status, &a.ErrorMessage, &tagsJSON, &a.Folder, &a.ReferenceImage, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return nil, err
	}
	a.Meta = map[string]string{}
	if metaJSON != "" {
		_ = json.Unmarshal([]byte(metaJSON), &a.Meta)
	}
	a.Tags = parseTags(tagsJSON)
	return &a, nil
}

// UpdateAsset memperbarui metadata aset (judul, tag, folder, status).
func (s *Store) UpdateAsset(ctx context.Context, a *general.Asset) error {
	tagsJSON, _ := json.Marshal(stringSlice(a.Tags))
	metaJSON, _ := json.Marshal(a.Meta)
	_, err := s.DB.ExecContext(ctx,
		`UPDATE assets SET title=?, tags_json=?, folder=?, status=?, error_message=?, meta_json=?, file_path=?, mime_type=?, file_size=?, duration_seconds=? WHERE id=?`,
		a.Title, string(tagsJSON), a.Folder, a.Status, a.ErrorMessage, string(metaJSON), a.FilePath, a.MimeType, a.FileSize, a.DurationSeconds, a.ID)
	return err
}

// DeleteAsset menghapus aset.
func (s *Store) DeleteAsset(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, "DELETE FROM assets WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------- job

// CreateJob menyimpan job baru.
func (s *Store) CreateJob(ctx context.Context, j *general.Job) (int64, error) {
	paramsJSON, _ := json.Marshal(j.Params)
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO jobs (kind, title, prompt, provider_id, provider_name, status, params_json, model, user_id, scheduled_at, publish_url, publish_headers, progress) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.Kind, j.Title, j.Prompt, nullableID(j.ProviderID), j.ProviderName, j.Status, string(paramsJSON), j.Model, j.UserID, j.ScheduledAt, j.PublishURL, j.PublishHeaders, j.Progress)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateJob memperbarui status/ hasil job.
func (s *Store) UpdateJob(ctx context.Context, j *general.Job) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE jobs SET status=?, result_id=?, error_message=?, started_at=?, finished_at=?, progress=?, cost_usd=?, tokens=?, remote_id=?, provider_format=?, retry_count=?, publish_status=?, published_at=? WHERE id=?`,
		j.Status, nullableID(j.ResultID), j.ErrorMessage, j.StartedAt, j.FinishedAt, j.Progress, j.CostUSD, j.Tokens, j.RemoteID, j.ProviderFormat, j.RetryCount, j.PublishStatus, j.PublishedAt, j.ID)
	return err
}

// GetJob mengambil job berdasarkan id.
func (s *Store) GetJob(ctx context.Context, id int64) (*general.Job, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id = ?`, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// ListJobs mengambil daftar job terbaru.
func (s *Store) ListJobs(ctx context.Context, limit int) ([]general.Job, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+jobCols+` FROM jobs ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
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

const jobCols = `id, kind, title, prompt, COALESCE(provider_id,0), provider_name, status, COALESCE(result_id,0), error_message, params_json, model, user_id, progress, cost_usd, tokens, remote_id, provider_format, scheduled_at, publish_url, publish_headers, published_at, publish_status, retry_count, created_at, started_at, finished_at`

func scanJob(r rowScanner) (*general.Job, error) {
	var j general.Job
	var paramsJSON, publishHeaders string
	var started, finished, scheduledAt, publishedAt sql.NullTime
	err := r.Scan(&j.ID, &j.Kind, &j.Title, &j.Prompt, &j.ProviderID, &j.ProviderName, &j.Status, &j.ResultID,
		&j.ErrorMessage, &paramsJSON, &j.Model, &j.UserID, &j.Progress, &j.CostUSD, &j.Tokens, &j.RemoteID, &j.ProviderFormat, &scheduledAt,
		&j.PublishURL, &publishHeaders, &publishedAt, &j.PublishStatus, &j.RetryCount, &j.CreatedAt, &started, &finished)
	if err != nil {
		return nil, err
	}
	j.PublishHeaders = publishHeaders
	if scheduledAt.Valid {
		t := scheduledAt.Time
		j.ScheduledAt = &t
	}
	if publishedAt.Valid {
		t := publishedAt.Time
		j.PublishedAt = &t
	}
	if started.Valid {
		t := started.Time
		j.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time
		j.FinishedAt = &t
	}
	j.Params = map[string]string{}
	if paramsJSON != "" {
		_ = json.Unmarshal([]byte(paramsJSON), &j.Params)
	}
	return &j, nil
}

// MarkStaleJobsFailed menandai job yang masih running saat startup sebagai gagal.
func (s *Store) MarkStaleJobsFailed(ctx context.Context) error {
	now := time.Now().UTC()
	_, err := s.DB.ExecContext(ctx, "UPDATE jobs SET status=?, error_message=?, finished_at=? WHERE status IN (?, ?)",
		general.JobFailed, "terputus karena server di-restart", now, general.JobQueued, general.JobRunning)
	return err
}

// ---------------------------------------------------------------- statistik

// Stats menghitung ringkasan untuk dashboard.
func (s *Store) Stats(ctx context.Context) (general.Stats, error) {
	var st general.Stats
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE(SUM(word_count),0) FROM contents").Scan(&st.Contents, &st.Words); err != nil {
		return st, err
	}
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM assets WHERE kind=?", general.KindVideo).Scan(&st.Videos); err != nil {
		return st, err
	}
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM assets WHERE kind=?", general.KindAudio).Scan(&st.Audios); err != nil {
		return st, err
	}
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs").Scan(&st.Jobs); err != nil {
		return st, err
	}
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE(SUM(enabled),0) FROM providers").Scan(&st.Providers, &st.EnabledProviders); err != nil {
		return st, err
	}
	if err := s.DB.QueryRowContext(ctx, "SELECT COALESCE(SUM(status='succeeded'),0), COALESCE(SUM(status='failed'),0) FROM jobs").Scan(&st.SuccessJobs, &st.FailedJobs); err != nil {
		return st, err
	}
	return st, nil
}

// ---------------------------------------------------------------- aktivitas

// LogActivity mencatat aksi penting.
func (s *Store) LogActivity(ctx context.Context, action, detail string) error {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO activity_log (action, detail) VALUES (?, ?)", action, truncate(detail, 500))
	return err
}

// ActivityItem adalah satu baris log aktivitas.
type ActivityItem struct {
	ID        int64     `json:"id"`
	Action    string    `json:"action"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

// RecentActivity mengambil aktivitas terbaru.
func (s *Store) RecentActivity(ctx context.Context, limit int) ([]ActivityItem, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT id, action, detail, created_at FROM activity_log ORDER BY created_at DESC, id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ActivityItem
	for rows.Next() {
		var a ActivityItem
		if err := rows.Scan(&a.ID, &a.Action, &a.Detail, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- pengaturan

// GetSetting mengambil satu nilai pengaturan.
func (s *Store) GetSetting(ctx context.Context, key, def string) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, "SELECT v FROM settings WHERE k = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	return v, err
}

// SetSetting menyimpan nilai pengaturan.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v = VALUES(v)", key, value)
	return err
}

// GetSettings mengambil seluruh pengaturan global.
func (s *Store) GetSettings(ctx context.Context) (*general.Settings, error) {
	out := &general.Settings{SiteName: "Kontenara", DefaultLanguage: "en", DefaultProvider: map[string]int64{}}
	rows, err := s.DB.QueryContext(ctx, "SELECT k, v FROM settings")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		switch k {
		case "site_name":
			out.SiteName = v
		case "default_language":
			out.DefaultLanguage = v
		case "default_provider":
			_ = json.Unmarshal([]byte(v), &out.DefaultProvider)
		}
	}
	return out, rows.Err()
}

func nullableID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

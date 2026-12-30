// Package general berisi tipe domain bersama (provider, konten, aset, job)
// yang dipakai lintas paket database, generator, dan HTTP.
package general

import "time"

// Jenis media yang didukung.
const (
	KindText  = "text"
	KindVideo = "video"
	KindAudio = "audio"
)

// Peran pengguna.
const (
	RoleAdmin  = "admin"
	RoleEditor = "editor"
)

// Jenis job tambahan.
const (
	JobPublish = "publish"
	JobRefine  = "refine"
)

// Status pekerjaan lanjutan (async provider).
const (
	JobPending = "pending"
)

// Status publikasi.
const (
	PublishPending = "pending"
	PublishDone    = "published"
	PublishFailed  = "failed"
)

// Aksi audit (selain aksi bawaan provider/konten/job).
const (
	ActionUserCreate       = "user_create"
	ActionUserUpdate       = "user_update"
	ActionUserDelete       = "user_delete"
	ActionPasswordChange   = "password_change"
	ActionPasswordResetReq = "password_reset_request"
	ActionPasswordReset    = "password_reset"
	ActionTwoFactorEnable  = "2fa_enable"
	ActionTwoFactorDisable = "2fa_disable"
	ActionLoginFailed      = "login_failed"
	ActionRegister         = "register"
	ActionScheduleCreate   = "schedule_create"
	ActionScheduleDelete   = "schedule_delete"
	ActionScheduleRun      = "schedule_run"
	ActionPublish          = "publish"
	ActionSettingsUpdate   = "settings_update"
)

// Mode provider.
const (
	ModeCloud = "cloud"
	ModeLocal = "local"
)

// Status job.
const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
)

// Status konten/aset.
const (
	StatusDraft = "draft"
	StatusReady = "ready"
	StatusError = "error"
)

// Provider adalah konfigurasi konektor AI.
type Provider struct {
	ID             int64                 `json:"id"`
	Name           string                `json:"name"`
	Kind           string                `json:"kind"`
	BaseURL        string                `json:"base_url"`
	APIKey         string                `json:"-"` // plaintext hanya di memori, tidak pernah dikirim ke klien
	APIKeyHint     string                `json:"api_key_hint"`
	Model          string                `json:"model"`
	Mode           string                `json:"mode"`
	Enabled        bool                  `json:"enabled"`
	Settings       map[string]string     `json:"settings"`
	HasKey         bool                  `json:"has_key"`
	Prices         map[string]ModelPrice `json:"prices,omitempty"`
	TimeoutSeconds int                   `json:"timeout_seconds"`
	MaxRetries     int                   `json:"max_retries"`
	CreatedAt      time.Time             `json:"created_at"`
	UpdatedAt      time.Time             `json:"updated_at"`
}

// ModelPrice adalah harga per 1M token untuk satu model. Harga per jenis
// pekerjaan (teks/gambar/video/audio) opsional.
type ModelPrice struct {
	Input     float64 `json:"input"`      // USD per 1M token input (teks)
	Output    float64 `json:"output"`     // USD per 1M token output (teks)
	PerVideo  float64 `json:"per_video"`  // USD per video
	PerSecond float64 `json:"per_second"` // USD per detik audio/video
	PerImage  float64 `json:"per_image"`  // USD per gambar referensi
}

// PriceTable dipetakan dari provider ID ke model -> harga (disimpan di settings).
type PriceTable map[string]ProviderPrices

// ProviderPrices menyimpan harga per provider.
type ProviderPrices struct {
	Currency string                `json:"currency"`
	Models   map[string]ModelPrice `json:"models"`
}

// Content adalah artikel/konten teks hasil generate.
type Content struct {
	ID           int64     `json:"id"`
	Kind         string    `json:"kind"`
	Title        string    `json:"title"`
	Prompt       string    `json:"prompt"`
	Format       string    `json:"format"`
	Template     string    `json:"template"`
	Language     string    `json:"language"`
	Tone         string    `json:"tone"`
	Body         string    `json:"body"`
	WordCount    int       `json:"word_count"`
	ProviderID   int64     `json:"provider_id"`
	ProviderName string    `json:"provider_name"`
	Status       string    `json:"status"`
	MetaTitle    string    `json:"meta_title"`
	MetaDesc     string    `json:"meta_description"`
	Keywords     string    `json:"keywords"`
	Tags         []string  `json:"tags"`
	Folder       string    `json:"folder"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Asset adalah berkas video/audio hasil generate.
type Asset struct {
	ID              int64             `json:"id"`
	Kind            string            `json:"kind"`
	Title           string            `json:"title"`
	Prompt          string            `json:"prompt"`
	ProviderID      int64             `json:"provider_id"`
	ProviderName    string            `json:"provider_name"`
	Model           string            `json:"model"`
	FilePath        string            `json:"file_path"`
	MimeType        string            `json:"mime_type"`
	FileSize        int64             `json:"file_size"`
	DurationSeconds int               `json:"duration_seconds"`
	Meta            map[string]string `json:"meta"`
	Status          string            `json:"status"`
	ErrorMessage    string            `json:"error_message"`
	Tags            []string          `json:"tags"`
	Folder          string            `json:"folder"`
	ReferenceImage  string            `json:"reference_image"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

// Job adalah antrean pekerjaan generate.
type Job struct {
	ID             int64             `json:"id"`
	Kind           string            `json:"kind"`
	Title          string            `json:"title"`
	Prompt         string            `json:"prompt"`
	ProviderID     int64             `json:"provider_id"`
	ProviderName   string            `json:"provider_name"`
	Model          string            `json:"model"`
	UserID         int64             `json:"user_id"`
	Status         string            `json:"status"`
	ResultID       int64             `json:"result_id"`
	ErrorMessage   string            `json:"error_message"`
	Params         map[string]string `json:"params"`
	Progress       int               `json:"progress"`
	CostUSD        float64           `json:"cost_usd"`
	Tokens         int64             `json:"tokens"`
	RemoteID       string            `json:"remote_id"`
	ProviderFormat string            `json:"provider_format"`
	PublishURL     string            `json:"publish_url"`
	PublishHeaders string            `json:"-"`
	PublishedAt    *time.Time        `json:"published_at"`
	PublishStatus  string            `json:"publish_status"`
	RetryCount     int               `json:"retry_count"`
	ScheduledAt    *time.Time        `json:"scheduled_at"`
	CreatedAt      time.Time         `json:"created_at"`
	StartedAt      *time.Time        `json:"started_at"`
	FinishedAt     *time.Time        `json:"finished_at"`
}

// Admin adalah pengguna administrasi (kompatibilitas; lihat User).
type Admin struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

// User adalah akun pengguna dengan peran.
type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	Role         string    `json:"role"`
	Enabled      bool      `json:"enabled"`
	TwoFAEnabled bool      `json:"two_factor_enabled"`
	PasswordHash string    `json:"-"`
	QuotaCalls   int       `json:"quota_calls"` // 0 = unlimited
	CallsUsed    int       `json:"calls_used"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// UsageEntry adalah satu baris pemakaian biaya.
type UsageEntry struct {
	ID           int64     `json:"id"`
	UserID       int64     `json:"user_id"`
	Kind         string    `json:"kind"`
	Action       string    `json:"action"`
	ProviderID   int64     `json:"provider_id"`
	ProviderName string    `json:"provider_name"`
	Model        string    `json:"model"`
	Tokens       int64     `json:"tokens"`
	CostUSD      float64   `json:"cost_usd"`
	CreatedAt    time.Time `json:"created_at"`
}

// Schedule adalah publikasi terjadwal ke endpoint eksternal.
type Schedule struct {
	ID          int64      `json:"id"`
	ContentID   int64      `json:"content_id"`
	Title       string     `json:"title"`
	TargetURL   string     `json:"target_url"`
	Headers     string     `json:"headers"` // JSON map, header rahasia (token) dienkripsi
	AuthHeader  string     `json:"auth_header"`
	ScheduledAt time.Time  `json:"scheduled_at"`
	Status      string     `json:"status"` // pending | done | failed | cancelled
	Attempts    int        `json:"attempts"`
	LastError   string     `json:"last_error"`
	Response    string     `json:"response"`
	CreatedAt   time.Time  `json:"created_at"`
	FinishedAt  *time.Time `json:"finished_at"`
}

// AuditEntry adalah baris log audit (kompatibilitas ActivityItem lama).
type AuditEntry struct {
	ID        int64     `json:"id"`
	Action    string    `json:"action"`
	Detail    string    `json:"detail"`
	Username  string    `json:"username"`
	IP        string    `json:"ip"`
	CreatedAt time.Time `json:"created_at"`
}

// Stats merangkum angka dashboard.
type Stats struct {
	Contents         int `json:"contents"`
	Videos           int `json:"videos"`
	Audios           int `json:"audios"`
	Jobs             int `json:"jobs"`
	Providers        int `json:"providers"`
	EnabledProviders int `json:"enabled_providers"`
	SuccessJobs      int `json:"success_jobs"`
	FailedJobs       int `json:"failed_jobs"`
	Words            int `json:"words"`
}

// Settings adalah pengaturan global aplikasi.
type Settings struct {
	SiteName          string           `json:"site_name"`
	DefaultLanguage   string           `json:"default_language"`
	DefaultProvider   map[string]int64 `json:"default_provider"`
	AllowRegistration bool             `json:"allow_registration"`
	DefaultRole       string           `json:"default_role"`
	Prices            PriceTable       `json:"prices"`
	MCPEnabled        bool             `json:"-"`
}

// PromptTemplate adalah template prompt bawaan yang bisa dipilih.
type PromptTemplate struct {
	Key      string `json:"key"`
	NameEN   string `json:"name_en"`
	NameID   string `json:"name_id"`
	Format   string `json:"format"`
	Tone     string `json:"tone"`
	Prompt   string `json:"prompt"`
	Keywords string `json:"keywords_hint"`
}

// MetaTitleOrTitle mengembalikan meta title atau judul biasa.
func (c *Content) MetaTitleOrTitle() string {
	if c.MetaTitle != "" {
		return c.MetaTitle
	}
	return c.Title
}

// PresetView adalah tampilan preset untuk template.
type PresetView struct {
	Key      string
	Name     string
	Kind     string
	Mode     string
	BaseURL  string
	Model    string
	NeedsKey bool
	Notes    string
	Models   []string
}

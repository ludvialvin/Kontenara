// Package ui memuat template HTML dan aset statis untuk dashboard.
package ui

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"strings"
	"time"

	"kontenara/internal/database"
	"kontenara/internal/general"
	"kontenara/internal/i18n"
	"kontenara/internal/provider"
)

//go:embed templates/*.html assets/*
var files embed.FS

// Asset mengembalikan isi aset statis.
func Asset(name string) ([]byte, error) { return files.ReadFile("assets/" + name) }

// PageData adalah data yang diberikan ke seluruh template.
type PageData struct {
	Title       string
	Active      string
	Lang        string
	ThemePref   string // system | dark | light
	Theme       string // hasil resolusi: dark | light
	Username    string
	CSRF        string
	Data        any
	JSStrings   template.JS
	SiteName    string
	CurrentYear int

	// field khusus halaman (dipakai template halaman)
	Stats           general.Stats
	RecentContents  []general.Content
	RecentAssets    []general.Asset
	Activity        []ActivityView
	Providers       []general.Provider
	ProviderPresets []general.PresetView
	Contents        []general.Content
	Videos          []general.Asset
	Audios          []general.Asset
	Jobs            []general.Job
	Content         *general.Content
	Asset           *general.Asset
	Provider        *general.Provider
	Settings        *general.Settings
	Flash           string
	Error           string
	Query           string
	ActiveTab       string
	Edit            bool

	// v2
	Role              string
	User              *general.User
	Users             []general.User
	Audit             []general.AuditEntry
	AuditTotal        int
	AuditPage         int
	AuditPages        int
	AuditQuery        string
	AuditAction       string
	AuditFrom         string
	AuditTo           string
	AuditActions      []string
	Schedules         []general.Job
	Published         []database.PublishedPost
	ResetToken        string
	TwoFAUser         string
	TwoFAEnabled      bool
	TwoFASecret       string
	Templates         []provider.Template
	Usage             UsageView
	Prices            map[string]general.ModelPrice
	AllowRegistration bool
	Tags              []string
	TagFilter         string
	Page              string // nama halaman aktual (login/register/forgot/reset)
}

// UsageView adalah ringkasan biaya untuk dashboard.
type UsageView struct {
	Tokens     int64
	CostUSD    float64
	MonthCalls int
	QuotaCalls int
}

// ActivityView adalah item log yang sudah diterjemahkan.
type ActivityView struct {
	Action    string
	Detail    string
	CreatedAt time.Time
}

// Renderer merender halaman per bahasa.
type Renderer struct {
	tpl map[string]*template.Template
}

// funcs adalah fungsi template yang tersedia.
func funcs(lang string) template.FuncMap {
	t := i18n.Func(lang)
	return template.FuncMap{
		"t": t,
		"trf": func(key string, args ...any) string {
			return fmt.Sprintf(t(key), args...)
		},
		"date": func(v any) string {
			tm, ok := toTime(v)
			if !ok {
				return ""
			}
			return tm.Local().Format("02 Jan 2006 15:04")
		},
		"dateShort": func(v any) string {
			tm, ok := toTime(v)
			if !ok {
				return ""
			}
			return tm.Local().Format("02 Jan 2006")
		},
		"bytesHuman": func(n int64) string {
			const unit = 1024
			if n < unit {
				return fmt.Sprintf("%d B", n)
			}
			div, exp := int64(unit), 0
			for n/div >= unit && exp < 4 {
				div *= unit
				exp++
			}
			return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
		},
		"percent": func(a, total int) int {
			if total == 0 {
				return 0
			}
			return a * 100 / total
		},
		"kindLabel": func(kind string) string {
			switch kind {
			case general.KindText:
				return t("nav.content")
			case general.KindVideo:
				return t("nav.video")
			case general.KindAudio:
				return t("nav.audio")
			}
			return kind
		},
		"statusLabel": func(s string) string {
			switch s {
			case general.JobQueued:
				return t("job.queued")
			case general.JobRunning:
				return t("job.running")
			case general.JobSucceeded:
				return t("job.succeeded")
			case general.JobFailed:
				return t("job.failed")
			}
			return s
		},
		"activityKey": func(action string) string {
			return "activity." + action
		},
		"hasPrefix": strings.HasPrefix,
		"jsonify": func(v any) template.JS {
			b, _ := json.Marshal(v)
			return template.JS(b)
		},
		"int": func(v any) int {
			switch n := v.(type) {
			case int:
				return n
			case int64:
				return int(n)
			case float64:
				return int(n)
			}
			return 0
		},
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		"seq": func(n int) []int {
			out := make([]int, n)
			for i := range out {
				out[i] = i
			}
			return out
		},
		"isDarkPref": func(p string) bool { return p == "dark" },
		"snippet": func(s string, n int) string {
			r := []rune(strings.TrimSpace(s))
			if len(r) > n {
				return string(r[:n]) + "…"
			}
			return string(r)
		},
		"formatInt": func(n int) string {
			s := fmt.Sprintf("%d", n)
			if len(s) <= 3 {
				return s
			}
			var b strings.Builder
			for i, c := range s {
				if i > 0 && (len(s)-i)%3 == 0 {
					b.WriteByte(',')
				}
				b.WriteRune(c)
			}
			return b.String()
		},
		"wordCount": func(s string) int { return len(strings.Fields(s)) },
		"langName": func(l string) string {
			if l == i18n.ID {
				return "Bahasa Indonesia"
			}
			return "English"
		},
		"assetURL": func(a general.Asset) string { return "/media/" + fmt.Sprint(a.ID) },
		"roleLabel": func(role string) string {
			if role == general.RoleAdmin {
				return t("roles.admin")
			}
			return t("roles.editor")
		},
		"pctClamped": func(v int) int {
			if v < 0 {
				return 0
			}
			if v > 100 {
				return 100
			}
			return v
		},
		"money": func(v float64) string {
			if v == 0 {
				return "$0"
			}
			if v < 0.01 {
				return fmt.Sprintf("$%.4f", v)
			}
			return fmt.Sprintf("$%.2f", v)
		},
		"jobKindLabel": func(k string) string {
			switch k {
			case general.JobPublish:
				return t("schedules.title")
			case general.KindVideo:
				return t("nav.video")
			case general.KindAudio:
				return t("nav.audio")
			}
			return k
		},
		"jobStatus": func(s string) string {
			switch s {
			case general.JobPending:
				return t("job.pending")
			case general.JobQueued:
				return t("job.queued")
			case general.JobRunning:
				return t("job.running")
			case general.JobSucceeded:
				return t("job.succeeded")
			case general.JobFailed:
				return t("job.failed")
			}
			return s
		},
		"publishStatusLabel": func(s string) string {
			switch s {
			case general.PublishPending:
				return t("schedules.pending")
			case general.PublishDone:
				return t("schedules.done")
			case general.PublishFailed:
				return t("schedules.failed")
			}
			return s
		},
		"hasTag": func(tags []string, v string) bool {
			for _, x := range tags {
				if x == v {
					return true
				}
			}
			return false
		},
		"join": strings.Join,
		"tplName": func(tpl provider.Template, lang string) string {
			if lang == i18n.ID {
				return tpl.NameID
			}
			return tpl.NameEN
		},
		"default": func(v, def string) string {
			if strings.TrimSpace(v) == "" {
				return def
			}
			return v
		},
	}
}

func toTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t, true
	case *time.Time:
		if t == nil {
			return time.Time{}, false
		}
		return *t, true
	}
	return time.Time{}, false
}

// NewRenderer memparsing template untuk tiap bahasa.
func NewRenderer() (*Renderer, error) {
	r := &Renderer{tpl: map[string]*template.Template{}}
	for _, lang := range i18n.Languages() {
		t, err := template.New("layout").Funcs(funcs(lang)).ParseFS(files, "templates/*.html")
		if err != nil {
			return nil, err
		}
		r.tpl[lang] = t
	}
	return r, nil
}

// Render merender halaman berdasarkan Active (nama halaman).
func (r *Renderer) Render(active string, data PageData) ([]byte, error) {
	lang := i18n.Normalize(data.Lang)
	data.Lang = lang
	if data.ThemePref == "" {
		data.ThemePref = "system"
	}
	tpl, ok := r.tpl[lang]
	if !ok {
		tpl = r.tpl[i18n.Default]
	}
	var buf bytes.Buffer
	name := templateName(active)
	if err := tpl.ExecuteTemplate(&buf, name, data); err != nil {
		return nil, fmt.Errorf("render %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

// RenderLogin merender halaman login (atau tahap 2FA bila twoFAUser diisi).
func (r *Renderer) RenderLogin(data PageData, errMsg string) ([]byte, error) {
	return r.renderAuth("login", data, errMsg, "")
}

// RenderRegister merender halaman pendaftaran.
func (r *Renderer) RenderRegister(data PageData, errMsg string) ([]byte, error) {
	return r.renderAuth("register", data, errMsg, "")
}

// RenderForgot merender halaman lupa kata sandi.
func (r *Renderer) RenderForgot(data PageData, errMsg string) ([]byte, error) {
	return r.renderAuth("forgot", data, errMsg, "")
}

// RenderReset merender halaman reset kata sandi.
func (r *Renderer) RenderReset(data PageData, errMsg string) ([]byte, error) {
	return r.renderAuth("reset", data, errMsg, "")
}

// renderAuth merender halaman autentikasi; page = login|register|forgot|reset.
func (r *Renderer) renderAuth(page string, data PageData, errMsg, twoFAUser string) ([]byte, error) {
	lang := i18n.Normalize(data.Lang)
	data.Lang = lang
	data.Error = errMsg
	data.Page = page
	data.TwoFAUser = twoFAUser
	tpl := r.tpl[lang]
	if tpl == nil {
		tpl = r.tpl[i18n.Default]
	}
	var buf bytes.Buffer
	tplName := page
	if page == "login" && twoFAUser != "" {
		tplName = "login_2fa"
	}
	if err := tpl.ExecuteTemplate(&buf, tplName, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderLogin2FA merender halaman verifikasi kode 2FA.
func (r *Renderer) RenderLogin2FA(data PageData, twoFAUser, errMsg string) ([]byte, error) {
	return r.renderAuth("login", data, errMsg, twoFAUser)
}

func templateName(active string) string {
	switch active {
	case "dashboard", "content", "content_detail", "video", "audio", "providers",
		"settings", "users", "audit", "schedules":
		return active
	}
	return "dashboard"
}

// JSStrings menghasilkan kamus JSON untuk JavaScript.
func JSStrings(lang string) template.JS {
	keys := []string{
		"content.confirm_delete", "video.confirm_delete", "audio.confirm_delete",
		"providers.confirm_delete", "common.failed", "common.loading",
		"providers.testing", "providers.test_ok", "providers.test_fail",
		"common.auto", "job.queued", "job.running", "job.succeeded", "job.failed",
		"common.no_providers", "common.copied", "content.saved", "users.confirm_delete",
		"schedules.confirm_delete", "job.pending", "content.generating",
		"common.cancel", "common.save", "common.close", "common.delete",
		"content.refine_placeholder", "content.refine_running",
		"content.export_copied", "content.done", "content.error",
		"video.upload_hint", "video.uploaded", "video.upload_failed",
		"jobs.retry", "common.yes", "common.no", "users.role_editor", "users.role_admin",
		"users.reset_password", "account.password_changed", "account.2fa_enabled",
		"account.2fa_disabled", "account.2fa_invalid", "account.2fa_setup_done",
		"settings.saved", "schedules.created", "schedules.deleted",
	}
	m := map[string]string{}
	for _, k := range keys {
		m[k] = i18n.T(lang, k)
	}
	b, _ := json.Marshal(m)
	return template.JS(b)
}

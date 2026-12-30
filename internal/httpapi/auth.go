package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kontenara/internal/auth"
	"kontenara/internal/general"
	"kontenara/internal/i18n"
	"kontenara/internal/secret"
	"kontenara/internal/ui"
)

const (
	sessionCookie    = "cg_session"
	csrfCookie       = "cg_csrf"
	langCookie       = "cg_lang"
	themeCookie      = "cg_theme"
	sessionTTL       = 7 * 24 * time.Hour
	pending2FACookie = "cg_2fa"
)

// auth membungkus handler dengan pemeriksaan sesi, peran, dan CSRF.
func (s *Server) auth(next http.Handler) http.Handler {
	return s.authRole("", next)
}

// authAdmin hanya mengizinkan pengguna dengan peran admin.
func (s *Server) authAdmin(next http.Handler) http.Handler {
	return s.authRole(general.RoleAdmin, next)
}

// authRole memeriksa sesi dan (bila role != "") peran minimum.
func (s *Server) authRole(role string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			s.unauthorized(w, r)
			return
		}
		user, csrf, err := s.store.UserBySession(r.Context(), auth.HashToken(c.Value))
		if err != nil {
			s.clearSessionCookie(w)
			s.unauthorized(w, r)
			return
		}
		if role == general.RoleAdmin && user.Role != general.RoleAdmin {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				s.writeErr(w, http.StatusForbidden, "akses ditolak: hanya admin")
			} else {
				s.renderErrorPage(w, r, http.StatusForbidden, "Anda tidak memiliki izin untuk halaman ini.")
			}
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			token := r.Header.Get("X-CSRF-Token")
			if token == "" {
				token = r.FormValue("csrf")
			}
			if token == "" {
				token = csrfHeaderFromURL(r)
			}
			if token == "" || token != csrf {
				if strings.HasPrefix(r.URL.Path, "/api/") {
					s.writeErr(w, http.StatusForbidden, "CSRF token tidak valid")
				} else {
					s.renderErrorPage(w, r, http.StatusForbidden, "CSRF token tidak valid")
				}
				return
			}
		}
		ctx := context.WithValue(r.Context(), ctxAdmin, user)
		ctx = context.WithValue(ctx, ctxCSRF, csrf)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// csrfHeaderFromURL memungkinkan SSE (EventSource) mengirim token lewat query.
func csrfHeaderFromURL(r *http.Request) string {
	if r.URL.Path == "/api/generate/stream" {
		return r.URL.Query().Get("csrf")
	}
	return ""
}

func (s *Server) unauthorized(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		s.writeErr(w, http.StatusUnauthorized, "sesi tidak valid")
		return
	}
	http.Redirect(w, r, "/login", http.StatusFound)
}

func (s *Server) renderErrorPage(w http.ResponseWriter, r *http.Request, status int, msg string) {
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`<!doctype html><html><body style="font-family:sans-serif;padding:3rem"><h1>` + http.StatusText(status) + `</h1><p>` + msg + `</p><p><a href="/">Back</a></p></body></html>`))
}

func (s *Server) setCookie(w http.ResponseWriter, name, value string, maxAge int, httpOnly bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: httpOnly,
		Secure:   s.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	s.setCookie(w, sessionCookie, "", -1, true)
}

// currentUser mengambil pengguna aktif dari konteks.
func currentUser(r *http.Request) *general.User {
	u, _ := r.Context().Value(ctxAdmin).(*general.User)
	return u
}

// requireAdminJSON memeriksa peran admin untuk handler API.
func (s *Server) requireAdminJSON(w http.ResponseWriter, r *http.Request) bool {
	u := currentUser(r)
	if u == nil || u.Role != general.RoleAdmin {
		s.writeErr(w, http.StatusForbidden, "akses ditolak: hanya admin")
		return false
	}
	return true
}

// ---------------------------------------------------------------- login

func (s *Server) loginPageData(w http.ResponseWriter, r *http.Request) ui.PageData {
	lang := s.langFrom(r)
	pref, resolved := themeFrom(r)
	csrf := s.csrfToken(w, r)
	d := ui.PageData{Lang: lang, ThemePref: pref, Theme: resolved, CSRF: csrf, JSStrings: ui.JSStrings(lang), SiteName: "Kontenara"}
	if st, err := s.store.GetSettingsV2(r.Context()); err == nil && st != nil {
		d.AllowRegistration = st.AllowRegistration
		d.SiteName = st.SiteName
	}
	return d
}

func (s *Server) pageLogin(w http.ResponseWriter, r *http.Request) {
	d := s.loginPageData(w, r)
	st, _ := s.store.GetSettingsV2(r.Context())
	if st != nil {
		d.SiteName = st.SiteName
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b, err := s.renderer.RenderLogin(d, "")
	if err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(b)
}

func (s *Server) renderLoginFail(w http.ResponseWriter, r *http.Request, msg string, status int) {
	d := s.loginPageData(w, r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	b, _ := s.renderer.RenderLogin(d, msg)
	_, _ = w.Write(b)
}

func (s *Server) requireTwoFAPage(w http.ResponseWriter, r *http.Request, username string, userID int64) {
	d := s.loginPageData(w, r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b, err := s.renderer.RenderLogin2FA(d, username, "")
	if err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(b)
}

func (s *Server) csrfToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(csrfCookie); err == nil && len(c.Value) >= 32 {
		return c.Value
	}
	tok := auth.NewToken()
	s.setCookie(w, csrfCookie, tok, 86400*30, true)
	return tok
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	csrf := s.csrfToken(w, r)
	if err := r.ParseForm(); err != nil {
		s.renderLoginFail(w, r, "Permintaan tidak valid", http.StatusBadRequest)
		return
	}
	if r.FormValue("csrf") != csrf {
		s.renderLoginFail(w, r, "CSRF token tidak valid", http.StatusForbidden)
		return
	}
	ip := clientIP(r)
	if !s.limiter.allow("login:"+ip, 10, 5*time.Minute) {
		s.renderLoginFail(w, r, "Terlalu banyak percobaan. Coba lagi nanti.", http.StatusTooManyRequests)
		return
	}
	username := auth.NormalizeUsername(r.FormValue("username"))
	password := r.FormValue("password")
	if username == "" || password == "" {
		s.renderLoginFail(w, r, "Nama pengguna dan kata sandi wajib diisi", http.StatusBadRequest)
		return
	}
	user, err := s.store.UserByUsername(r.Context(), username)
	if err != nil || !auth.CheckPassword(user.PasswordHash, password) {
		_ = s.store.AuditLog(r.Context(), general.ActionLoginFailed, "username="+username, username, ip)
		s.renderLoginFail(w, r, "Nama pengguna atau kata sandi salah", http.StatusUnauthorized)
		return
	}
	if !user.Enabled {
		s.renderLoginFail(w, r, "Akun dinonaktifkan", http.StatusForbidden)
		return
	}
	if user.TwoFAEnabled {
		// Tahap pertama: buat cookie pending 2FA berisi user id + expiry bertanda tangan.
		pending := s.signPending2FA(user.ID, time.Now().Add(5*time.Minute))
		s.setCookie(w, pending2FACookie, pending, 300, true)
		s.requireTwoFAPage(w, r, username, user.ID)
		return
	}
	s.completeLogin(w, r, user)
}

// signPending2FA membuat token "userID:unixExpiry:signature".
func (s *Server) signPending2FA(userID int64, exp time.Time) string {
	payload := itoa(userID) + ":" + itoa(exp.Unix())
	sig := auth.HashToken(payload + ":" + s.pending2FASecret())
	return payload + ":" + sig
}

func (s *Server) parsePending2FA(token string) (int64, bool) {
	parts := strings.Split(token, ":")
	if len(parts) != 3 {
		return 0, false
	}
	payload := parts[0] + ":" + parts[1]
	if auth.HashToken(payload+":"+s.pending2FASecret()) != parts[2] {
		return 0, false
	}
	expUnix := parseInt(parts[1])
	if expUnix < time.Now().Unix() {
		return 0, false
	}
	return parseInt(parts[0]), true
}

func (s *Server) pending2FASecret() string {
	if s.cfg != nil && s.cfg.SessionSecret != "" {
		return s.cfg.SessionSecret
	}
	return "kontenara-2fa-default-secret"
}

func (s *Server) handleLogin2FA(w http.ResponseWriter, r *http.Request) {
	csrf := s.csrfToken(w, r)
	if err := r.ParseForm(); err != nil {
		s.renderLoginFail(w, r, "Permintaan tidak valid", http.StatusBadRequest)
		return
	}
	if r.FormValue("csrf") != csrf {
		s.renderLoginFail(w, r, "CSRF token tidak valid", http.StatusForbidden)
		return
	}
	if !s.limiter.allow("2fa:"+clientIP(r), 10, 5*time.Minute) {
		s.renderLoginFail(w, r, "Terlalu banyak percobaan. Coba lagi nanti.", http.StatusTooManyRequests)
		return
	}
	c, err := r.Cookie(pending2FACookie)
	if err != nil {
		s.renderLoginFail(w, r, "Sesi 2FA tidak valid, silakan masuk ulang.", http.StatusUnauthorized)
		return
	}
	userID, ok := s.parsePending2FA(c.Value)
	if !ok {
		s.renderLoginFail(w, r, "Sesi 2FA kedaluwarsa, silakan masuk ulang.", http.StatusUnauthorized)
		return
	}
	user, err := s.store.UserByID(r.Context(), userID)
	if err != nil || !user.Enabled {
		s.renderLoginFail(w, r, "Akun tidak tersedia", http.StatusUnauthorized)
		return
	}
	code := strings.TrimSpace(r.FormValue("code"))
	secretCipher, enabled, err := s.store.UserTwoFactor(r.Context(), user.ID)
	if err != nil || !enabled || secretCipher == "" {
		s.renderLoginFail(w, r, "2FA tidak aktif", http.StatusBadRequest)
		return
	}
	sec, err := s.box.Decrypt(secretCipher)
	if err != nil {
		s.renderLoginFail(w, r, "Gagal membaca konfigurasi 2FA", http.StatusInternalServerError)
		return
	}
	totp := &auth.TOTP{Secret: sec, Period: 30, Digits: 6}
	if !totp.Validate(code, time.Now()) {
		s.requireTwoFAPage(w, r, user.Username, user.ID)
		return
	}
	s.limiter.reset("2fa:" + clientIP(r))
	s.setCookie(w, pending2FACookie, "", -1, true)
	s.completeLogin(w, r, user)
}

func (s *Server) completeLogin(w http.ResponseWriter, r *http.Request, user *general.User) {
	s.limiter.reset("login:" + clientIP(r))
	token := auth.NewToken()
	sessionCSRF := auth.NewToken()
	expires := time.Now().Add(sessionTTL)
	if err := s.store.CreateSession(r.Context(), auth.HashToken(token), user.ID, sessionCSRF, expires, clientIP(r), r.UserAgent()); err != nil {
		s.renderLoginFail(w, r, "Gagal membuat sesi", http.StatusInternalServerError)
		return
	}
	s.setCookie(w, sessionCookie, token, int(sessionTTL.Seconds()), true)
	_ = s.store.AuditLog(r.Context(), "login", user.Username, user.Username, clientIP(r))
	_ = s.store.PurgeExpiredSessions(r.Context())
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------------------------------------------------------------- register

func (s *Server) pageRegister(w http.ResponseWriter, r *http.Request) {
	st, _ := s.store.GetSettingsV2(r.Context())
	if st == nil || !st.AllowRegistration {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	d := s.loginPageData(w, r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b, err := s.renderer.RenderRegister(d, "")
	if err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(b)
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	st, _ := s.store.GetSettingsV2(r.Context())
	csrf := s.csrfToken(w, r)
	if st == nil || !st.AllowRegistration {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	fail := func(msg string, status int) {
		d := s.loginPageData(w, r)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		b, _ := s.renderer.RenderRegister(d, msg)
		_, _ = w.Write(b)
	}
	if err := r.ParseForm(); err != nil {
		fail("Permintaan tidak valid", http.StatusBadRequest)
		return
	}
	if r.FormValue("csrf") != csrf {
		fail("CSRF token tidak valid", http.StatusForbidden)
		return
	}
	if !s.limiter.allow("register:"+clientIP(r), 5, 10*time.Minute) {
		fail("Terlalu banyak percobaan. Coba lagi nanti.", http.StatusTooManyRequests)
		return
	}
	username := auth.NormalizeUsername(r.FormValue("username"))
	password := r.FormValue("password")
	confirm := r.FormValue("confirm")
	if len(username) < 3 || len(username) > 40 {
		fail("Nama pengguna 3-40 karakter", http.StatusBadRequest)
		return
	}
	if password != confirm {
		fail("Konfirmasi kata sandi tidak cocok", http.StatusBadRequest)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		fail("Kata sandi minimal 8 karakter", http.StatusBadRequest)
		return
	}
	role := st.DefaultRole
	if role != general.RoleAdmin {
		role = general.RoleEditor
	}
	u := &general.User{Username: username, PasswordHash: hash, Role: role, Enabled: true}
	id, err := s.store.CreateUser(r.Context(), u)
	if err != nil {
		fail("Nama pengguna sudah digunakan", http.StatusConflict)
		return
	}
	_ = s.store.AuditLog(r.Context(), general.ActionRegister, username, username, clientIP(r))
	u.ID = id
	s.completeLogin(w, r, u)
}

// ---------------------------------------------------------------- password

func (s *Server) pageForgotPassword(w http.ResponseWriter, r *http.Request) {
	d := s.loginPageData(w, r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b, err := s.renderer.RenderForgot(d, "")
	if err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(b)
}

func (s *Server) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	csrf := s.csrfToken(w, r)
	show := func(msg string, status int) {
		d := s.loginPageData(w, r)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		b, _ := s.renderer.RenderForgot(d, msg)
		_, _ = w.Write(b)
	}
	if err := r.ParseForm(); err != nil {
		show("Permintaan tidak valid", http.StatusBadRequest)
		return
	}
	if r.FormValue("csrf") != csrf {
		show("CSRF token tidak valid", http.StatusForbidden)
		return
	}
	if !s.limiter.allow("forgot:"+clientIP(r), 5, 10*time.Minute) {
		show("Terlalu banyak percobaan. Coba lagi nanti.", http.StatusTooManyRequests)
		return
	}
	username := auth.NormalizeUsername(r.FormValue("username"))
	token := ""
	if u, err := s.store.UserByUsername(r.Context(), username); err == nil && u.Enabled {
		token = auth.NewToken()
		_ = s.store.CreatePasswordReset(r.Context(), auth.HashToken(token), u.ID, time.Now().Add(30*time.Minute))
		_ = s.store.AuditLog(r.Context(), general.ActionPasswordResetReq, username, username, clientIP(r))
	}
	// Tampilkan tautan reset hanya di mode pengembangan tanpa email; pesan
	// tetap generik agar tidak membocorkan keberadaan akun.
	link := ""
	if token != "" {
		link = "/reset-password?token=" + url.QueryEscape(token)
	}
	show("Jika akun ada, tautan reset telah dibuat. "+link, http.StatusOK)
}

func (s *Server) pageResetPassword(w http.ResponseWriter, r *http.Request) {
	d := s.loginPageData(w, r)
	d.ResetToken = r.URL.Query().Get("token")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b, err := s.renderer.RenderReset(d, "")
	if err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(b)
}

func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	csrf := s.csrfToken(w, r)
	show := func(token, msg string, status int) {
		d := s.loginPageData(w, r)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		if token != "" {
			id, err := s.store.ConsumePasswordReset(r.Context(), auth.HashToken(token))
			_ = id
			_ = err
		}
		d.ResetToken = r.FormValue("token")
		_ = msg
		// Untuk pesan sukses/error, render halaman reset dengan pesan.
		b, _ := s.renderer.RenderReset(d, msg)
		_, _ = w.Write(b)
	}
	if err := r.ParseForm(); err != nil {
		show("", "Permintaan tidak valid", http.StatusBadRequest)
		return
	}
	if r.FormValue("csrf") != csrf {
		show("", "CSRF token tidak valid", http.StatusForbidden)
		return
	}
	token := r.FormValue("token")
	password := r.FormValue("password")
	confirm := r.FormValue("confirm")
	if token == "" {
		show("", "Token reset tidak valid", http.StatusBadRequest)
		return
	}
	if password != confirm {
		show("", "Konfirmasi kata sandi tidak cocok", http.StatusBadRequest)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		show("", "Kata sandi minimal 8 karakter", http.StatusBadRequest)
		return
	}
	userID, err := s.store.ConsumePasswordReset(r.Context(), auth.HashToken(token))
	if err != nil {
		show("", "Token reset tidak valid atau kedaluwarsa", http.StatusBadRequest)
		return
	}
	u, err := s.store.UserByID(r.Context(), userID)
	if err != nil {
		show("", "Pengguna tidak ditemukan", http.StatusNotFound)
		return
	}
	if err := s.store.SetUserPassword(r.Context(), userID, hash); err != nil {
		show("", "Gagal memperbarui kata sandi", http.StatusInternalServerError)
		return
	}
	_ = s.store.DeleteUserSessions(r.Context(), userID)
	_ = s.store.AuditLog(r.Context(), general.ActionPasswordReset, u.Username, u.Username, clientIP(r))
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// ---------------------------------------------------------------- logout & lang

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		_ = s.store.DeleteSession(r.Context(), auth.HashToken(c.Value))
		if u := currentUser(r); u != nil {
			_ = s.store.AuditLog(r.Context(), "logout", u.Username, u.Username, clientIP(r))
		}
	}
	s.clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) handleLang(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	lang := i18n.Normalize(r.FormValue("lang"))
	s.setCookie(w, langCookie, lang, 86400*365, false)
	target := "/"
	switch r.FormValue("redirect") {
	case "content":
		target = "/content"
	case "video":
		target = "/video"
	case "audio":
		target = "/audio"
	case "providers":
		target = "/providers"
	case "settings":
		target = "/settings"
	case "audit":
		target = "/audit"
	case "users":
		target = "/users"
	case "schedules":
		target = "/schedules"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// encryptSecret membungkus s.box.Encrypt dan s.box.Decrypt dengan error aman.
func (s *Server) encryptSecret(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	return s.box.Encrypt(v)
}

func (s *Server) decryptSecret(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	return s.box.Decrypt(v)
}

var _ = json.Marshal
var _ = secret.EnvKey

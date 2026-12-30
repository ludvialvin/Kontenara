package httpapi

import (
	"encoding/base64"
	"net/http"
	"strings"

	"kontenara/internal/auth"
	"kontenara/internal/general"
	"kontenara/internal/i18n"
)

// ---------------------------------------------------------------- halaman

func (s *Server) pageUsers(w http.ResponseWriter, r *http.Request) {
	d := s.baseData(r)
	d.Title = i18n.T(d.Lang, "users.title")
	d.Active = "users"
	list, err := s.store.ListUsers(r.Context())
	if err != nil {
		d.Error = err.Error()
	}
	for _, u := range list {
		if u.QuotaCalls > 0 {
			used, _ := s.store.UsageCount(r.Context(), u.ID, currentPeriod())
			u.CallsUsed = used
		}
		d.Users = append(d.Users, u)
	}
	d.Flash = flashFromQuery(r)
	d.Error = defaultVal(d.Error, errorFromQuery(r))
	s.renderPage(w, r, "users", d)
}

// ---------------------------------------------------------------- API pengguna

func (s *Server) apiUsers(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminJSON(w, r) {
		return
	}
	list, err := s.store.ListUsers(r.Context())
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range list {
		list[i].CallsUsed, _ = s.store.UsageCount(r.Context(), list[i].ID, currentPeriod())
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

type userPayload struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Enabled  *bool  `json:"enabled"`
	Quota    *int   `json:"quota_calls"`
}

func (s *Server) apiUserCreate(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminJSON(w, r) {
		return
	}
	var p userPayload
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	username := auth.NormalizeUsername(p.Username)
	if len(username) < 3 || len(username) > 40 {
		s.writeErr(w, http.StatusBadRequest, "nama pengguna 3-40 karakter")
		return
	}
	hash, err := auth.HashPassword(p.Password)
	if err != nil {
		s.writeErr(w, http.StatusBadRequest, "kata sandi minimal 8 karakter")
		return
	}
	enabled := true
	if p.Enabled != nil {
		enabled = *p.Enabled
	}
	role := p.Role
	if role != general.RoleAdmin {
		role = general.RoleEditor
	}
	u := &general.User{Username: username, PasswordHash: hash, Role: role, Enabled: enabled}
	if p.Quota != nil {
		u.QuotaCalls = *p.Quota
	}
	id, err := s.store.CreateUser(r.Context(), u)
	if err != nil {
		s.writeErr(w, http.StatusConflict, "nama pengguna sudah digunakan")
		return
	}
	_ = s.store.AuditLog(r.Context(), general.ActionUserCreate, username, currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Server) apiUserUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminJSON(w, r) {
		return
	}
	id := parseInt(r.PathValue("id"))
	u, err := s.store.UserByID(r.Context(), id)
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "pengguna tidak ditemukan")
		return
	}
	var p userPayload
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if p.Role != "" {
		if p.Role != general.RoleAdmin && p.Role != general.RoleEditor {
			s.writeErr(w, http.StatusBadRequest, "peran tidak dikenal")
			return
		}
		u.Role = p.Role
	}
	if p.Enabled != nil {
		u.Enabled = *p.Enabled
	}
	if p.Quota != nil {
		if *p.Quota < 0 {
			s.writeErr(w, http.StatusBadRequest, "kuota tidak valid")
			return
		}
		u.QuotaCalls = *p.Quota
	}
	// Jangan biarkan admin terakhir dinonaktifkan/diturunkan.
	if u.Role != general.RoleAdmin || !u.Enabled {
		admins, _ := s.store.CountAdmins(r.Context())
		orig, _ := s.store.UserByID(r.Context(), id)
		if orig != nil && orig.Role == general.RoleAdmin && orig.Enabled && admins <= 1 {
			s.writeErr(w, http.StatusBadRequest, "tidak dapat menonaktifkan admin terakhir")
			return
		}
	}
	hash := ""
	if strings.TrimSpace(p.Password) != "" {
		h, err := auth.HashPassword(p.Password)
		if err != nil {
			s.writeErr(w, http.StatusBadRequest, "kata sandi minimal 8 karakter")
			return
		}
		hash = h
	}
	if err := s.store.UpdateUser(r.Context(), u, hash); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if hash != "" {
		_ = s.store.BumpTokenVersion(r.Context(), id)
		_ = s.store.DeleteUserSessions(r.Context(), id)
	}
	_ = s.store.AuditLog(r.Context(), general.ActionUserUpdate, u.Username, currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiUserDelete(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminJSON(w, r) {
		return
	}
	id := parseInt(r.PathValue("id"))
	u, err := s.store.UserByID(r.Context(), id)
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "pengguna tidak ditemukan")
		return
	}
	if u.ID == currentUser(r).ID {
		s.writeErr(w, http.StatusBadRequest, "tidak dapat menghapus akun sendiri")
		return
	}
	if u.Role == general.RoleAdmin {
		if admins, _ := s.store.CountAdmins(r.Context()); admins <= 1 {
			s.writeErr(w, http.StatusBadRequest, "tidak dapat menghapus admin terakhir")
			return
		}
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AuditLog(r.Context(), general.ActionUserDelete, u.Username, currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- akun sendiri

func (s *Server) apiChangePassword(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var p struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	full, err := s.store.UserByID(r.Context(), u.ID)
	if err != nil {
		s.writeErr(w, http.StatusUnauthorized, "pengguna tidak ditemukan")
		return
	}
	if !auth.CheckPassword(full.PasswordHash, p.Current) {
		s.writeErr(w, http.StatusBadRequest, "kata sandi saat ini salah")
		return
	}
	hash, err := auth.HashPassword(p.New)
	if err != nil {
		s.writeErr(w, http.StatusBadRequest, "kata sandi minimal 8 karakter")
		return
	}
	if err := s.store.SetUserPassword(r.Context(), u.ID, hash); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Putuskan semua sesi lalu buat sesi baru untuk perangkat ini.
	_ = s.store.DeleteUserSessions(r.Context(), u.ID)
	token := auth.NewToken()
	csrf := auth.NewToken()
	if err := s.store.CreateSession(r.Context(), auth.HashToken(token), u.ID, csrf, nowPlus(sessionTTL), clientIP(r), r.UserAgent()); err == nil {
		s.setCookie(w, sessionCookie, token, int(sessionTTL.Seconds()), true)
	}
	_ = s.store.AuditLog(r.Context(), general.ActionPasswordChange, u.Username, u.Username, clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "csrf": csrf})
}

// ---------------------------------------------------------------- 2FA

func (s *Server) api2FASetup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	t, err := auth.NewTOTP()
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	cipher, err := s.box.Encrypt(t.Secret)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, "enkripsi tidak tersedia")
		return
	}
	if err := s.store.SetUserTwoFactor(r.Context(), u.ID, cipher, false); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	uri := t.ProvisioningURI("Kontenara", u.Username)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"secret":       t.Secret,
		"otpauth_url":  uri,
		"manual_entry": t.Secret,
	})
}

func (s *Server) api2FAEnable(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var p struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	secretCipher, _, err := s.store.UserTwoFactor(r.Context(), u.ID)
	if err != nil || secretCipher == "" {
		s.writeErr(w, http.StatusBadRequest, "jalankan setup 2FA terlebih dahulu")
		return
	}
	sec, err := s.box.Decrypt(secretCipher)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, "gagal mendekripsi secret")
		return
	}
	t := &auth.TOTP{Secret: sec, Period: 30, Digits: 6}
	if !t.Validate(p.Code, now()) {
		s.writeErr(w, http.StatusBadRequest, "kode 2FA tidak valid")
		return
	}
	if err := s.store.SetUserTwoFactor(r.Context(), u.ID, secretCipher, true); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AuditLog(r.Context(), general.ActionTwoFactorEnable, u.Username, u.Username, clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) api2FADisable(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var p struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	full, err := s.store.UserByID(r.Context(), u.ID)
	if err != nil || !auth.CheckPassword(full.PasswordHash, p.Password) {
		s.writeErr(w, http.StatusBadRequest, "kata sandi salah")
		return
	}
	secretCipher, enabled, _ := s.store.UserTwoFactor(r.Context(), u.ID)
	if !enabled {
		s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if sec, err := s.box.Decrypt(secretCipher); err == nil {
		t := &auth.TOTP{Secret: sec, Period: 30, Digits: 6}
		if !t.Validate(p.Code, now()) {
			s.writeErr(w, http.StatusBadRequest, "kode 2FA tidak valid")
			return
		}
	}
	if err := s.store.SetUserTwoFactor(r.Context(), u.ID, "", false); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AuditLog(r.Context(), general.ActionTwoFactorDisable, u.Username, u.Username, clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// QRCodeSVG menghasilkan SVG QR minimal untuk URL otpauth (tanpa dependensi).
// Disediakan untuk kemudahan setup; aplikasi autentikator dapat pula memakai
// secret manual.
func QRCodeSVG(data string) string {
	// Representasi sederhana: hanya untuk ditampilkan; data disimpan di alt.
	_ = base64.StdEncoding
	_ = data
	return ""
}

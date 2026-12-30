package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"kontenara/internal/database"
	"kontenara/internal/general"
	"kontenara/internal/generator"
	"kontenara/internal/provider"
)

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// ---------------------------------------------------------------- stats

func (s *Server) apiStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.Stats(r.Context())
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, st)
}

// ---------------------------------------------------------------- contents

func (s *Server) apiContents(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListContents(r.Context(), r.URL.Query().Get("q"), 200)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

type contentPayload struct {
	Title     *string   `json:"title"`
	Body      *string   `json:"body"`
	Prompt    *string   `json:"prompt"`
	Format    *string   `json:"format"`
	Template  *string   `json:"template"`
	Language  *string   `json:"language"`
	Tone      *string   `json:"tone"`
	Status    *string   `json:"status"`
	MetaTitle *string   `json:"meta_title"`
	MetaDesc  *string   `json:"meta_description"`
	Keywords  *string   `json:"keywords"`
	Tags      *[]string `json:"tags"`
	Folder    *string   `json:"folder"`
}

func (s *Server) apiContentUpdate(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	c, err := s.store.GetContent(r.Context(), id)
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "konten tidak ditemukan")
		return
	}
	var p contentPayload
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if p.Title != nil {
		c.Title = strings.TrimSpace(*p.Title)
	}
	if p.Body != nil {
		c.Body = *p.Body
	}
	if p.Prompt != nil {
		c.Prompt = *p.Prompt
	}
	if p.Format != nil {
		c.Format = *p.Format
	}
	if p.Language != nil {
		c.Language = *p.Language
	}
	if p.Tone != nil {
		c.Tone = *p.Tone
	}
	if p.Status != nil {
		c.Status = *p.Status
	}
	if p.Template != nil {
		c.Template = *p.Template
	}
	if p.MetaTitle != nil {
		c.MetaTitle = strings.TrimSpace(*p.MetaTitle)
	}
	if p.MetaDesc != nil {
		c.MetaDesc = strings.TrimSpace(*p.MetaDesc)
	}
	if p.Keywords != nil {
		c.Keywords = strings.TrimSpace(*p.Keywords)
	}
	if p.Tags != nil {
		c.Tags = normalizeTagList(*p.Tags)
	}
	if p.Folder != nil {
		c.Folder = strings.TrimSpace(*p.Folder)
	}
	if strings.TrimSpace(c.Title) == "" {
		c.Title = "Untitled Content"
	}
	c.WordCount = len(strings.Fields(c.Body))
	if err := s.store.UpdateContent(r.Context(), c); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AuditLog(r.Context(), "content_update", c.Title, currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusOK, c)
}

func (s *Server) apiContentDelete(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	if err := s.store.DeleteContent(r.Context(), id); err != nil {
		if errors.Is(err, database.ErrNotFound) {
			s.writeErr(w, http.StatusNotFound, "konten tidak ditemukan")
			return
		}
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AuditLog(r.Context(), "content_delete", "id "+r.PathValue("id"), currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- providers

func (s *Server) apiProviders(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListProviders(r.Context())
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range list {
		list[i].APIKey = ""
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

type providerPayload struct {
	Name       string                        `json:"name"`
	Kind       string                        `json:"kind"`
	Mode       string                        `json:"mode"`
	BaseURL    string                        `json:"base_url"`
	Model      string                        `json:"model"`
	APIKey     string                        `json:"api_key"`
	ClearKey   bool                          `json:"clear_key"`
	Enabled    *bool                         `json:"enabled"`
	ExtraKinds string                        `json:"extra_kinds"`
	Prices     map[string]general.ModelPrice `json:"prices"`
	Timeout    int                           `json:"timeout_seconds"`
	MaxRetries int                           `json:"max_retries"`
	PollMs     int                           `json:"poll_interval_ms"`
}

func validateProvider(p *providerPayload) error {
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("nama provider wajib diisi")
	}
	switch p.Kind {
	case general.KindText, general.KindVideo, general.KindAudio:
	default:
		return errors.New("kemampuan provider tidak dikenal")
	}
	if p.Mode != general.ModeLocal {
		p.Mode = general.ModeCloud
	}
	if strings.TrimSpace(p.BaseURL) == "" || !strings.HasPrefix(p.BaseURL, "http") {
		return errors.New("base URL harus diawali http:// atau https://")
	}
	return nil
}

func (s *Server) apiProviderCreate(w http.ResponseWriter, r *http.Request) {
	var p providerPayload
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if err := validateProvider(&p); err != nil {
		s.writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if p.Mode == general.ModeCloud && strings.TrimSpace(p.APIKey) == "" {
		s.writeErr(w, http.StatusBadRequest, "API key wajib untuk provider cloud")
		return
	}
	enabled := true
	if p.Enabled != nil {
		enabled = *p.Enabled
	}
	model := general.Provider{
		Name: p.Name, Kind: p.Kind, Mode: p.Mode, BaseURL: strings.TrimRight(p.BaseURL, "/"),
		Model: p.Model, Enabled: enabled, Settings: map[string]string{},
		Prices: cleanPrices(p.Prices), TimeoutSeconds: timeoutOr(p.Timeout), MaxRetries: maxRetries(p.MaxRetries),
	}
	if strings.TrimSpace(p.ExtraKinds) != "" {
		model.Settings["extra_kinds"] = p.ExtraKinds
	}
	if p.PollMs > 0 {
		model.Settings["poll_interval_ms"] = itoaInt(p.PollMs)
	}
	id, err := s.store.CreateProvider(r.Context(), &model, p.APIKey)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AuditLog(r.Context(), "provider_create", p.Name, currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Server) apiProviderUpdate(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	existing, err := s.store.GetProvider(r.Context(), id)
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "provider tidak ditemukan")
		return
	}
	var p providerPayload
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if err := validateProvider(&p); err != nil {
		s.writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	enabled := existing.Enabled
	if p.Enabled != nil {
		enabled = *p.Enabled
	}
	prices := existing.Prices
	if p.Prices != nil {
		prices = cleanPrices(p.Prices)
	}
	model := general.Provider{
		ID: id, Name: p.Name, Kind: p.Kind, Mode: p.Mode, BaseURL: strings.TrimRight(p.BaseURL, "/"),
		Model: p.Model, Enabled: enabled, Settings: existing.Settings,
		Prices: prices, TimeoutSeconds: existing.TimeoutSeconds, MaxRetries: existing.MaxRetries,
	}
	if p.Timeout > 0 {
		model.TimeoutSeconds = p.Timeout
	}
	if p.MaxRetries >= 0 {
		model.MaxRetries = p.MaxRetries
	}
	if model.Settings == nil {
		model.Settings = map[string]string{}
	}
	if strings.TrimSpace(p.ExtraKinds) == "" {
		delete(model.Settings, "extra_kinds")
	} else {
		model.Settings["extra_kinds"] = p.ExtraKinds
	}
	if p.PollMs > 0 {
		model.Settings["poll_interval_ms"] = itoaInt(p.PollMs)
	}
	if err := s.store.UpdateProvider(r.Context(), &model, p.APIKey, p.ClearKey); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AuditLog(r.Context(), "provider_update", p.Name, currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) apiProviderDelete(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	p, _ := s.store.GetProvider(r.Context(), id)
	if err := s.store.DeleteProvider(r.Context(), id); err != nil {
		s.writeErr(w, http.StatusNotFound, "provider tidak ditemukan")
		return
	}
	if p != nil {
		_ = s.store.AuditLog(r.Context(), "provider_delete", p.Name, currentUsername(r), clientIP(r))
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiProviderToggle(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	var p struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(r, &p); err != nil || p.Enabled == nil {
		s.writeErr(w, http.StatusBadRequest, "field enabled wajib diisi")
		return
	}
	if err := s.store.SetProviderEnabled(r.Context(), id, *p.Enabled); err != nil {
		s.writeErr(w, http.StatusNotFound, "provider tidak ditemukan")
		return
	}
	_ = s.store.AuditLog(r.Context(), "provider_toggle", itoa(id), currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]bool{"enabled": *p.Enabled})
}

func (s *Server) apiProviderTest(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	p, err := s.store.GetProvider(r.Context(), id)
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "provider tidak ditemukan")
		return
	}
	if err := provider.NewConnector().Test(r.Context(), p); err != nil {
		s.writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- generate

type generatePayload struct {
	ProviderID     int64    `json:"provider_id"`
	Title          string   `json:"title"`
	Prompt         string   `json:"prompt"`
	Format         string   `json:"format"`
	Template       string   `json:"template"`
	Language       string   `json:"language"`
	Tone           string   `json:"tone"`
	Duration       int      `json:"duration"`
	Aspect         string   `json:"aspect"`
	Voice          string   `json:"voice"`
	Model          string   `json:"model"`
	Tags           []string `json:"tags"`
	Folder         string   `json:"folder"`
	MaxTokens      int      `json:"max_tokens"`
	ReferenceImage string   `json:"reference_image"`
}

func (s *Server) apiGenerateContent(w http.ResponseWriter, r *http.Request) {
	if !s.apiEnforceQuota(w, r) {
		return
	}
	var p generatePayload
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if strings.TrimSpace(p.Prompt) == "" {
		s.writeErr(w, http.StatusBadRequest, "prompt wajib diisi")
		return
	}
	c, err := s.gen.GenerateText(r.Context(), generator.RequestText{
		ProviderID: p.ProviderID, UserID: userID(currentUser(r)), Title: p.Title, Prompt: p.Prompt, Format: p.Format,
		Template: p.Template, Language: defaultVal(p.Language, "en"), Tone: p.Tone, Model: p.Model,
		Tags: normalizeTagList(p.Tags), Folder: p.Folder, MaxTokens: p.MaxTokens,
	})
	if err != nil {
		status, msg := errStatus(err)
		s.writeErr(w, status, msg)
		return
	}
	_ = s.store.AuditLog(r.Context(), "content_create", truncate(p.Prompt, 80), currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusOK, c)
}

func (s *Server) enqueueMedia(w http.ResponseWriter, r *http.Request, kind string) {
	var p generatePayload
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if strings.TrimSpace(p.Prompt) == "" {
		s.writeErr(w, http.StatusBadRequest, "prompt wajib diisi")
		return
	}
	prov, err := s.gen.PickProvider(r.Context(), p.ProviderID, kind)
	if err != nil {
		s.writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.apiEnforceQuota(w, r) {
		return
	}
	params := map[string]string{}
	if kind == general.KindVideo {
		if p.Duration <= 0 {
			p.Duration = 5
		}
		params["duration"] = itoaInt(p.Duration)
		params["aspect"] = defaultVal(p.Aspect, "16:9")
		if ref := strings.TrimSpace(p.ReferenceImage); ref != "" {
			if !validRefPath(ref) {
				s.writeErr(w, http.StatusBadRequest, "gambar referensi tidak valid")
				return
			}
			params["reference_image"] = ref
		}
	} else {
		params["voice"] = defaultVal(p.Voice, "alloy")
		if p.Duration > 0 {
			params["duration"] = itoaInt(p.Duration)
		}
	}
	if len(p.Tags) > 0 {
		tagsJSON, _ := json.Marshal(normalizeTagList(p.Tags))
		params["tags"] = string(tagsJSON)
	}
	if p.Folder != "" {
		params["folder"] = strings.TrimSpace(p.Folder)
	}
	j := &general.Job{Kind: kind, Title: p.Title, Prompt: p.Prompt, ProviderID: prov.ID, ProviderName: prov.Name, Status: general.JobQueued, Params: params, UserID: userID(currentUser(r)), Model: p.Model}
	id, err := s.store.CreateJob(r.Context(), j)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	j.ID = id
	s.queue.Enqueue(j)
	action := "video_create"
	if kind == general.KindAudio {
		action = "audio_create"
	}
	_ = s.store.AuditLog(r.Context(), action, truncate(p.Title+" "+p.Prompt, 80), currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusAccepted, j)
}

func (s *Server) apiGenerateVideo(w http.ResponseWriter, r *http.Request) {
	s.enqueueMedia(w, r, general.KindVideo)
}

func (s *Server) apiGenerateAudio(w http.ResponseWriter, r *http.Request) {
	s.enqueueMedia(w, r, general.KindAudio)
}

// ---------------------------------------------------------------- assets

func (s *Server) apiAssetDelete(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	a, err := s.store.GetAsset(r.Context(), id)
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "aset tidak ditemukan")
		return
	}
	if err := s.store.DeleteAsset(r.Context(), id); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.gen.DeleteAssetFile(a)
	action := "video_delete"
	if a.Kind == general.KindAudio {
		action = "audio_delete"
	}
	_ = s.store.AuditLog(r.Context(), action, a.Title, currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	a, err := s.store.GetAsset(r.Context(), id)
	if err != nil || a.FilePath == "" {
		http.NotFound(w, r)
		return
	}
	clean := filepath.Clean(a.FilePath)
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.gen.UploadDir(), clean)
	info, err := os.Stat(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctype := a.MimeType
	if ctype == "" {
		ctype = mimeFromExt(full)
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", "inline; filename=\""+filepath.Base(full)+"\"")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, filepath.Base(full), info.ModTime(), mustOpen(full))
}

func mustOpen(path string) *os.File {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	return f
}

func mimeFromExt(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg", ".opus":
		return "audio/ogg"
	case ".m4a":
		return "audio/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".mp4":
		return "video/mp4"
	}
	return "application/octet-stream"
}

func normalizeTagList(tags []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range tags {
		// Rapikan spasi lebih dulu agar "#tag" dengan spasi di depan tetap bersih.
		t = strings.TrimSpace(t)
		t = strings.TrimSpace(strings.TrimPrefix(t, "#"))
		if t == "" {
			continue
		}
		k := strings.ToLower(t)
		if seen[k] {
			continue
		}
		seen[k] = true
		if len([]rune(t)) > 40 {
			t = string([]rune(t)[:40])
		}
		out = append(out, t)
	}
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

func cleanPrices(p map[string]general.ModelPrice) map[string]general.ModelPrice {
	out := map[string]general.ModelPrice{}
	for k, v := range p {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if v.Input < 0 || v.Output < 0 || v.PerVideo < 0 || v.PerSecond < 0 || v.PerImage < 0 {
			continue
		}
		if v.Input == 0 && v.Output == 0 && v.PerVideo == 0 && v.PerSecond == 0 && v.PerImage == 0 {
			continue
		}
		out[k] = v
	}
	return out
}

func timeoutOr(v int) int {
	if v <= 0 {
		return 120
	}
	if v > 600 {
		return 600
	}
	return v
}

func maxRetries(v int) int {
	if v <= 0 || v > 3 {
		return 0
	}
	return v
}

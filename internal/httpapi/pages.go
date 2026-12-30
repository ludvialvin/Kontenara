package httpapi

import (
	"net/http"
	"strings"

	"kontenara/internal/general"
	"kontenara/internal/generator"
	"kontenara/internal/i18n"
	"kontenara/internal/provider"
	"kontenara/internal/ui"
	"strconv"
)

// ---------------------------------------------------------------- dashboard

func (s *Server) pageDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d := s.baseData(r)
	d.Title = i18n.T(d.Lang, "dash.title")
	d.Active = "dashboard"
	stats, err := s.store.Stats(ctx)
	if err != nil {
		d.Error = err.Error()
	}
	d.Stats = stats
	d.RecentContents, _ = s.store.ListContents(ctx, "", 5)
	assets, _ := s.store.ListAssets(ctx, "", "", 6)
	d.RecentAssets = assets
	activity, _ := s.store.RecentActivity(ctx, 6)
	for _, a := range activity {
		d.Activity = append(d.Activity, ui.ActivityView{Action: a.Action, Detail: a.Detail, CreatedAt: a.CreatedAt})
	}
	if tokens, cost, err := s.store.UsageTotal(ctx); err == nil {
		d.Usage.Tokens = tokens
		d.Usage.CostUSD = cost
	}
	if u := currentUser(r); u != nil {
		d.Usage.QuotaCalls = u.QuotaCalls
		d.Usage.MonthCalls, _ = s.store.UsageCount(ctx, u.ID, currentPeriod())
	}
	s.renderPage(w, r, "dashboard", d)
}

// ---------------------------------------------------------------- content

func (s *Server) pageContent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d := s.baseData(r)
	d.Title = i18n.T(d.Lang, "content.title")
	d.Active = "content"
	tagFilter := strings.TrimSpace(r.URL.Query().Get("tag"))
	q := r.URL.Query().Get("q")
	d.Query = q
	all, _ := s.store.ListContents(ctx, q, 300)
	// Filter tag di memori (jumlah konten kecil); format pencarian juga mencakup tag.
	for _, c := range all {
		if tagFilter != "" && !hasTag(c.Tags, tagFilter) {
			continue
		}
		d.Contents = append(d.Contents, c)
	}
	d.Providers, _ = s.store.ListProviders(ctx)
	d.Templates = provider.Templates()
	d.TagFilter = tagFilter
	d.Tags = collectContentTags(all)
	d.Flash = flashFromQuery(r)
	d.Error = errorFromQuery(r)
	s.renderPage(w, r, "content", d)
}

func hasTag(tags []string, v string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, v) {
			return true
		}
	}
	return false
}

func collectContentTags(list []general.Content) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range list {
		for _, t := range c.Tags {
			k := strings.ToLower(t)
			if !seen[k] {
				seen[k] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func (s *Server) pageContentDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := parseInt(r.PathValue("id"))
	c, err := s.store.GetContent(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	d := s.baseData(r)
	d.Title = c.Title
	d.Active = "content"
	d.Content = c
	d.Edit = r.URL.Query().Get("edit") == "1"
	d.Flash = flashFromQuery(r)
	d.Providers, _ = s.store.ListProviders(r.Context())
	d.Templates = provider.Templates()
	s.renderPage(w, r, "content_detail", d)
}

func (s *Server) handleContentCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	u := currentUser(r)
	if !s.quotaOK(w, r) {
		return
	}
	_, err := s.gen.GenerateText(r.Context(), generator.RequestText{
		ProviderID: parseInt(r.FormValue("provider_id")),
		UserID:     userID(u),
		Title:      r.FormValue("title"),
		Prompt:     r.FormValue("prompt"),
		Format:     r.FormValue("format"),
		Template:   r.FormValue("template"),
		Language:   defaultVal(r.FormValue("lang"), langOf(r)),
		Tone:       r.FormValue("tone"),
		Tags:       generator.ParseTags(r.FormValue("tags")),
		Folder:     r.FormValue("folder"),
	})
	if err != nil {
		http.Redirect(w, r, "/content?error="+err.Error(), http.StatusSeeOther)
		return
	}
	_ = s.store.AuditLog(r.Context(), "content_create", truncate(r.FormValue("prompt"), 80), currentUsername(r), clientIP(r))
	http.Redirect(w, r, "/content?flash=content.created", http.StatusSeeOther)
}

func (s *Server) handleContentUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := parseInt(r.PathValue("id"))
	c, err := s.store.GetContent(ctx, id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	c.Title = strings.TrimSpace(r.FormValue("title"))
	if c.Title == "" {
		c.Title = "Untitled Content"
	}
	c.Body = r.FormValue("body")
	c.Format = defaultVal(r.FormValue("format"), c.Format)
	c.Tone = defaultVal(r.FormValue("tone"), c.Tone)
	c.Template = r.FormValue("template")
	c.Language = defaultVal(r.FormValue("lang"), c.Language)
	c.WordCount = len(strings.Fields(c.Body))
	if _, ok := r.Form["tags"]; ok {
		c.Tags = generator.ParseTags(r.FormValue("tags"))
	}
	if _, ok := r.Form["folder"]; ok {
		c.Folder = strings.TrimSpace(r.FormValue("folder"))
	}
	c.MetaTitle = defaultVal(strings.TrimSpace(r.FormValue("meta_title")), c.MetaTitle)
	c.MetaDesc = defaultVal(strings.TrimSpace(r.FormValue("meta_description")), c.MetaDesc)
	if _, ok := r.Form["keywords"]; ok {
		c.Keywords = strings.TrimSpace(r.FormValue("keywords"))
	}
	if err := s.store.UpdateContent(ctx, c); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = s.store.AuditLog(ctx, "content_update", c.Title, currentUsername(r), clientIP(r))
	http.Redirect(w, r, "/content/"+itoa(c.ID)+"?flash=content.updated", http.StatusSeeOther)
}

// ---------------------------------------------------------------- video & audio

func (s *Server) pageVideo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d := s.baseData(r)
	d.Title = i18n.T(d.Lang, "video.title")
	d.Active = "video"
	d.Query = r.URL.Query().Get("q")
	d.Videos, _ = s.store.ListAssets(ctx, general.KindVideo, d.Query, 200)
	d.Providers, _ = s.store.ListProviders(ctx)
	d.Tags = collectAssetTags(d.Videos)
	d.Jobs, _ = s.store.ListJobs(ctx, 30)
	d.Flash = flashFromQuery(r)
	d.Error = errorFromQuery(r)
	s.renderPage(w, r, "video", d)
}

func collectAssetTags(list []general.Asset) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range list {
		for _, t := range a.Tags {
			k := strings.ToLower(t)
			if !seen[k] {
				seen[k] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func (s *Server) pageAudio(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d := s.baseData(r)
	d.Title = i18n.T(d.Lang, "audio.title")
	d.Active = "audio"
	d.Query = r.URL.Query().Get("q")
	d.Audios, _ = s.store.ListAssets(ctx, general.KindAudio, d.Query, 200)
	d.Providers, _ = s.store.ListProviders(ctx)
	d.Tags = collectAssetTags(d.Audios)
	d.Jobs, _ = s.store.ListJobs(ctx, 30)
	d.Flash = flashFromQuery(r)
	d.Error = errorFromQuery(r)
	s.renderPage(w, r, "audio", d)
}

func (s *Server) handleVideoCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p := formProvider(r)
	duration := int(parseInt(r.FormValue("duration")))
	if duration <= 0 {
		duration = 5
	}
	if !s.quotaOK(w, r) {
		return
	}
	params := map[string]string{
		"duration": itoaInt(duration),
		"aspect":   defaultVal(r.FormValue("aspect"), "16:9"),
		"tags":     r.FormValue("tags"),
		"folder":   strings.TrimSpace(r.FormValue("folder")),
	}
	if ref := strings.TrimSpace(r.FormValue("reference_image")); ref != "" {
		if !validRefPath(ref) {
			http.Redirect(w, r, "/video?error=gambar+referensi+tidak+valid", http.StatusSeeOther)
			return
		}
		params["reference_image"] = ref
	}
	job := &general.Job{
		Kind: general.KindVideo, Title: r.FormValue("title"), Prompt: r.FormValue("prompt"),
		ProviderID: p, Status: general.JobQueued, Params: params,
		UserID: userID(currentUser(r)), Model: r.FormValue("model"),
	}
	if prov, err := s.gen.PickProvider(r.Context(), p, general.KindVideo); err == nil {
		job.ProviderName = prov.Name
	} else {
		http.Redirect(w, r, "/video?error="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	id, err := s.store.CreateJob(r.Context(), job)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	job.ID = id
	s.queue.Enqueue(job)
	_ = s.store.AuditLog(r.Context(), "video_create", truncate(job.Title+" "+job.Prompt, 80), currentUsername(r), clientIP(r))
	http.Redirect(w, r, "/video?flash=video.created", http.StatusSeeOther)
}

func (s *Server) handleAudioCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !s.quotaOK(w, r) {
		return
	}
	p := formProvider(r)
	duration := int(parseInt(r.FormValue("duration")))
	job := &general.Job{
		Kind: general.KindAudio, Title: r.FormValue("title"), Prompt: r.FormValue("prompt"),
		ProviderID: p, Status: general.JobQueued, UserID: userID(currentUser(r)), Model: r.FormValue("model"),
		Params: map[string]string{
			"voice":    defaultVal(r.FormValue("voice"), "alloy"),
			"duration": itoaInt(duration),
			"tags":     r.FormValue("tags"),
			"folder":   strings.TrimSpace(r.FormValue("folder")),
		},
	}
	if prov, err := s.gen.PickProvider(r.Context(), p, general.KindAudio); err == nil {
		job.ProviderName = prov.Name
	} else {
		http.Redirect(w, r, "/audio?error="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	id, err := s.store.CreateJob(r.Context(), job)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	job.ID = id
	s.queue.Enqueue(job)
	_ = s.store.AuditLog(r.Context(), "audio_create", truncate(job.Title+" "+job.Prompt, 80), currentUsername(r), clientIP(r))
	http.Redirect(w, r, "/audio?flash=audio.created", http.StatusSeeOther)
}

// ---------------------------------------------------------------- providers & settings

func (s *Server) pageProviders(w http.ResponseWriter, r *http.Request) {
	d := s.baseData(r)
	d.Title = i18n.T(d.Lang, "providers.title")
	d.Active = "providers"
	list, err := s.store.ListProviders(r.Context())
	if err != nil {
		d.Error = err.Error()
	}
	d.Providers = list
	for _, p := range provider.Presets() {
		d.ProviderPresets = append(d.ProviderPresets, general.PresetView{
			Key: p.Key, Name: p.Name, Kind: p.Kind, Mode: p.Mode, BaseURL: p.BaseURL,
			Model: p.Model, NeedsKey: p.NeedsKey, Notes: p.Notes, Models: p.Models,
		})
	}
	d.Flash = flashFromQuery(r)
	d.Error = defaultVal(d.Error, errorFromQuery(r))
	s.renderPage(w, r, "providers", d)
}

func (s *Server) pageSettings(w http.ResponseWriter, r *http.Request) {
	d := s.baseData(r)
	d.Title = i18n.T(d.Lang, "settings.title")
	d.Active = "settings"
	st, err := s.store.GetSettingsV2(r.Context())
	if err != nil {
		d.Error = err.Error()
	}
	d.Settings = st
	d.AllowRegistration = st != nil && st.AllowRegistration
	d.Providers, _ = s.store.ListProviders(r.Context())
	d.Flash = flashFromQuery(r)
	if u := currentUser(r); u != nil {
		d.TwoFAEnabled = u.TwoFAEnabled
		d.Usage.QuotaCalls = u.QuotaCalls
		d.Usage.MonthCalls, _ = s.store.UsageCount(r.Context(), u.ID, currentPeriod())
	}
	if tokens, cost, err := s.store.UsageTotal(r.Context()); err == nil {
		d.Usage.Tokens = tokens
		d.Usage.CostUSD = cost
	}
	s.renderPage(w, r, "settings", d)
}

func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	_ = s.store.SetSetting(ctx, "site_name", defaultVal(r.FormValue("site_name"), "Kontenara"))
	lang := i18n.Normalize(r.FormValue("default_language"))
	_ = s.store.SetSetting(ctx, "default_language", lang)
	allow := "false"
	if r.FormValue("allow_registration") == "1" {
		allow = "true"
	}
	_ = s.store.SetSetting(ctx, "allow_registration", allow)
	_ = s.store.AuditLog(ctx, general.ActionSettingsUpdate, "settings", currentUsername(r), clientIP(r))
	http.Redirect(w, r, "/settings?flash=settings.saved", http.StatusSeeOther)
}

// ---------------------------------------------------------------- helper

func flashFromQuery(r *http.Request) string {
	key := r.URL.Query().Get("flash")
	if key == "" {
		return ""
	}
	return i18n.T(langOf(r), key)
}

func langOf(r *http.Request) string {
	if c, err := r.Cookie("cg_lang"); err == nil {
		return i18n.Normalize(c.Value)
	}
	return i18n.Default
}

func itoa(n int64) string  { return strconv.FormatInt(n, 10) }
func itoaInt(n int) string { return strconv.Itoa(n) }

func errorFromQuery(r *http.Request) string {
	return r.URL.Query().Get("error")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func formProvider(r *http.Request) int64 { return parseInt(r.FormValue("provider_id")) }

func defaultVal(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// userID mengembalikan id pengguna (0 bila nil).
func userID(u *general.User) int64 {
	if u == nil {
		return 0
	}
	return u.ID
}

// quotaOK memeriksa kuota dan menulis error bila habis.
func (s *Server) quotaOK(w http.ResponseWriter, r *http.Request) bool {
	u := currentUser(r)
	if u == nil || u.QuotaCalls <= 0 {
		return true
	}
	used, err := s.store.UsageCount(r.Context(), u.ID, currentPeriod())
	if err == nil && used >= u.QuotaCalls {
		http.Redirect(w, r, "/content?error="+urlQuery("kuota generate bulanan telah habis"), http.StatusSeeOther)
		return false
	}
	return true
}

func urlQuery(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, " ", "+"), "&", "%26")
}

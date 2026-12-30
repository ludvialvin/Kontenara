package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"kontenara/internal/general"
	"kontenara/internal/generator"
	"kontenara/internal/provider"
)

// apiGenerateStream mengalirkan hasil generate teks menggunakan Server-Sent
// Events. Event:
//   - event: meta   data: {"provider": "...", "model": "..."}
//   - event: delta  data: {"text": "..."}
//   - event: done   data: {"id": 1, "title": "...", "word_count": 123}
//   - event: error  data: {"error": "..."}
//
// Parameter lewat query string: prompt (wajib), title, format, tone, lang,
// template, provider_id, model, max_tokens, tags, folder, save=1|0.
func (s *Server) apiGenerateStream(w http.ResponseWriter, r *http.Request) {
	sse, ok := w.(http.Flusher)
	if !ok {
		s.writeErr(w, http.StatusInternalServerError, "streaming tidak didukung")
		return
	}
	if !s.apiEnforceQuota(w, r) {
		return
	}
	q := r.URL.Query()
	req := generator.RequestText{
		ProviderID: parseInt(q.Get("provider_id")),
		Title:      q.Get("title"),
		Prompt:     q.Get("prompt"),
		Format:     q.Get("format"),
		Template:   q.Get("template"),
		Language:   defaultVal(q.Get("lang"), langOf(r)),
		Tone:       q.Get("tone"),
		Model:      q.Get("model"),
		Tags:       generator.ParseTags(q.Get("tags")),
		Folder:     q.Get("folder"),
	}
	if n := parseInt(q.Get("max_tokens")); n > 0 && n <= 16000 {
		req.MaxTokens = int(n)
	}
	if strings.TrimSpace(req.Prompt) == "" {
		s.writeErr(w, http.StatusBadRequest, "prompt wajib diisi")
		return
	}
	if u := currentUser(r); u != nil {
		req.UserID = u.ID
	}
	// Pastikan provider tersedia sebelum memulai stream.
	if _, err := s.gen.PickProvider(r.Context(), req.ProviderID, general.KindText); err != nil {
		s.writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	send := func(event string, data any) {
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		sse.Flush()
	}
	// Ping berkala mencegah proxy menutup koneksi.
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-r.Context().Done():
				return
			case <-ping.C:
				fmt.Fprint(w, ": ping\n\n")
				sse.Flush()
			}
		}
	}()

	send("meta", map[string]any{"started": true})

	var chunks strings.Builder
	fn := func(chunk string) error {
		chunks.WriteString(chunk)
		send("delta", map[string]string{"text": chunk})
		return nil
	}

	save := q.Get("save") == "1"
	if save {
		c, err := s.gen.GenerateTextStream(r.Context(), req, fn)
		if err != nil {
			send("error", map[string]string{"error": err.Error()})
			return
		}
		_ = s.store.AuditLog(r.Context(), "content_create", truncate(req.Prompt, 80), currentUsername(r), clientIP(r))
		send("done", map[string]any{"id": c.ID, "title": c.Title, "word_count": c.WordCount, "saved": true,
			"meta_title": c.MetaTitle, "meta_description": c.MetaDesc, "keywords": c.Keywords})
		return
	}

	res, err := s.gen.StreamPreview(r.Context(), req, fn)
	if err != nil {
		send("error", map[string]string{"error": err.Error()})
		return
	}
	send("done", map[string]any{"saved": false, "text": res.Body, "meta": res.Meta})
}

// apiAssetUpdate memperbarui judul/tag/folder aset.
func (s *Server) apiAssetUpdate(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	a, err := s.store.GetAsset(r.Context(), id)
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "aset tidak ditemukan")
		return
	}
	var p struct {
		Title  *string  `json:"title"`
		Tags   []string `json:"tags"`
		Folder *string  `json:"folder"`
	}
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if p.Title != nil {
		a.Title = defaultVal(strings.TrimSpace(*p.Title), a.Title)
	}
	if p.Tags != nil {
		a.Tags = p.Tags
	}
	if p.Folder != nil {
		a.Folder = strings.TrimSpace(*p.Folder)
	}
	if err := s.store.UpdateAsset(r.Context(), a); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, a)
}

var _ = provider.ErrNotSupported

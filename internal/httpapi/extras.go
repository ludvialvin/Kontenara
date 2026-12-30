package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kontenara/internal/general"
	"kontenara/internal/generator"
	"kontenara/internal/i18n"
	"kontenara/internal/provider"
)

func now() time.Time                    { return time.Now() }
func nowPlus(d time.Duration) time.Time { return time.Now().Add(d) }

func currentPeriod() string { return now().Format("2006-01") }

func currentUsername(r *http.Request) string {
	if u := currentUser(r); u != nil {
		return u.Username
	}
	return ""
}

// ---------------------------------------------------------------- audit

func (s *Server) pageAudit(w http.ResponseWriter, r *http.Request) {
	if !requireAdminPage(s, w, r) {
		return
	}
	d := s.baseData(r)
	d.Title = i18n.T(d.Lang, "audit.title")
	d.Active = "audit"
	f, page := s.auditFilterFromQuery(r)
	items, total, err := s.store.QueryAudit(r.Context(), f)
	if err != nil {
		d.Error = err.Error()
	}
	d.Audit = items
	d.AuditTotal = total
	d.AuditPage = page
	d.AuditPages = (total + f.Limit - 1) / f.Limit
	d.AuditQuery = f.Query
	d.AuditAction = f.Action
	d.AuditFrom = r.URL.Query().Get("from")
	d.AuditTo = r.URL.Query().Get("to")
	d.AuditActions, _ = s.store.AuditActions(r.Context())
	s.renderPage(w, r, "audit", d)
}

func (s *Server) auditFilterFromQuery(r *http.Request) (databaseAuditFilter, int) {
	q := r.URL.Query()
	page, _ := parsePositive(q.Get("page"))
	if page < 1 {
		page = 1
	}
	f := databaseAuditFilter{Query: strings.TrimSpace(q.Get("q")), Action: strings.TrimSpace(q.Get("action")), Limit: 50, Offset: (page - 1) * 50}
	if from := q.Get("from"); from != "" {
		if t, err := time.Parse("2006-01-02", from); err == nil {
			f.From = &t
		}
	}
	if to := q.Get("to"); to != "" {
		if t, err := time.Parse("2006-01-02", to); err == nil {
			end := t.Add(24*time.Hour - time.Second)
			f.To = &end
		}
	}
	return f, page
}

func (s *Server) apiAudit(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminJSON(w, r) {
		return
	}
	f, _ := s.auditFilterFromQuery(r)
	items, total, err := s.store.QueryAudit(r.Context(), f)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// ---------------------------------------------------------------- konten: SEO, refine, ekspor

func (s *Server) apiContentSEO(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	c, err := s.store.GetContent(r.Context(), id)
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "konten tidak ditemukan")
		return
	}
	seo := provider.SuggestSEO(c.Title, c.Body)
	c.MetaTitle = seo.MetaTitle
	c.MetaDesc = seo.MetaDesc
	c.Keywords = strings.Join(seo.Keywords, ", ")
	if err := s.store.UpdateContent(r.Context(), c); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"meta_title": seo.MetaTitle, "meta_description": seo.MetaDesc, "keywords": seo.Keywords,
	})
}

func (s *Server) apiEnforceQuota(w http.ResponseWriter, r *http.Request) bool {
	u := currentUser(r)
	if u == nil || u.QuotaCalls <= 0 {
		return true
	}
	used, err := s.store.UsageCount(r.Context(), u.ID, currentPeriod())
	if err == nil && used >= u.QuotaCalls {
		s.writeErr(w, http.StatusTooManyRequests, "kuota generate bulanan telah habis")
		return false
	}
	return true
}

func (s *Server) apiContentRefine(w http.ResponseWriter, r *http.Request) {
	if !s.apiEnforceQuota(w, r) {
		return
	}
	id := parseInt(r.PathValue("id"))
	var p struct {
		Instruction string `json:"instruction"`
		ProviderID  int64  `json:"provider_id"`
		Language    string `json:"language"`
		Template    string `json:"template"`
		Model       string `json:"model"`
	}
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if strings.TrimSpace(p.Instruction) == "" {
		s.writeErr(w, http.StatusBadRequest, "instruksi wajib diisi")
		return
	}
	u := currentUser(r)
	c, err := s.gen.Refine(r.Context(), generator.RefineRequest{
		ContentID: id, ProviderID: p.ProviderID, UserID: u.ID, Instruction: p.Instruction,
		Language: p.Language, Template: p.Template, Model: p.Model,
	})
	if err != nil {
		status, msg := errStatus(err)
		s.writeErr(w, status, msg)
		return
	}
	_ = s.store.AuditLog(r.Context(), "content_refine", c.Title, u.Username, clientIP(r))
	s.writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleContentExport(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	c, err := s.store.GetContent(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	format := strings.ToLower(r.URL.Query().Get("format"))
	if format == "" {
		format = "md"
	}
	filename := slugify(c.Title)
	switch format {
	case "html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename+".html"))
		_, _ = w.Write([]byte(renderHTML(c)))
	case "pdf":
		// PDF dihasilkan dari HTML sederhana yang valid (tanpa dependensi luar).
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename+".pdf"))
		_, _ = w.Write(minimalPDF(c.Title, c.Body))
	case "txt":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename+".txt"))
		_, _ = w.Write([]byte(c.Title + "\n\n" + c.Body + "\n"))
	default:
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename+".md"))
		_, _ = w.Write([]byte(renderMarkdown(c)))
	}
}

func renderMarkdown(c *general.Content) string {
	var b strings.Builder
	title := strings.TrimSpace(c.Title)
	b.WriteString("# " + title + "\n\n")
	if c.MetaDesc != "" {
		b.WriteString("> " + c.MetaDesc + "\n\n")
	}
	body := strings.TrimSpace(c.Body)
	if strings.HasPrefix(body, "# ") || strings.HasPrefix(body, "## ") {
		// Hindari judul ganda bila isi sudah memuat heading.
		b.WriteString(body + "\n")
	} else {
		b.WriteString(body + "\n")
	}
	if c.Keywords != "" {
		b.WriteString("\n---\n\n**Keywords:** " + c.Keywords + "\n")
	}
	if len(c.Tags) > 0 {
		b.WriteString("\n**Tags:** " + strings.Join(c.Tags, ", ") + "\n")
	}
	b.WriteString("\n_Generated by Kontenara on " + c.CreatedAt.Format("2006-01-02") + "_\n")
	return b.String()
}

func renderHTML(c *general.Content) string {
	var b strings.Builder
	b.WriteString("<!doctype html><html lang=\"" + c.Language + "\"><head><meta charset=\"utf-8\">")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">")
	b.WriteString("<title>" + htmlEscape(c.MetaTitleOrTitle()) + "</title>")
	if c.MetaDesc != "" {
		b.WriteString("<meta name=\"description\" content=\"" + htmlEscape(c.MetaDesc) + "\">")
	}
	if c.Keywords != "" {
		b.WriteString("<meta name=\"keywords\" content=\"" + htmlEscape(c.Keywords) + "\">")
	}
	b.WriteString(`<style>body{max-width:760px;margin:2rem auto;padding:0 1rem;font-family:system-ui,sans-serif;line-height:1.7;color:#0f172a}h1,h2,h3{line-height:1.25}pre{background:#0f172a;color:#e2e8f0;padding:1rem;border-radius:8px;overflow:auto}code{background:#f1f5f9;padding:.1rem .3rem;border-radius:4px}blockquote{border-left:4px solid #06b6d4;margin:0;padding-left:1rem;color:#64748b}</style></head><body>`)
	b.WriteString("<h1>" + htmlEscape(c.Title) + "</h1>")
	b.WriteString("<article>" + markdownToHTML(c.Body) + "</article>")
	b.WriteString("<hr><p><em>Generated by Kontenara</em></p></body></html>")
	return b.String()
}

// htmlEscape meng-escape teks untuk HTML.
func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return r.Replace(s)
}

// markdownToHTML mengonversi markdown sederhana (heading, paragraf, list, kode,
// blockquote, tebal) ke HTML tanpa dependensi.
func markdownToHTML(md string) string {
	var b strings.Builder
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	inCode, inList, inQuote := false, false, false
	closeList := func() {
		if inList {
			b.WriteString("</ul>\n")
			inList = false
		}
	}
	closeQuote := func() {
		if inQuote {
			b.WriteString("</blockquote>\n")
			inQuote = false
		}
	}
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") {
			closeList()
			closeQuote()
			if inCode {
				b.WriteString("</code></pre>\n")
				inCode = false
			} else {
				b.WriteString("<pre><code>")
				inCode = true
			}
			continue
		}
		if inCode {
			b.WriteString(htmlEscape(line) + "\n")
			continue
		}
		if trim == "" {
			closeList()
			closeQuote()
			continue
		}
		if strings.HasPrefix(trim, "#") {
			closeList()
			closeQuote()
			level := 0
			for level < len(trim) && trim[level] == '#' {
				level++
			}
			if level > 6 {
				level = 6
			}
			text := strings.TrimSpace(trim[level:])
			fmt.Fprintf(&b, "<h%d>%s</h%d>\n", level, inlineMD(text), level)
			continue
		}
		if strings.HasPrefix(trim, "- ") || strings.HasPrefix(trim, "* ") {
			closeQuote()
			if !inList {
				b.WriteString("<ul>\n")
				inList = true
			}
			b.WriteString("<li>" + inlineMD(strings.TrimSpace(trim[2:])) + "</li>\n")
			continue
		}
		if strings.HasPrefix(trim, "> ") {
			closeList()
			if !inQuote {
				b.WriteString("<blockquote>\n")
				inQuote = true
			}
			b.WriteString("<p>" + inlineMD(strings.TrimSpace(trim[2:])) + "</p>\n")
			continue
		}
		closeList()
		closeQuote()
		b.WriteString("<p>" + inlineMD(trim) + "</p>\n")
	}
	if inCode {
		b.WriteString("</code></pre>\n")
	}
	closeList()
	closeQuote()
	return b.String()
}

func inlineMD(s string) string {
	escaped := htmlEscape(s)
	// **tebal**
	for {
		i := strings.Index(escaped, "**")
		if i < 0 {
			break
		}
		j := strings.Index(escaped[i+2:], "**")
		if j < 0 {
			break
		}
		j += i + 2
		escaped = escaped[:i] + "<strong>" + escaped[i+2:j] + "</strong>" + escaped[j+2:]
	}
	// `kode`
	for {
		i := strings.Index(escaped, "`")
		if i < 0 {
			break
		}
		j := strings.Index(escaped[i+1:], "`")
		if j < 0 {
			break
		}
		j += i + 1
		escaped = escaped[:i] + "<code>" + escaped[i+1:j] + "</code>" + escaped[j+1:]
	}
	return escaped
}

// minimalPDF membuat PDF satu-kolom sederhana (ASCII range) dari judul & isi.
func minimalPDF(title, body string) []byte {
	text := title + "\n\n" + strings.ReplaceAll(body, "```", "")
	lines := wrapText(sanitizePDF(text), 92)
	var stream strings.Builder
	stream.WriteString("BT /F1 11 Tf 50 790 Td 14 TL\n")
	for _, line := range lines {
		stream.WriteString("(" + strings.ReplaceAll(strings.ReplaceAll(line, "\\", "\\\\"), "(", "\\(") + ") ' \n")
	}
	stream.WriteString("ET")
	content := stream.String()
	var objs []string
	objs = append(objs, "<</Type/Catalog/Pages 2 0 R>>")
	objs = append(objs, "<</Type/Pages/Kids[3 0 R]/Count 1>>")
	objs = append(objs, "<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<</Font<</F1 5 0 R>>>>/Contents 4 0 R>>")
	objs = append(objs, fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(content), content))
	objs = append(objs, "<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>")
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, obj := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return []byte(b.String())
}

func sanitizePDF(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r >= 32 && r <= 126:
			b.WriteRune(r)
		case r >= 0xA0 && r <= 0xFF:
			b.WriteRune(r)
		default:
			b.WriteRune('?')
		}
	}
	return b.String()
}

func wrapText(s string, width int) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := ""
		for _, w := range words {
			if len(line)+1+len(w) > width {
				out = append(out, line)
				line = w
			} else if line == "" {
				line = w
			} else {
				line += " " + w
			}
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func slugify(s string) string {
	var b strings.Builder
	lastDash := true
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "content"
	}
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

// ---------------------------------------------------------------- templates & SEO suggest

func (s *Server) apiTemplates(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{"items": provider.Templates()})
}

func (s *Server) apiSEOSuggest(w http.ResponseWriter, r *http.Request) {
	title := r.URL.Query().Get("title")
	body := r.URL.Query().Get("body")
	if body == "" {
		s.writeErr(w, http.StatusBadRequest, "body wajib diisi")
		return
	}
	seo := provider.SuggestSEO(title, body)
	s.writeJSON(w, http.StatusOK, seo)
}

// ---------------------------------------------------------------- usage

func (s *Server) apiUsage(w http.ResponseWriter, r *http.Request) {
	tokens, cost, err := s.store.UsageTotal(r.Context())
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	breakdown, _ := s.store.UsageBreakdown(r.Context())
	u := currentUser(r)
	out := map[string]any{"tokens": tokens, "cost_usd": cost, "breakdown": breakdown}
	if u != nil {
		used, _ := s.store.UsageCount(r.Context(), u.ID, currentPeriod())
		out["month_calls"] = used
		out["quota_calls"] = u.QuotaCalls
	}
	s.writeJSON(w, http.StatusOK, out)
}

// ---------------------------------------------------------------- uploads

func (s *Server) apiUploadImage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		s.writeErr(w, http.StatusBadRequest, "form upload tidak valid")
		return
	}
	file, hdr, err := r.FormFile("image")
	if err != nil {
		s.writeErr(w, http.StatusBadRequest, "field image wajib diisi")
		return
	}
	defer file.Close()
	if hdr.Size > 10<<20 {
		s.writeErr(w, http.StatusBadRequest, "gambar maksimal 10 MB")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, 10<<20))
	if err != nil {
		s.writeErr(w, http.StatusBadRequest, "gagal membaca gambar")
		return
	}
	mime := http.DetectContentType(data)
	ext := ""
	switch mime {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	case "image/gif":
		ext = ".gif"
	default:
		s.writeErr(w, http.StatusBadRequest, "format gambar tidak didukung")
		return
	}
	dir := filepath.Join(s.gen.UploadDir(), "refs")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := randomToken(12) + ext
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o640); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"path": "refs/" + name, "url": "/api/refs/" + name, "mime": mime, "size": len(data),
	})
}

// apiRefImage menyajikan gambar referensi yang diunggah.
func (s *Server) serveRefImage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, "/\\") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.gen.UploadDir(), "refs", name)
	http.ServeFile(w, r, full)
}

// ---------------------------------------------------------------- metrics & jobs

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(s.metrics.render(s.store)))
}

func (s *Server) apiJobs(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListJobs(r.Context(), 60)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list, "now": time.Now().Format(time.RFC3339)})
}

func (s *Server) apiJobGet(w http.ResponseWriter, r *http.Request) {
	j, err := s.store.GetJob(r.Context(), parseInt(r.PathValue("id")))
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "job tidak ditemukan")
		return
	}
	s.writeJSON(w, http.StatusOK, j)
}

func (s *Server) apiJobRetry(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	j, err := s.store.GetJob(r.Context(), id)
	if err != nil {
		s.writeErr(w, http.StatusNotFound, "job tidak ditemukan")
		return
	}
	if j.Status != general.JobFailed {
		s.writeErr(w, http.StatusBadRequest, "hanya job gagal yang bisa diulang")
		return
	}
	if j.Kind == general.JobPublish {
		j.Status = general.JobPending
		j.PublishedAt = nil
		j.ErrorMessage = ""
		_ = s.store.UpdateJob(r.Context(), j)
		s.writeJSON(w, http.StatusOK, j)
		return
	}
	j.Status = general.JobQueued
	j.ErrorMessage = ""
	j.Progress = 0
	j.RetryCount++
	j.ResultID = 0
	j.StartedAt = nil
	j.FinishedAt = nil
	if err := s.store.UpdateJob(r.Context(), j); err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	j.ScheduledAt = nil
	s.queue.Enqueue(j)
	s.writeJSON(w, http.StatusAccepted, j)
}

// ---------------------------------------------------------------- schedules

func (s *Server) pageSchedules(w http.ResponseWriter, r *http.Request) {
	d := s.baseData(r)
	d.Title = i18n.T(d.Lang, "schedules.title")
	d.Active = "schedules"
	d.Schedules, _ = s.store.ListSchedules(r.Context(), 100)
	d.Published, _ = s.store.ListPublished(r.Context(), 30)
	d.RecentContents, _ = s.store.ListContents(r.Context(), "", 200)
	d.Flash = flashFromQuery(r)
	d.Error = errorFromQuery(r)
	s.renderPage(w, r, "schedules", d)
}

func (s *Server) apiSchedules(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListSchedules(r.Context(), 100)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range list {
		list[i].PublishHeaders = ""
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) apiScheduleCreate(w http.ResponseWriter, r *http.Request) {
	var p struct {
		ContentID   int64  `json:"content_id"`
		TargetURL   string `json:"target_url"`
		ScheduledAt string `json:"scheduled_at"`
		Headers     string `json:"headers"`
		AuthBearer  string `json:"auth_bearer"`
	}
	if err := decodeJSON(r, &p); err != nil {
		s.writeErr(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	if p.ContentID <= 0 {
		s.writeErr(w, http.StatusBadRequest, "konten wajib dipilih")
		return
	}
	c, err := s.store.GetContent(r.Context(), p.ContentID)
	if err != nil {
		s.writeErr(w, http.StatusBadRequest, "konten tidak ditemukan")
		return
	}
	if !strings.HasPrefix(p.TargetURL, "http://") && !strings.HasPrefix(p.TargetURL, "https://") {
		s.writeErr(w, http.StatusBadRequest, "target URL harus http:// atau https://")
		return
	}
	at, err := time.Parse(time.RFC3339, p.ScheduledAt)
	if err != nil {
		at, err = time.ParseInLocation("2006-01-02T15:04", p.ScheduledAt, time.Local)
		if err != nil {
			s.writeErr(w, http.StatusBadRequest, "format waktu tidak valid (pakai RFC3339 atau 2006-01-02T15:04)")
			return
		}
	}
	if at.Before(time.Now().Add(-1 * time.Minute)) {
		s.writeErr(w, http.StatusBadRequest, "waktu publikasi tidak boleh di masa lalu")
		return
	}
	headers := map[string]string{}
	if p.AuthBearer != "" {
		headers["Authorization"] = "Bearer " + p.AuthBearer
	}
	if strings.TrimSpace(p.Headers) != "" {
		var extra map[string]string
		if err := json.Unmarshal([]byte(p.Headers), &extra); err != nil {
			s.writeErr(w, http.StatusBadRequest, "headers harus berupa objek JSON string")
			return
		}
		for k, v := range extra {
			headers[k] = v
		}
	}
	headersJSON, _ := json.Marshal(headers)
	if p.AuthBearer != "" {
		// Header rahasia (Authorization) dienkripsi agar tidak tersimpan terbuka.
		enc, err := s.box.Encrypt(string(headersJSON))
		if err == nil {
			headersJSON = []byte(`{"__enc":` + quoteJSON(enc) + `}`)
		}
	}
	id, err := s.store.CreatePublishSchedule(r.Context(), c.ID, 0, p.TargetURL, string(headersJSON), at, c.Title)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.store.AuditLog(r.Context(), general.ActionScheduleCreate, fmt.Sprintf("%s -> %s", c.Title, p.TargetURL), currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusCreated, map[string]any{"id": id, "scheduled_at": at.Format(time.RFC3339)})
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (s *Server) apiScheduleDelete(w http.ResponseWriter, r *http.Request) {
	id := parseInt(r.PathValue("id"))
	j, err := s.store.GetJob(r.Context(), id)
	if err != nil || j.Kind != general.JobPublish {
		s.writeErr(w, http.StatusNotFound, "jadwal tidak ditemukan")
		return
	}
	if j.Status == general.JobPending {
		j.Status = general.JobFailed
		j.ErrorMessage = "dibatalkan pengguna"
		j.PublishStatus = "cancelled"
		fin := now()
		j.FinishedAt = &fin
		_ = s.store.UpdateJob(r.Context(), j)
	}
	_ = s.store.AuditLog(r.Context(), general.ActionScheduleDelete, fmt.Sprintf("job %d", id), currentUsername(r), clientIP(r))
	s.writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiPublished(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListPublished(r.Context(), 50)
	if err != nil {
		s.writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

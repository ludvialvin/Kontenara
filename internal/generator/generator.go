// Package generator mengorkestrasi pembuatan konten teks, video, dan audio
// dengan menyimpan hasil ke database dan direktori unggahan.
package generator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"kontenara/internal/database"
	"kontenara/internal/general"
	"kontenara/internal/provider"
)

// Service mengkoordinasikan generate dan penyimpanan.
type Service struct {
	store     *database.Store
	conn      *provider.ConnectorImpl
	uploadDir string
}

// New membuat layanan generator.
func New(store *database.Store, uploadDir string) *Service {
	return &Service{store: store, conn: provider.NewConnector(), uploadDir: uploadDir}
}

// RequestText adalah masukan untuk generate konten teks.
type RequestText struct {
	ProviderID int64
	UserID     int64
	Title      string
	Prompt     string
	Format     string
	Template   string
	Language   string
	Tone       string
	Model      string
	Tags       []string
	Folder     string
	MaxTokens  int
}

// RefineRequest adalah masukan untuk refine konten yang sudah ada.
type RefineRequest struct {
	ContentID   int64
	ProviderID  int64
	UserID      int64
	Instruction string
	Language    string
	Template    string
	Model       string
}

// EstimateCost menghitung perkiraan biaya (USD) dari harga provider.
// Teks memakai harga per 1M token (input/output); media memakai harga
// per video / per detik.
func EstimateCost(kind, model string, tokensIn, tokensOut int64, duration int, price general.ModelPrice) float64 {
	usd := 0.0
	switch kind {
	case general.KindText:
		usd += float64(tokensIn)/1e6*price.Input + float64(tokensOut)/1e6*price.Output
		if usd == 0 && tokensIn+tokensOut > 0 && (price.Input > 0 || price.Output > 0) {
			usd += float64(tokensIn+tokensOut) / 1e6 * price.Input
		}
	case general.KindVideo:
		usd += price.PerVideo
		if price.PerSecond > 0 && duration > 0 {
			usd += price.PerSecond * float64(duration)
		}
	case general.KindAudio:
		if price.PerSecond > 0 && duration > 0 {
			usd += price.PerSecond * float64(duration)
		} else {
			usd += price.PerVideo
		}
	}
	if usd < 0 {
		usd = 0
	}
	return usd
}

// PriceFor mengambil harga model dari provider, fallback ke global prices.
func (s *Service) PriceFor(ctx context.Context, p *general.Provider, kind, model string) float64 {
	if p != nil && p.Prices != nil {
		if mp, ok := p.Prices[model]; ok {
			return EstimateCost(kind, model, 0, 0, 0, mp)
		}
	}
	st, err := s.store.GetSettingsV2(ctx)
	if err == nil {
		if pp, ok := st.Prices[fmt.Sprint(p.ID)]; ok {
			if mp, ok := pp.Models[model]; ok {
				return EstimateCost(kind, model, 0, 0, 0, mp)
			}
		}
	}
	return 0
}

// CostFor menghitung biaya lengkap dari pemakaian token/pemakaian media.
func (s *Service) CostFor(ctx context.Context, p *general.Provider, kind, model string, tokensIn, tokensOut int64, duration int) float64 {
	if p != nil && p.Prices != nil {
		if mp, ok := p.Prices[model]; ok {
			return EstimateCost(kind, model, tokensIn, tokensOut, duration, mp)
		}
	}
	st, err := s.store.GetSettingsV2(ctx)
	if err == nil {
		if pp, ok := st.Prices[fmt.Sprint(p.ID)]; ok {
			if mp, ok := pp.Models[model]; ok {
				return EstimateCost(kind, model, tokensIn, tokensOut, duration, mp)
			}
		}
	}
	return 0
}

// RecordUsage mencatat pemakaian ke ledger.
func (s *Service) RecordUsage(ctx context.Context, userID int64, kind, action string, p *general.Provider, model string, tokens int64, cost float64) {
	entry := &general.UsageEntry{UserID: userID, Kind: kind, Action: action, Model: model, Tokens: tokens, CostUSD: cost, CreatedAt: time.Now()}
	if p != nil {
		entry.ProviderID = p.ID
		entry.ProviderName = p.Name
	}
	_ = s.store.RecordUsage(ctx, entry)
}

// ErrNoProvider dikembalikan bila tidak ada provider aktif yang cocok.
var ErrNoProvider = errors.New("tidak ada provider aktif yang mendukung permintaan ini")

// PickProvider memilih provider aktif berdasarkan id atau yang pertama mendukung kind.
func (s *Service) PickProvider(ctx context.Context, id int64, kind string) (*general.Provider, error) {
	if id > 0 {
		p, err := s.store.GetProvider(ctx, id)
		if err != nil {
			return nil, err
		}
		if !p.Enabled {
			return nil, provider.ErrDisabled
		}
		if !provider.Supports(p, kind) {
			return nil, provider.ErrNotSupported
		}
		return p, nil
	}
	list, err := s.store.ListProviders(ctx)
	if err != nil {
		return nil, err
	}
	var fallback *general.Provider
	for i := range list {
		if !list[i].Enabled || !provider.Supports(&list[i], kind) {
			continue
		}
		if kind == general.KindText {
			return &list[i], nil
		}
		if fallback == nil {
			fallback = &list[i]
		}
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, ErrNoProvider
}

// GenerateText membuat konten teks lalu menyimpannya.
func (s *Service) GenerateText(ctx context.Context, req RequestText) (*general.Content, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("prompt tidak boleh kosong")
	}
	p, err := s.PickProvider(ctx, req.ProviderID, general.KindText)
	if err != nil {
		return nil, err
	}
	pr := provider.Request{Title: req.Title, Prompt: req.Prompt, Format: defaultStr(req.Format, "blog"), Language: defaultStr(req.Language, "en"), Tone: defaultStr(req.Tone, "professional"), Model: req.Model, Template: req.Template, MaxTokens: req.MaxTokens}
	// Terapkan template prompt bawaan bila dipilih dan prompt pengguna kosong
	// atau sebagai instruksi tambahan.
	if req.Template != "" {
		if tpl, ok := provider.FindTemplate(req.Template); ok {
			if pr.Format == "" || req.Format == "" {
				pr.Format = tpl.Format
			}
			if req.Tone == "" {
				pr.Tone = tpl.Tone
			}
		}
	}
	res, err := s.conn.GenerateText(ctx, p, pr)
	if err != nil {
		return nil, err
	}
	c, err := s.saveText(ctx, req, p, pr, res)
	if err != nil {
		return nil, err
	}
	s.RecordUsage(ctx, req.UserID, general.KindText, "generate", p, pr.Model, res.Usage.TotalTokens, s.costFor(ctx, p, general.KindText, pr.Model, res.Usage, 0))
	return c, nil
}

func (s *Service) costFor(ctx context.Context, p *general.Provider, kind, model string, usage provider.Usage, duration int) float64 {
	return s.CostFor(ctx, p, kind, model, usage.PromptTokens, usage.CompletionTokens, duration)
}

func (s *Service) saveText(ctx context.Context, req RequestText, p *general.Provider, pr provider.Request, res *provider.Result) (*general.Content, error) {
	body := res.Body
	if strings.TrimSpace(body) == "" {
		return nil, errors.New("provider mengembalikan teks kosong")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = deriveTitle(body, pr.Prompt)
	}
	seo := provider.SuggestSEO(title, body)
	c := &general.Content{
		Kind: general.KindText, Title: title, Prompt: req.Prompt,
		Format: pr.Format, Template: req.Template, Language: pr.Language, Tone: pr.Tone,
		Body: body, WordCount: CountWords(body), ProviderID: p.ID,
		ProviderName: p.Name, Status: general.StatusReady,
		MetaTitle: seo.MetaTitle, MetaDesc: seo.MetaDesc, Keywords: strings.Join(seo.Keywords, ", "),
		Tags: normalizeTags(req.Tags), Folder: strings.TrimSpace(req.Folder),
	}
	id, err := s.store.CreateContent(ctx, c)
	if err != nil {
		return nil, err
	}
	c.ID = id
	return c, nil
}

// Refine mengganti isi konten dengan versi hasil refine oleh AI.
func (s *Service) Refine(ctx context.Context, req RefineRequest) (*general.Content, error) {
	if strings.TrimSpace(req.Instruction) == "" {
		return nil, errors.New("instruksi refine wajib diisi")
	}
	c, err := s.store.GetContent(ctx, req.ContentID)
	if err != nil {
		return nil, err
	}
	p, err := s.PickProvider(ctx, req.ProviderID, general.KindText)
	if err != nil {
		return nil, err
	}
	lang := req.Language
	if lang == "" {
		lang = c.Language
	}
	pr := provider.Request{Title: c.Title, Format: c.Format, Template: req.Template, Language: lang, Tone: c.Tone, Model: req.Model, RefineOf: c.Body, Instruction: req.Instruction}
	res, err := s.conn.GenerateText(ctx, p, pr)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(res.Body) == "" {
		return nil, errors.New("provider mengembalikan teks kosong")
	}
	c.Body = res.Body
	c.WordCount = CountWords(c.Body)
	c.Language = lang
	c.ProviderID = p.ID
	c.ProviderName = p.Name
	seo := provider.SuggestSEO(c.Title, c.Body)
	c.MetaTitle, c.MetaDesc, c.Keywords = seo.MetaTitle, seo.MetaDesc, strings.Join(seo.Keywords, ", ")
	if err := s.store.UpdateContent(ctx, c); err != nil {
		return nil, err
	}
	s.RecordUsage(ctx, req.UserID, general.KindText, "refine", p, pr.Model, res.Usage.TotalTokens, s.costFor(ctx, p, general.KindText, pr.Model, res.Usage, 0))
	return c, nil
}

// GenerateTextStream menghasilkan teks secara streaming; bila provider tidak
// mendukung streaming, fallback ke panggilan biasa lalu mengirim potongan.
func (s *Service) GenerateTextStream(ctx context.Context, req RequestText, fn provider.StreamFunc) (*general.Content, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("prompt tidak boleh kosong")
	}
	p, err := s.PickProvider(ctx, req.ProviderID, general.KindText)
	if err != nil {
		return nil, err
	}
	pr := provider.Request{Title: req.Title, Prompt: req.Prompt, Format: defaultStr(req.Format, "blog"), Language: defaultStr(req.Language, "en"), Tone: defaultStr(req.Tone, "professional"), Model: req.Model, Template: req.Template, MaxTokens: req.MaxTokens}
	res, err := s.conn.GenerateTextStream(ctx, p, pr, fn)
	if err != nil {
		if !errors.Is(err, provider.ErrNotSupported) {
			return nil, err
		}
		res, err = s.conn.GenerateText(ctx, p, pr)
		if err != nil {
			return nil, err
		}
		if fn != nil && res.Body != "" {
			if ferr := fn(res.Body); ferr != nil {
				return nil, ferr
			}
		}
	}
	c, err := s.saveText(ctx, req, p, pr, res)
	if err != nil {
		return nil, err
	}
	s.RecordUsage(ctx, req.UserID, general.KindText, "stream", p, pr.Model, res.Usage.TotalTokens, s.costFor(ctx, p, general.KindText, pr.Model, res.Usage, 0))
	return c, nil
}

// GenerateForStream mengalirkan teks tanpa menyimpan ke database (dipakai SSE
// saat pengguna hanya ingin melihat preview lalu menyimpan sendiri).
func (s *Service) StreamPreview(ctx context.Context, req RequestText, fn provider.StreamFunc) (*provider.Result, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return nil, errors.New("prompt tidak boleh kosong")
	}
	p, err := s.PickProvider(ctx, req.ProviderID, general.KindText)
	if err != nil {
		return nil, err
	}
	pr := provider.Request{Title: req.Title, Prompt: req.Prompt, Format: defaultStr(req.Format, "blog"), Language: defaultStr(req.Language, "en"), Tone: defaultStr(req.Tone, "professional"), Model: req.Model, Template: req.Template, MaxTokens: req.MaxTokens}
	res, err := s.conn.GenerateTextStream(ctx, p, pr, fn)
	if err != nil {
		if errors.Is(err, provider.ErrNotSupported) {
			res, err = s.conn.GenerateText(ctx, p, pr)
			if err == nil && fn != nil && res.Body != "" {
				_ = fn(res.Body)
			}
		}
		if err != nil {
			return nil, err
		}
	}
	res.Meta = ensureMeta(res.Meta)
	res.Meta["provider_id"] = fmt.Sprint(p.ID)
	res.Meta["provider_name"] = p.Name
	res.Meta["model"] = pr.Model
	return res, nil
}

func ensureMeta(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func normalizeTags(tags []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		t = strings.TrimSpace(strings.TrimPrefix(t, "#"))
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	return out
}

// ParseTags memecah string "a, b, c" menjadi daftar tag unik.
func ParseTags(s string) []string {
	return normalizeTags(strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }))
}

// GenerateVideo membuat aset video dari provider aktif.
func (s *Service) GenerateVideo(ctx context.Context, providerID int64, title, prompt string, duration int, aspect string) (*general.Asset, error) {
	return s.GenerateVideoWithImage(ctx, providerID, title, prompt, duration, aspect, "", nil, "")
}

// GenerateVideoWithImage membuat video dengan gambar referensi opsional.
func (s *Service) GenerateVideoWithImage(ctx context.Context, providerID int64, title, prompt string, duration int, aspect, refPath string, refBytes []byte, refMime string) (*general.Asset, error) {
	if strings.TrimSpace(prompt) == "" {
		return nil, errors.New("prompt tidak boleh kosong")
	}
	p, err := s.PickProvider(ctx, providerID, general.KindVideo)
	if err != nil {
		return nil, err
	}
	res, err := s.conn.GenerateVideo(ctx, p, provider.Request{Title: title, Prompt: prompt, Duration: duration, Aspect: aspect, ImageRef: refBytes, ImageMime: refMime})
	if err != nil {
		return nil, err
	}
	a, err := s.storeAsset(ctx, general.KindVideo, title, prompt, p, res, duration)
	if err != nil {
		return nil, err
	}
	if refPath != "" {
		a.ReferenceImage = refPath
		_ = s.store.UpdateAsset(ctx, a)
	}
	return a, nil
}

// GenerateAudio membuat aset audio TTS.
func (s *Service) GenerateAudio(ctx context.Context, providerID int64, title, prompt, voice string, duration int) (*general.Asset, error) {
	if strings.TrimSpace(prompt) == "" {
		return nil, errors.New("prompt tidak boleh kosong")
	}
	p, err := s.PickProvider(ctx, providerID, general.KindAudio)
	if err != nil {
		return nil, err
	}
	res, err := s.conn.GenerateAudio(ctx, p, provider.Request{Title: title, Prompt: prompt, Voice: voice, Duration: duration})
	if err != nil {
		return nil, err
	}
	return s.storeAsset(ctx, general.KindAudio, title, prompt, p, res, duration)
}

func (s *Service) storeAsset(ctx context.Context, kind, title, prompt string, p *general.Provider, res *provider.Result, duration int) (*general.Asset, error) {
	data := res.Audio
	if len(data) == 0 {
		data = res.Video
	}
	mime := res.Mime
	if len(data) == 0 && res.MediaURL != "" {
		// Unduh media dari URL eksternal agar tersimpan lokal.
		dl, ct, err := s.fetchURL(ctx, res.MediaURL)
		if err != nil {
			return nil, fmt.Errorf("mengunduh media: %w", err)
		}
		data = dl
		if mime == "" {
			mime = ct
		}
	}
	if len(data) == 0 {
		return nil, errors.New("provider tidak mengembalikan media yang bisa disimpan")
	}
	ext := extForMime(kind, mime)
	name := randomName() + ext
	if err := os.MkdirAll(s.uploadDir, 0o750); err != nil {
		return nil, err
	}
	rel := filepath.Join(kind, name)
	full := filepath.Join(s.uploadDir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return nil, err
	}
	if err := os.WriteFile(full, data, 0o640); err != nil {
		return nil, err
	}
	a := &general.Asset{
		Kind: kind, Title: defaultStr(strings.TrimSpace(title), defaultTitle(kind, prompt)),
		Prompt: prompt, ProviderID: p.ID, ProviderName: p.Name, Model: p.Model,
		FilePath: rel, MimeType: mime, FileSize: int64(len(data)),
		DurationSeconds: duration, Meta: res.Meta, Status: general.StatusReady,
	}
	if a.Meta == nil {
		a.Meta = map[string]string{}
	}
	if res.MediaURL != "" {
		a.Meta["source_url"] = res.MediaURL
	}
	id, err := s.store.CreateAsset(ctx, a)
	if err != nil {
		_ = os.Remove(full)
		return nil, err
	}
	a.ID = id
	return a, nil
}

func (s *Service) fetchURL(ctx context.Context, url string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, "", err
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// DeleteAssetFile menghapus berkas fisik untuk aset.
func (s *Service) DeleteAssetFile(a *general.Asset) {
	if a == nil || a.FilePath == "" {
		return
	}
	clean := filepath.Clean(a.FilePath)
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return
	}
	_ = os.Remove(filepath.Join(s.uploadDir, clean))
}

// UploadDir mengembalikan direktori unggahan.
func (s *Service) UploadDir() string { return s.uploadDir }

// ---------------------------------------------------------------- util

// CountWords menghitung kata pada teks.
func CountWords(s string) int {
	return len(strings.Fields(s))
}

// WordCountRunes menghitung jumlah karakter (untuk batas aman).
func SanitizeTitle(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 120 {
		r := []rune(s)
		s = string(r[:120])
	}
	return s
}

func deriveTitle(body, prompt string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#"))
		if line != "" {
			if utf8.RuneCountInString(line) > 80 {
				r := []rune(line)
				line = string(r[:80])
			}
			return line
		}
	}
	t := strings.TrimSpace(prompt)
	if len(t) > 60 {
		t = t[:60]
	}
	return defaultStr(t, "Untitled Content")
}

func defaultTitle(kind, prompt string) string {
	t := strings.TrimSpace(prompt)
	if len(t) > 60 {
		t = t[:60]
	}
	if t == "" {
		t = "Untitled " + kind
	}
	return t
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func randomName() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func extForMime(kind, mime string) string {
	switch {
	case strings.Contains(mime, "wav"):
		return ".wav"
	case strings.Contains(mime, "ogg"), strings.Contains(mime, "opus"):
		return ".ogg"
	case strings.Contains(mime, "webm"):
		return ".webm"
	case strings.Contains(mime, "quicktime"):
		return ".mov"
	case strings.Contains(mime, "mp4"):
		if kind == general.KindAudio {
			return ".m4a"
		}
		return ".mp4"
	case strings.Contains(mime, "mpeg"), strings.Contains(mime, "mp3"):
		if kind == general.KindAudio {
			return ".mp3"
		}
		return ".mp4"
	case kind == general.KindAudio:
		return ".mp3"
	default:
		return ".mp4"
	}
}

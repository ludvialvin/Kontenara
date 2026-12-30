// Package provider mendefinisikan katalog provider AI (cloud & lokal) serta
// antarmuka konektor untuk generate teks, video, dan audio.
package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"kontenara/internal/general"
)

// ErrNotSupported dikembalikan bila provider tidak mendukung jenis media.
var ErrNotSupported = errors.New("provider tidak mendukung jenis media ini")

// ErrDisabled dikembalikan bila provider dinonaktifkan.
var ErrDisabled = errors.New("provider dinonaktifkan")

// ErrMissingKey dikembalikan bila provider cloud tidak punya API key.
var ErrMissingKey = errors.New("API key belum diatur untuk provider ini")

// Preset adalah template kraasi provider di UI.
type Preset struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // text | video | audio | multi
	Mode     string   `json:"mode"` // cloud | local
	BaseURL  string   `json:"base_url"`
	Model    string   `json:"model"`
	NeedsKey bool     `json:"needs_key"`
	Notes    string   `json:"notes"`
	Models   []string `json:"models,omitempty"`
}

// Presets mengembalikan katalog provider yang dikenal.
func Presets() []Preset {
	return []Preset{
		{Key: "openai-text", Name: "OpenAI", Kind: general.KindText, Mode: general.ModeCloud, BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini", NeedsKey: true, Notes: "Chat Completions API", Models: []string{"gpt-4o-mini", "gpt-4o", "gpt-4.1-mini"}},
		{Key: "anthropic-text", Name: "Anthropic", Kind: general.KindText, Mode: general.ModeCloud, BaseURL: "https://api.anthropic.com/v1", Model: "claude-3-5-sonnet-latest", NeedsKey: true, Notes: "Messages API", Models: []string{"claude-3-5-sonnet-latest", "claude-3-haiku-20240307"}},
		{Key: "gemini-text", Name: "Google Gemini", Kind: general.KindText, Mode: general.ModeCloud, BaseURL: "https://generativelanguage.googleapis.com/v1beta", Model: "gemini-1.5-flash", NeedsKey: true, Notes: "Generate Content API"},
		{Key: "ollama-local", Name: "Ollama (Lokal)", Kind: general.KindText, Mode: general.ModeLocal, BaseURL: "http://localhost:11434", Model: "llama3.2", NeedsKey: false, Notes: "Tanpa API key, jalankan ollama serve", Models: []string{"llama3.2", "mistral", "qwen2.5"}},
		{Key: "runway-video", Name: "Runway", Kind: general.KindVideo, Mode: general.ModeCloud, BaseURL: "https://api.dev.runwayml.com/v1", Model: "gen3a_turbo", NeedsKey: true, Notes: "Image-to-Video / Text-to-Video API"},
		{Key: "stability-video", Name: "Stability AI", Kind: general.KindVideo, Mode: general.ModeCloud, BaseURL: "https://api.stability.ai/v2beta", Model: "stable-video", NeedsKey: true, Notes: "Video generation API"},
		{Key: "local-video", Name: "Local Video Server", Kind: general.KindVideo, Mode: general.ModeLocal, BaseURL: "http://localhost:8000", Model: "local", NeedsKey: false, Notes: "Server lokal kompatibel OpenAI /v1/videos"},
		{Key: "openai-audio", Name: "OpenAI Audio", Kind: general.KindAudio, Mode: general.ModeCloud, BaseURL: "https://api.openai.com/v1", Model: "tts-1", NeedsKey: true, Notes: "Text-to-Speech API", Models: []string{"tts-1", "tts-1-hd"}},
		{Key: "elevenlabs-audio", Name: "ElevenLabs", Kind: general.KindAudio, Mode: general.ModeCloud, BaseURL: "https://api.elevenlabs.io/v1", Model: "eleven_multilingual_v2", NeedsKey: true, Notes: "Text-to-Speech API"},
		{Key: "local-audio", Name: "Local TTS (Piper/Coqui)", Kind: general.KindAudio, Mode: general.ModeLocal, BaseURL: "http://localhost:8081", Model: "local", NeedsKey: false, Notes: "Server TTS lokal dengan endpoint /v1/audio/speech"},
	}
}

// Request adalah permintaan generate yang seragam.
type Request struct {
	Title       string
	Prompt      string
	Format      string // blog | news | article
	Template    string // template prompt yang dipilih
	Language    string // en | id
	Tone        string
	ToneHint    string
	MaxTokens   int
	Duration    int // detik untuk audio/video
	Voice       string
	Aspect      string
	Model       string
	ImageRef    []byte // gambar referensi (image-to-video)
	ImageMime   string
	RefineOf    string // teks sebelumnya untuk refine
	Instruction string // instruksi refine
}

// Usage adalah pemakaian token yang dilaporkan provider.
type Usage struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
}

// Result adalah hasil generate yang seragam.
type Result struct {
	Body     string // teks untuk konten
	Title    string // judul saran (opsional)
	Audio    []byte // bytes audio
	Video    []byte // bytes video (bisa kosong jika URL)
	MediaURL string // URL media eksternal bila tidak diunduh
	Mime     string
	Duration int
	Meta     map[string]string
	Usage    Usage
	RemoteID string
}

// StreamFunc menerima potongan teks saat streaming.
type StreamFunc func(chunk string) error

// Streamer adalah konektor yang mendukung streaming teks (opsional).
type Streamer interface {
	GenerateTextStream(ctx context.Context, p *general.Provider, req Request, fn StreamFunc) (*Result, error)
}

// Connector adalah implementasi provider untuk satu jenis media.
type Connector interface {
	GenerateText(ctx context.Context, p *general.Provider, req Request) (*Result, error)
	GenerateVideo(ctx context.Context, p *general.Provider, req Request) (*Result, error)
	GenerateAudio(ctx context.Context, p *general.Provider, req Request) (*Result, error)
	Test(ctx context.Context, p *general.Provider) error
}

// HTTPClient adalah klien dengan timeout wajar untuk panggilan AI.
func HTTPClient() *http.Client {
	return &http.Client{Timeout: 120 * time.Second}
}

// ClientFor mengembalikan klien dengan timeout sesuai pengaturan provider.
func ClientFor(p *general.Provider, extra time.Duration) *http.Client {
	t := 120 * time.Second
	if p != nil && p.TimeoutSeconds > 0 {
		t = time.Duration(p.TimeoutSeconds) * time.Second
	}
	if extra > 0 {
		t += extra
	}
	return &http.Client{Timeout: t}
}

// ImagePart adalah gambar base64 untuk permintaan multimodal.
type ImagePart struct {
	Mime string
	Data []byte
}

// TrimBaseURL membersihkan URL dasar.
func TrimBaseURL(u string) string { return strings.TrimRight(strings.TrimSpace(u), "/") }

// KindForPreset mencari preset berdasarkan kunci.
func KindForPreset(key string) string {
	for _, p := range Presets() {
		if p.Key == key {
			return p.Kind
		}
	}
	return general.KindText
}

// SupportedKinds mengembalikan jenis media yang bisa dihasilkan provider.
func SupportedKinds(p *general.Provider) []string {
	kinds := []string{}
	// Provider ditandai untuk satu jenis (kind), namun provider OpenAI/Local
	// dengan base URL sama dapat melayani teks dan audio bila settings.extra_kinds diisi.
	kinds = append(kinds, p.Kind)
	if extra, ok := p.Settings["extra_kinds"]; ok {
		for _, k := range strings.Split(extra, ",") {
			k = strings.TrimSpace(k)
			if k != "" && !contains(kinds, k) {
				kinds = append(kinds, k)
			}
		}
	}
	return kinds
}

// Supports melaporkan apakah provider mendukung jenis tertentu.
func Supports(p *general.Provider, kind string) bool {
	for _, k := range SupportedKinds(p) {
		if k == kind {
			return true
		}
	}
	return false
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Errorf membungkus error dengan konteks provider.
func Errorf(p *general.Provider, format string, args ...any) error {
	return fmt.Errorf("provider %s: %s", p.Name, fmt.Sprintf(format, args...))
}

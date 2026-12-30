package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"kontenara/internal/general"
)

func TestDetectFormat(t *testing.T) {
	cases := []struct {
		p    general.Provider
		want string
	}{
		{general.Provider{BaseURL: "https://api.openai.com/v1"}, "openai"},
		{general.Provider{BaseURL: "https://api.anthropic.com/v1"}, "anthropic"},
		{general.Provider{BaseURL: "https://generativelanguage.googleapis.com/v1beta"}, "gemini"},
		{general.Provider{BaseURL: "http://localhost:11434"}, "ollama"},
		{general.Provider{BaseURL: "https://api.dev.runwayml.com/v1"}, "runway"},
		{general.Provider{BaseURL: "https://api.elevenlabs.io/v1"}, "elevenlabs"},
	}
	for _, c := range cases {
		if got := DetectFormat(&c.p); got != c.want {
			t.Errorf("DetectFormat(%s) = %s, want %s", c.p.BaseURL, got, c.want)
		}
	}
}

func TestSupportsAndExtraKinds(t *testing.T) {
	p := &general.Provider{Kind: general.KindText, Settings: map[string]string{"extra_kinds": "audio, video"}}
	if !Supports(p, general.KindText) || !Supports(p, general.KindAudio) || !Supports(p, general.KindVideo) {
		t.Fatal("provider should support text, audio and video")
	}
}

func TestOllamaGenerateText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/generate" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"llama3.2","response":"# Judul\n\nIsi artikel uji."}`))
	}))
	defer srv.Close()
	p := &general.Provider{Name: "Local", Kind: general.KindText, Mode: general.ModeLocal, BaseURL: srv.URL, Model: "llama3.2"}
	res, err := NewConnector().GenerateText(context.Background(), p, Request{Prompt: "topik", Format: "blog", Language: "id", Tone: "professional"})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if res.Body == "" || res.Meta["model"] != "llama3.2" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestOpenAIGenerateTextRequiresKey(t *testing.T) {
	p := &general.Provider{Name: "Cloud", Kind: general.KindText, Mode: general.ModeCloud, BaseURL: "http://example.invalid"}
	if _, err := NewConnector().GenerateText(context.Background(), p, Request{Prompt: "x"}); err != ErrMissingKey {
		t.Fatalf("expected ErrMissingKey, got %v", err)
	}
}

func TestOpenAIAudioSpeech(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/speech" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("fake-mp3-bytes"))
	}))
	defer srv.Close()
	p := &general.Provider{Name: "TTS", Kind: general.KindAudio, Mode: general.ModeCloud, BaseURL: srv.URL, APIKey: "sk-test"}
	res, err := NewConnector().GenerateAudio(context.Background(), p, Request{Prompt: "halo", Voice: "alloy"})
	if err != nil {
		t.Fatalf("audio: %v", err)
	}
	if string(res.Audio) != "fake-mp3-bytes" || res.Mime != "audio/mpeg" {
		t.Fatalf("unexpected audio result: %+v", res)
	}
}

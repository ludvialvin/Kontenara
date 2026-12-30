package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"kontenara/internal/general"
)

// ConnectorImpl adalah implementasi konektor generik berbasis profiler.
type ConnectorImpl struct {
	client *http.Client
}

// NewConnector membuat konektor dengan HTTP client standar.
func NewConnector() *ConnectorImpl { return &ConnectorImpl{client: HTTPClient()} }

// withTimeout membuat klien dengan timeout lebih panjang untuk media.
func (c *ConnectorImpl) longClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Minute}
}

// DetectFormat mengembalikan format protokol berdasarkan provider/URL.
func DetectFormat(p *general.Provider) string {
	base := strings.ToLower(p.BaseURL)
	key := strings.ToLower(p.Name)
	switch {
	case strings.Contains(base, "anthropic") || strings.Contains(key, "anthropic") || strings.Contains(key, "claude"):
		return "anthropic"
	case strings.Contains(base, "generativelanguage.googleapis.com") || strings.Contains(key, "gemini"):
		return "gemini"
	case strings.Contains(base, "11434") || strings.Contains(key, "ollama"):
		return "ollama"
	case p.Mode == general.ModeLocal && !strings.HasSuffix(base, "/v1") && !strings.Contains(base, "ollama"):
		// Endpoint lokal tanpa /v1 dianggap Ollama/API generik lokal.
		return "ollama"
	case strings.Contains(base, "runwayml"):
		return "runway"
	case strings.Contains(base, "stability"):
		return "stability"
	case strings.Contains(base, "elevenlabs"):
		return "elevenlabs"
	default:
		return "openai"
	}
}

// ---------------------------------------------------------------- teks

// GenerateText menghasilkan teks melalui API yang sesuai format.
func (c *ConnectorImpl) GenerateText(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	switch DetectFormat(p) {
	case "anthropic":
		return c.textAnthropic(ctx, p, req)
	case "gemini":
		return c.textGemini(ctx, p, req)
	case "ollama":
		return c.textOllama(ctx, p, req)
	default:
		return c.textOpenAI(ctx, p, req)
	}
}

func buildTextPrompt(req Request) string {
	var b strings.Builder
	b.WriteString("You are a professional content writer. ")
	lang := languageName(req.Language)
	b.WriteString(fmt.Sprintf("Write a %s in %s with a %s tone.", req.Format, lang, req.Tone))
	if req.Template != "" {
		if tpl, ok := FindTemplate(req.Template); ok {
			b.WriteString("\n\nTemplate instruction: " + tpl.Prompt)
		}
	}
	if req.Instruction != "" && req.RefineOf != "" {
		b.WriteString("\n\nExisting content to refine:\n" + req.RefineOf)
		b.WriteString("\n\nRefinement instruction: " + req.Instruction)
		b.WriteString("\nReturn the full revised content only, without explanation.")
	} else {
		if req.Prompt != "" {
			b.WriteString("\n\nTopic: " + req.Prompt)
		}
		b.WriteString("\n\nReturn well-structured markdown with a clear title, introduction, subheadings, body paragraphs, and a conclusion. Do not wrap in code fences.")
	}
	return b.String()
}

func languageName(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "id", "indonesian", "bahasa indonesia":
		return "Bahasa Indonesia"
	case "en", "":
		return "English"
	}
	return code
}

func (c *ConnectorImpl) textOpenAI(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	if p.APIKey == "" && p.Mode == general.ModeCloud {
		return nil, ErrMissingKey
	}
	body := map[string]any{
		"model":    modelOf(p, req, "gpt-4o-mini"),
		"messages": []map[string]string{{"role": "user", "content": buildTextPrompt(req)}},
		"stream":   false,
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	raw, err := c.postJSON(ctx, TrimBaseURL(p.BaseURL)+"/chat/completions", p.APIKey, body)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Model string `json:"model"`
		Usage Usage  `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Choices) == 0 {
		return nil, errors.New("respon API tidak berisi pilihan")
	}
	return &Result{Body: strings.TrimSpace(parsed.Choices[0].Message.Content), Meta: map[string]string{"model": parsed.Model}, Usage: parsed.Usage}, nil
}

// GenerateTextStream mengalirkan teks untuk provider OpenAI-kompatibel dan
// Ollama. Provider lain tidak mendukung streaming (mengembalikan ErrNotSupported).
func (c *ConnectorImpl) GenerateTextStream(ctx context.Context, p *general.Provider, req Request, fn StreamFunc) (*Result, error) {
	switch DetectFormat(p) {
	case "openai":
		return c.streamOpenAI(ctx, p, req, fn)
	case "ollama":
		return c.streamOllama(ctx, p, req, fn)
	default:
		return nil, ErrNotSupported
	}
}

func (c *ConnectorImpl) streamOpenAI(ctx context.Context, p *general.Provider, req Request, fn StreamFunc) (*Result, error) {
	if p.APIKey == "" && p.Mode == general.ModeCloud {
		return nil, ErrMissingKey
	}
	model := modelOf(p, req, "gpt-4o-mini")
	body := map[string]any{
		"model":    model,
		"messages": []map[string]string{{"role": "user", "content": buildTextPrompt(req)}},
		"stream":   true,
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	buf, _ := json.Marshal(body)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, TrimBaseURL(p.BaseURL)+"/chat/completions", bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := ClientFor(p, 5*time.Minute).Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var out strings.Builder
	var usage Usage
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *Usage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Usage != nil {
			usage = *chunk.Usage
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" {
				out.WriteString(ch.Delta.Content)
				if fn != nil {
					if err := fn(ch.Delta.Content); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return nil, errors.New("respon streaming kosong")
	}
	return &Result{Body: text, Meta: map[string]string{"model": model}, Usage: usage}, nil
}

func (c *ConnectorImpl) streamOllama(ctx context.Context, p *general.Provider, req Request, fn StreamFunc) (*Result, error) {
	model := modelOf(p, req, "llama3.2")
	body := map[string]any{
		"model":  model,
		"prompt": buildTextPrompt(req),
		"stream": true,
	}
	buf, _ := json.Marshal(body)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, TrimBaseURL(p.BaseURL)+"/api/generate", bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := ClientFor(p, 5*time.Minute).Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	dec := json.NewDecoder(resp.Body)
	var out strings.Builder
	var usage Usage
	for {
		var chunk struct {
			Response        string `json:"response"`
			Done            bool   `json:"done"`
			PromptEvalCount int64  `json:"prompt_eval_count"`
			EvalCount       int64  `json:"eval_count"`
		}
		if err := dec.Decode(&chunk); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		if chunk.Response != "" {
			out.WriteString(chunk.Response)
			if fn != nil {
				if err := fn(chunk.Response); err != nil {
					return nil, err
				}
			}
		}
		if chunk.Done {
			usage = Usage{PromptTokens: chunk.PromptEvalCount, CompletionTokens: chunk.EvalCount, TotalTokens: chunk.PromptEvalCount + chunk.EvalCount}
			break
		}
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return nil, errors.New("respon streaming kosong")
	}
	return &Result{Body: text, Meta: map[string]string{"model": model}, Usage: usage}, nil
}

func (c *ConnectorImpl) textOllama(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	base := TrimBaseURL(p.BaseURL)
	body := map[string]any{
		"model":  modelOf(p, req, "llama3.2"),
		"prompt": buildTextPrompt(req),
		"stream": false,
	}
	raw, err := c.postJSON(ctx, base+"/api/generate", "", body)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Response        string `json:"response"`
		Model           string `json:"model"`
		PromptEvalCount int64  `json:"prompt_eval_count"`
		EvalCount       int64  `json:"eval_count"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if strings.TrimSpace(parsed.Response) == "" {
		return nil, errors.New("respon Ollama kosong")
	}
	return &Result{Body: strings.TrimSpace(parsed.Response), Meta: map[string]string{"model": parsed.Model},
		Usage: Usage{PromptTokens: parsed.PromptEvalCount, CompletionTokens: parsed.EvalCount, TotalTokens: parsed.PromptEvalCount + parsed.EvalCount}}, nil
}

func (c *ConnectorImpl) textAnthropic(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	if p.APIKey == "" {
		return nil, ErrMissingKey
	}
	body := map[string]any{
		"model":      modelOf(p, req, "claude-3-5-sonnet-latest"),
		"max_tokens": 4096,
		"messages":   []map[string]string{{"role": "user", "content": buildTextPrompt(req)}},
	}
	raw, err := c.postJSONWith(ctx, TrimBaseURL(p.BaseURL)+"/messages", p.APIKey, map[string]string{"x-api-key": p.APIKey, "anthropic-version": "2023-06-01"}, body)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		Model string `json:"model"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Content) == 0 {
		return nil, errors.New("respon Anthropic kosong")
	}
	usage := Usage{PromptTokens: parsed.Usage.InputTokens, CompletionTokens: parsed.Usage.OutputTokens, TotalTokens: parsed.Usage.InputTokens + parsed.Usage.OutputTokens}
	return &Result{Body: strings.TrimSpace(parsed.Content[0].Text), Meta: map[string]string{"model": parsed.Model}, Usage: usage}, nil
}

func (c *ConnectorImpl) textGemini(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	if p.APIKey == "" {
		return nil, ErrMissingKey
	}
	model := modelOf(p, req, "gemini-1.5-flash")
	url := TrimBaseURL(p.BaseURL) + "/models/" + model + ":generateContent?key=" + p.APIKey
	body := map[string]any{
		"contents": []map[string]any{{"parts": []map[string]string{{"text": buildTextPrompt(req)}}}},
	}
	raw, err := c.postJSON(ctx, url, "", body)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int64 `json:"promptTokenCount"`
			CandidatesTokenCount int64 `json:"candidatesTokenCount"`
			TotalTokenCount      int64 `json:"totalTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return nil, errors.New("respon Gemini kosong")
	}
	usage := Usage{PromptTokens: parsed.UsageMetadata.PromptTokenCount, CompletionTokens: parsed.UsageMetadata.CandidatesTokenCount, TotalTokens: parsed.UsageMetadata.TotalTokenCount}
	return &Result{Body: strings.TrimSpace(parsed.Candidates[0].Content.Parts[0].Text), Meta: map[string]string{"model": model}, Usage: usage}, nil
}

// ---------------------------------------------------------------- audio

// GenerateAudio menghasilkan audio TTS.
func (c *ConnectorImpl) GenerateAudio(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	switch DetectFormat(p) {
	case "elevenlabs":
		return c.audioElevenLabs(ctx, p, req)
	default:
		return c.audioOpenAI(ctx, p, req)
	}
}

func (c *ConnectorImpl) audioOpenAI(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	if p.APIKey == "" && p.Mode == general.ModeCloud {
		return nil, ErrMissingKey
	}
	body := map[string]any{
		"model":           modelOf(p, req, "tts-1"),
		"input":           req.Prompt,
		"voice":           voiceOf(req),
		"response_format": "mp3",
	}
	url := TrimBaseURL(p.BaseURL) + "/audio/speech"
	raw, contentType, err := c.postJSONRaw(ctx, url, p.APIKey, body)
	if err != nil {
		return nil, err
	}
	if strings.Contains(contentType, "json") {
		return nil, fmt.Errorf("respon audio tidak valid: %s", truncateStr(string(raw), 200))
	}
	return &Result{Audio: raw, Mime: "audio/mpeg"}, nil
}

func (c *ConnectorImpl) audioElevenLabs(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	if p.APIKey == "" {
		return nil, ErrMissingKey
	}
	voice := voiceOf(req)
	url := TrimBaseURL(p.BaseURL) + "/text-to-speech/" + voice
	body := map[string]any{"text": req.Prompt, "model_id": modelOf(p, req, "eleven_multilingual_v2")}
	raw, contentType, err := c.postJSONRawWith(ctx, url, p.APIKey, map[string]string{"xi-api-key": p.APIKey}, body)
	if err != nil {
		return nil, err
	}
	if strings.Contains(contentType, "json") {
		return nil, fmt.Errorf("respon audio tidak valid: %s", truncateStr(string(raw), 200))
	}
	return &Result{Audio: raw, Mime: "audio/mpeg"}, nil
}

// ---------------------------------------------------------------- video

// GenerateVideo menghasilkan video (inline atau URL).
func (c *ConnectorImpl) GenerateVideo(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	switch DetectFormat(p) {
	case "runway":
		return c.videoRunway(ctx, p, req)
	case "stability":
		return c.videoStability(ctx, p, req)
	default:
		return c.videoOpenAICompatible(ctx, p, req)
	}
}

// videoOpenAICompatible memakai endpoint gaya generik (Sora/Compatible/ lokal).
func (c *ConnectorImpl) videoOpenAICompatible(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	if p.APIKey == "" && p.Mode == general.ModeCloud {
		return nil, ErrMissingKey
	}
	body := map[string]any{
		"model":   modelOf(p, req, "video-gen"),
		"prompt":  req.Prompt,
		"seconds": durationOf(req, 5),
		"size":    aspectOf(req),
	}
	if len(req.ImageRef) > 0 {
		body["image"] = "data:" + defaultStr(req.ImageMime, "image/png") + ";base64," + base64.StdEncoding.EncodeToString(req.ImageRef)
	}
	raw, contentType, err := c.postJSONRaw(ctx, TrimBaseURL(p.BaseURL)+"/videos/generations", p.APIKey, body)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(contentType, "video/") {
		return &Result{Video: raw, Mime: contentType}, nil
	}
	if res, ok := hasRemoteTask(raw); ok {
		return c.pollTask(ctx, p, res.RemoteID, res.Meta["poll_url"])
	}
	return parseMediaResponse(raw)
}

func (c *ConnectorImpl) videoRunway(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	if p.APIKey == "" {
		return nil, ErrMissingKey
	}
	body := map[string]any{
		"model":      modelOf(p, req, "gen3a_turbo"),
		"promptText": req.Prompt,
		"duration":   durationOf(req, 5),
		"ratio":      aspectOf(req),
	}
	if len(req.ImageRef) > 0 {
		body["promptImage"] = "data:" + defaultStr(req.ImageMime, "image/png") + ";base64," + base64.StdEncoding.EncodeToString(req.ImageRef)
	}
	raw, _, err := c.postJSONRawWith(ctx, TrimBaseURL(p.BaseURL)+"/image_to_video", p.APIKey, map[string]string{"X-Runway-Version": "2024-11-06"}, body)
	if err != nil {
		return nil, err
	}
	if res, ok := hasRemoteTask(raw); ok {
		return c.pollTask(ctx, p, res.RemoteID, TrimBaseURL(p.BaseURL)+"/tasks/"+res.RemoteID)
	}
	return parseMediaResponse(raw)
}

func (c *ConnectorImpl) videoStability(ctx context.Context, p *general.Provider, req Request) (*Result, error) {
	if p.APIKey == "" {
		return nil, ErrMissingKey
	}
	body := map[string]any{"prompt": req.Prompt}
	if len(req.ImageRef) > 0 {
		body["image"] = base64.StdEncoding.EncodeToString(req.ImageRef)
		body["image_mime"] = defaultStr(req.ImageMime, "image/png")
	}
	raw, contentType, err := c.postJSONRaw(ctx, TrimBaseURL(p.BaseURL)+"/ai/generate/video", p.APIKey, body)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(contentType, "video/") {
		return &Result{Video: raw, Mime: contentType}, nil
	}
	if res, ok := hasRemoteTask(raw); ok {
		return c.pollTask(ctx, p, res.RemoteID, TrimBaseURL(p.BaseURL)+"/ai/generate/video/"+res.RemoteID+"/result")
	}
	return parseMediaResponse(raw)
}

// RemoteTask adalah respon provider async yang perlu dipolling.
type RemoteTask struct {
	RemoteID string
	Status   string
	Result   *Result
	Meta     map[string]string
}

// hasRemoteTask mendeteksi respon async (id task + status queued/running).
func hasRemoteTask(raw []byte) (*RemoteTask, bool) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, false
	}
	id, _ := strAt(m, "id")
	if id == "" {
		if d, ok := m["data"].(map[string]any); ok {
			id, _ = strAt(d, "id")
		}
	}
	status, _ := strAt(m, "status")
	if id == "" || status == "" {
		return nil, false
	}
	switch strings.ToLower(status) {
	case "queued", "pending", "running", "processing", "in_progress", "submitted":
		return &RemoteTask{RemoteID: id, Status: status}, true
	}
	return nil, false
}

// pollTask mempoll endpoint status hingga selesai atau batas waktu.
func (c *ConnectorImpl) pollTask(ctx context.Context, p *general.Provider, remoteID, pollURL string) (*Result, error) {
	if pollURL == "" {
		return nil, errors.New("URL polling tidak tersedia")
	}
	interval := 250 * time.Millisecond
	if v := p.Settings["poll_interval_ms"]; v != "" {
		if n, err := parseInt(v); err == nil && n >= 50 {
			interval = time.Duration(n) * time.Millisecond
		}
	}
	maxWait := 5 * time.Minute
	if p.TimeoutSeconds > 0 {
		maxWait = time.Duration(p.TimeoutSeconds) * time.Second
		if maxWait < 30*time.Second {
			maxWait = 30 * time.Second
		}
	}
	deadline := time.Now().Add(maxWait)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timeout menunggu task %s", remoteID)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
		if err != nil {
			return nil, err
		}
		setAuth(req, p, DetectFormat(p))
		resp, err := c.client.Do(req)
		if err != nil {
			return nil, err
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("poll HTTP %d: %s", resp.StatusCode, truncateStr(string(raw), 200))
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("respon poll tidak valid: %s", truncateStr(string(raw), 160))
		}
		status, _ := strAt(m, "status")
		switch strings.ToLower(status) {
		case "succeeded", "success", "completed", "done":
			if res, ok := extractMedia(m); ok {
				res.RemoteID = remoteID
				return res, nil
			}
			// Coba ulang beberapa kali bila media belum muncul.
			continue
		case "failed", "error", "cancelled":
			msg, _ := strAt(m, "error")
			if msg == "" {
				msg = "task gagal"
			}
			return nil, fmt.Errorf("task %s gagal: %s", remoteID, msg)
		}
	}
}

// extractMedia mencari URL/base64 media di dalam map JSON.
func extractMedia(m map[string]any) (*Result, bool) {
	if u, ok := strAt(m, "video_url"); ok {
		return &Result{MediaURL: u, Mime: "video/mp4", Meta: map[string]string{"url": u}}, true
	}
	if arr, ok := m["output"].([]any); ok && len(arr) > 0 {
		if u, ok := arr[0].(string); ok && u != "" {
			return &Result{MediaURL: u, Mime: "video/mp4", Meta: map[string]string{"url": u}}, true
		}
	}
	if u, ok := strAt(m, "url"); ok {
		return &Result{MediaURL: u, Mime: "video/mp4", Meta: map[string]string{"url": u}}, true
	}
	if d, ok := m["data"].(map[string]any); ok {
		return extractMedia(d)
	}
	if b, ok := strAt(m, "video_b64"); ok {
		if raw, err := base64.StdEncoding.DecodeString(b); err == nil {
			return &Result{Video: raw, Mime: "video/mp4"}, true
		}
	}
	return nil, false
}

// parseMediaResponse membaca respon JSON yang berisi video base64 atau URL.
func parseMediaResponse(raw []byte) (*Result, error) {
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("respon tidak dikenal: %s", truncateStr(string(raw), 160))
	}
	if u, ok := strAt(parsed, "video_url"); ok {
		return &Result{MediaURL: u, Mime: "video/mp4", Meta: map[string]string{"url": u}}, nil
	}
	if u, ok := strAt(parsed, "url"); ok {
		return &Result{MediaURL: u, Mime: "video/mp4", Meta: map[string]string{"url": u}}, nil
	}
	if arr, ok := parsed["output"]; ok {
		if list, ok := arr.([]any); ok && len(list) > 0 {
			if u, ok := list[0].(string); ok {
				return &Result{MediaURL: u, Mime: "video/mp4", Meta: map[string]string{"url": u}}, nil
			}
		}
	}
	if b, ok := strAt(parsed, "video_b64"); ok {
		return &Result{Video: []byte(b), Mime: "video/mp4"}, nil
	}
	return nil, fmt.Errorf("respon media tidak dikenali: %s", truncateStr(string(raw), 160))
}

// ---------------------------------------------------------------- uji koneksi

// Test memeriksa apakah provider dapat dihubungi dan kredensial valid.
func (c *ConnectorImpl) Test(ctx context.Context, p *general.Provider) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, TrimBaseURL(p.BaseURL)+healthPath(p), nil)
	setAuth(req, p, DetectFormat(p))
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("tidak dapat menghubungi %s: %w", p.BaseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func healthPath(p *general.Provider) string {
	switch DetectFormat(p) {
	case "ollama":
		return "/api/tags"
	case "gemini":
		return "/models"
	case "elevenlabs":
		return "/voices"
	default:
		return "/models"
	}
}

// ---------------------------------------------------------------- HTTP helpers

func (c *ConnectorImpl) postJSON(ctx context.Context, url, apiKey string, body any) ([]byte, error) {
	raw, _, err := c.postJSONRaw(ctx, url, apiKey, body)
	return raw, err
}

func (c *ConnectorImpl) postJSONRaw(ctx context.Context, url, apiKey string, body any) ([]byte, string, error) {
	return c.postJSONRawWith(ctx, url, apiKey, nil, body)
}

func (c *ConnectorImpl) postJSONWith(ctx context.Context, url, apiKey string, headers map[string]string, body any) ([]byte, error) {
	raw, _, err := c.postJSONRawWith(ctx, url, apiKey, headers, body)
	return raw, err
}

func (c *ConnectorImpl) postJSONRawWith(ctx context.Context, url, apiKey string, headers map[string]string, body any) ([]byte, string, error) {
	buf, err := json.Marshal(body)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.longClient().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncateStr(strings.TrimSpace(string(raw)), 300))
	}
	return raw, resp.Header.Get("Content-Type"), nil
}

func setAuth(req *http.Request, p *general.Provider, format string) {
	switch format {
	case "anthropic":
		if p.APIKey != "" {
			req.Header.Set("x-api-key", p.APIKey)
			req.Header.Set("anthropic-version", "2023-06-01")
		}
	case "gemini":
		if p.APIKey != "" {
			q := req.URL.Query()
			q.Set("key", p.APIKey)
			req.URL.RawQuery = q.Encode()
		}
	case "elevenlabs":
		if p.APIKey != "" {
			req.Header.Set("xi-api-key", p.APIKey)
		}
	default:
		if p.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+p.APIKey)
		}
	}
}

func modelOf(p *general.Provider, req Request, def string) string {
	if req.Model != "" {
		return req.Model
	}
	if p.Model != "" {
		return p.Model
	}
	return def
}

func voiceOf(req Request) string {
	if req.Voice != "" {
		return req.Voice
	}
	return "alloy"
}

func durationOf(req Request, def int) int {
	if req.Duration > 0 {
		return req.Duration
	}
	return def
}

func aspectOf(req Request) string {
	if req.Aspect != "" {
		return req.Aspect
	}
	return "16:9"
}

func strAt(m map[string]any, key string) (string, bool) {
	v, ok := m[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return "", false
	}
	return s, true
}

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func parseInt(s string) (int, error) {
	n := 0
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("kosong")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New("bukan angka")
		}
		n = n*10 + int(c-'0')
		if n > 1<<30 {
			return 0, errors.New("terlalu besar")
		}
	}
	return n, nil
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

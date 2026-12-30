// Package job menjalankan generate video & audio secara asinkron, serta
// penjadwal publikasi konten ke endpoint eksternal.
package job

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"kontenara/internal/database"
	"kontenara/internal/general"
	"kontenara/internal/generator"
)

// Queue adalah antrean job berbasis goroutine dengan penyimpanan MySQL.
type Queue struct {
	store    *database.Store
	gen      *generator.Service
	ch       chan *general.Job
	wg       sync.WaitGroup
	workers  int
	stopOnce sync.Once
	cancel   context.CancelFunc
	// onProgress dipanggil saat progress berubah (mis. 0..100).
	progressMu sync.Mutex
}

// NewQueue membuat antrean baru.
func NewQueue(store *database.Store, gen *generator.Service, workers int) *Queue {
	if workers <= 0 {
		workers = 2
	}
	return &Queue{store: store, gen: gen, ch: make(chan *general.Job, 256), workers: workers}
}

// Start menjalankan worker dan penjadwal publikasi.
func (q *Queue) Start(ctx context.Context) {
	ctx, q.cancel = context.WithCancel(ctx)
	for i := 0; i < q.workers; i++ {
		q.wg.Add(1)
		go q.worker(ctx)
	}
	q.wg.Add(1)
	go q.scheduler(ctx)
}

// Stop menghentikan worker dan menunggu selesai.
func (q *Queue) Stop() {
	q.stopOnce.Do(func() {
		if q.cancel != nil {
			q.cancel()
		}
		close(q.ch)
		q.wg.Wait()
	})
}

// Enqueue menambahkan job ke antrean.
func (q *Queue) Enqueue(j *general.Job) {
	select {
	case q.ch <- j:
	default:
		log.Printf("job: antrean penuh, job %d ditolak", j.ID)
		q.fail(j, "antrean penuh")
	}
}

func (q *Queue) fail(j *general.Job, msg string) {
	j.Status = general.JobFailed
	j.ErrorMessage = msg
	now := time.Now()
	j.FinishedAt = &now
	_ = q.store.UpdateJob(context.Background(), j)
}

// UpdateProgress menyimpan progress (0..100) job. Dipanggil dari goroutine
// pemantau progress agar UI bisa menampilkan bilah kemajuan.
func (q *Queue) UpdateProgress(j *general.Job, pct int) {
	if pct < 0 {
		pct = 0
	}
	if pct > 99 {
		pct = 99
	}
	q.progressMu.Lock()
	defer q.progressMu.Unlock()
	if pct <= j.Progress {
		return
	}
	j.Progress = pct
	_ = q.store.UpdateJob(context.Background(), j)
}

func (q *Queue) worker(ctx context.Context) {
	defer q.wg.Done()
	for j := range q.ch {
		if j.ScheduledAt != nil && j.ScheduledAt.After(time.Now()) {
			// Job terjadwal ditangani oleh penjadwal.
			continue
		}
		q.process(ctx, j)
	}
}

func (q *Queue) process(ctx context.Context, j *general.Job) {
	now := time.Now()
	j.Status = general.JobRunning
	j.StartedAt = &now
	j.Progress = 1
	_ = q.store.UpdateJob(ctx, j)

	// Pantau waktu ketika job berjalan untuk memperbarui progress secara
	// bertahap (estimasi halus tanpa umpan balik provider).
	stopTicker := make(chan struct{})
	go q.tickProgress(j, stopTicker)

	var err error
	switch j.Kind {
	case general.KindVideo:
		err = q.runVideo(ctx, j)
	case general.KindAudio:
		err = q.runAudio(ctx, j)
	case general.JobPublish:
		err = q.runPublish(ctx, j)
	default:
		err = generator.ErrNoProvider
	}
	close(stopTicker)

	finish := time.Now()
	j.FinishedAt = &finish
	if err != nil {
		j.Status = general.JobFailed
		j.ErrorMessage = err.Error()
		j.PublishStatus = general.PublishFailed
		_ = q.store.UpdateJob(context.Background(), j)
		return
	}
	j.Status = general.JobSucceeded
	j.ErrorMessage = ""
	if j.Kind == general.JobPublish {
		j.PublishStatus = general.PublishDone
		now := time.Now()
		j.PublishedAt = &now
	}
	if j.Progress < 100 {
		j.Progress = 100
	}
	_ = q.store.UpdateJob(context.Background(), j)
}

// tickProgress memperbarui progress estimasi berdasarkan waktu berjalan.
func (q *Queue) tickProgress(j *general.Job, stop <-chan struct{}) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	elapsed := time.Duration(0)
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			elapsed += 500 * time.Millisecond
			// Kurva asimtotik menuju 90% dalam ~30 detik.
			pct := int(90 * (1 - float64(1)/(1+float64(elapsed)/float64(5*time.Second))))
			if pct < 3 {
				pct = 3
			}
			q.UpdateProgress(j, pct)
		}
	}
}

func (q *Queue) runVideo(ctx context.Context, j *general.Job) error {
	providerID := j.ProviderID
	duration, _ := strconv.Atoi(j.Params["duration"])
	var (
		asset *general.Asset
		err   error
	)
	refBytes, refMime := q.readRefImage(j.Params["reference_image"])
	asset, err = q.gen.GenerateVideoWithImage(ctx, providerID, j.Title, j.Prompt, duration, j.Params["aspect"], j.Params["reference_image"], refBytes, refMime)
	if err != nil {
		return err
	}
	q.applyMeta(ctx, j, asset)
	j.ResultID = asset.ID
	// Hitung biaya estimasi video.
	if p, err := q.store.GetProvider(ctx, j.ProviderID); err == nil {
		model := j.Model
		if model == "" {
			model = p.Model
		}
		j.CostUSD = q.gen.CostFor(ctx, p, general.KindVideo, model, 0, 0, duration)
		q.gen.RecordUsage(ctx, j.UserID, general.KindVideo, "video", p, model, 0, j.CostUSD)
	}
	return nil
}

func (q *Queue) runAudio(ctx context.Context, j *general.Job) error {
	providerID := j.ProviderID
	duration, _ := strconv.Atoi(j.Params["duration"])
	asset, err := q.gen.GenerateAudio(ctx, providerID, j.Title, j.Prompt, j.Params["voice"], duration)
	if err != nil {
		return err
	}
	q.applyMeta(ctx, j, asset)
	if duration <= 0 {
		duration = estimateAudioSeconds(j.Prompt)
	}
	j.ResultID = asset.ID
	if p, err := q.store.GetProvider(ctx, j.ProviderID); err == nil {
		model := j.Model
		if model == "" {
			model = p.Model
		}
		j.CostUSD = q.gen.CostFor(ctx, p, general.KindAudio, model, 0, 0, duration)
		q.gen.RecordUsage(ctx, j.UserID, general.KindAudio, "audio", p, model, 0, j.CostUSD)
	}
	return nil
}

func (q *Queue) readRefImage(path string) ([]byte, string) {
	if path == "" {
		return nil, ""
	}
	clean := strings.TrimPrefix(path, "/")
	if strings.Contains(clean, "..") {
		return nil, ""
	}
	full := q.gen.UploadDir() + "/" + clean
	data, err := readFileLimited(full, 8<<20)
	if err != nil {
		return nil, ""
	}
	mime := "image/png"
	if strings.HasSuffix(strings.ToLower(path), ".jpg") || strings.HasSuffix(strings.ToLower(path), ".jpeg") {
		mime = "image/jpeg"
	} else if strings.HasSuffix(strings.ToLower(path), ".webp") {
		mime = "image/webp"
	}
	return data, mime
}

// runPublish mengirim konten ke endpoint eksternal (webhook/publikasi).
func (q *Queue) runPublish(ctx context.Context, j *general.Job) error {
	contentID := int64(0)
	fmt.Sscanf(j.Params["content_id"], "%d", &contentID)
	c, err := q.store.GetContent(ctx, contentID)
	if err != nil {
		return fmt.Errorf("konten %d tidak ditemukan: %w", contentID, err)
	}
	target := j.PublishURL
	if target == "" {
		target = j.Params["target"]
	}
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		return fmt.Errorf("target publikasi harus http/https")
	}
	payload := map[string]any{
		"id": c.ID, "title": c.Title, "body": c.Body, "format": c.Format,
		"language": c.Language, "status": c.Status, "tags": c.Tags,
		"meta_title": c.MetaTitle, "meta_description": c.MetaDesc, "keywords": c.Keywords,
		"published_at": time.Now().UTC().Format(time.RFC3339),
	}
	buf, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Kontenara/2.0")
	headers := map[string]string{}
	if j.PublishHeaders != "" {
		_ = json.Unmarshal([]byte(j.PublishHeaders), &headers)
	}
	for k, v := range headers {
		if k != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4000))
	_ = q.store.RecordPublish(ctx, j.ID, c.ID, target, resp.StatusCode, string(body))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("endpoint publikasi membalas HTTP %d: %s", resp.StatusCode, truncateText(string(body), 200))
	}
	return nil
}

// scheduler memeriksa job publikasi terjadwal yang sudah jatuh tempo.
func (q *Queue) scheduler(ctx context.Context) {
	defer q.wg.Done()
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	// Jalankan sekali saat start.
	q.dispatchDue(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			q.dispatchDue(ctx)
		}
	}
}

func (q *Queue) dispatchDue(ctx context.Context) {
	due, err := q.store.ListPendingPublish(ctx, time.Now(), 20)
	if err != nil {
		log.Printf("scheduler: %v", err)
		return
	}
	for i := range due {
		j := due[i]
		// Tandai running agar tidak diambil dua kali.
		if _, err := q.store.DB.ExecContext(ctx, "UPDATE jobs SET status=? WHERE id=? AND status=?", general.JobRunning, j.ID, general.JobPending); err != nil {
			continue
		}
		go q.processScheduled(ctx, &j)
	}
}

func (q *Queue) processScheduled(ctx context.Context, j *general.Job) {
	now := time.Now()
	j.Status = general.JobRunning
	j.StartedAt = &now
	_ = q.store.UpdateJob(ctx, j)
	err := q.runPublish(ctx, j)
	finish := time.Now()
	j.FinishedAt = &finish
	j.Progress = 100
	if err != nil {
		j.Status = general.JobFailed
		j.PublishStatus = general.PublishFailed
		j.ErrorMessage = err.Error()
	} else {
		j.Status = general.JobSucceeded
		j.PublishStatus = general.PublishDone
		j.PublishedAt = &finish
		j.ErrorMessage = ""
	}
	_ = q.store.UpdateJob(context.Background(), j)
}

func estimateAudioSeconds(text string) int {
	words := len(strings.Fields(text))
	n := words / 3
	if n < 1 {
		n = 1
	}
	return n
}

func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func readFileLimited(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, max))
}

// applyMeta menyalin tag dan folder dari parameter job ke aset.
func (q *Queue) applyMeta(ctx context.Context, j *general.Job, a *general.Asset) {
	changed := false
	if raw := j.Params["tags"]; raw != "" {
		var tags []string
		if err := json.Unmarshal([]byte(raw), &tags); err != nil {
			tags = generator.ParseTags(raw)
		}
		if len(tags) > 0 {
			a.Tags = tags
			changed = true
		}
	}
	if f := strings.TrimSpace(j.Params["folder"]); f != "" {
		a.Folder = f
		changed = true
	}
	if changed {
		_ = q.store.UpdateAsset(ctx, a)
	}
}

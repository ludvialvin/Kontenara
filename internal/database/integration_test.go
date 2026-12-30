package database

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"kontenara/internal/general"
)

// openTestDB membuka database uji dari environment. Tes dilewati bila
// CG_TEST_MYSQL tidak diset sehingga `go test ./...` tetap jalan tanpa MySQL.
//
//	CG_TEST_MYSQL="root:mysql@tcp(mysql81:3306)/kontenara_test?parseTime=true" go test ./internal/database
func openTestDB(t *testing.T) (*Store, func()) {
	t.Helper()
	dsn := os.Getenv("CG_TEST_MYSQL")
	if dsn == "" {
		t.Skip("CG_TEST_MYSQL tidak diset; melewati tes integrasi MySQL")
	}
	db, err := Open(context.Background(), dsn, dsnNoDB(dsn), testDBName(dsn))
	if err != nil {
		t.Fatalf("membuka database: %v", err)
	}
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("migrasi: %v", err)
	}
	store := NewStore(db, nil, nil)
	cleanup := func() {
		for _, tbl := range []string{"sessions", "password_resets", "user_usage", "usage_ledger",
			"published_posts", "jobs", "assets", "contents", "providers", "activity_log", "users"} {
			_, _ = db.Exec("DELETE FROM " + tbl)
		}
		db.Close()
	}
	return store, cleanup
}

func dsnNoDB(dsn string) string {
	// Buang path database: mysql://user:pass@tcp(host:port)/
	for i := 0; i < len(dsn); i++ {
		if dsn[i] == ')' {
			return dsn[:i+1] + "/?parseTime=true"
		}
	}
	return dsn
}

func testDBName(dsn string) string {
	for i := len(dsn) - 1; i >= 0; i-- {
		if dsn[i] == '/' {
			name := dsn[i+1:]
			for j := 0; j < len(name); j++ {
				if name[j] == '?' {
					return name[:j]
				}
			}
			return name
		}
	}
	return "kontenara_test"
}

func TestIntegrationUserLifecycle(t *testing.T) {
	store, cleanup := openTestDB(t)
	defer cleanup()
	ctx := context.Background()

	id, err := store.CreateUser(ctx, &general.User{Username: "alice", PasswordHash: "hash", Role: general.RoleEditor, Enabled: true, QuotaCalls: 5})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := store.CreateUser(ctx, &general.User{Username: "alice", PasswordHash: "hash"}); err != ErrDuplicate {
		t.Fatalf("duplicate username should fail, got %v", err)
	}
	u, err := store.UserByUsername(ctx, "alice")
	if err != nil || u.ID != id || u.Role != general.RoleEditor {
		t.Fatalf("lookup mismatch: %+v err=%v", u, err)
	}
	u.Role = general.RoleAdmin
	u.QuotaCalls = 10
	if err := store.UpdateUserProfile(ctx, u); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ := store.UserByID(ctx, id)
	if got.Role != general.RoleAdmin || got.QuotaCalls != 10 {
		t.Fatalf("update not applied: %+v", got)
	}
	if err := store.DeleteUser(ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.UserByID(ctx, id); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestIntegrationSessionFKToUsers(t *testing.T) {
	store, cleanup := openTestDB(t)
	defer cleanup()
	ctx := context.Background()

	// Sesi harus bisa dibuat untuk pengguna non-admin (regresi FK admins→users).
	id, err := store.CreateUser(ctx, &general.User{Username: "bob", PasswordHash: "x", Role: general.RoleEditor, Enabled: true})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	token := "abc123"
	if err := store.CreateSession(ctx, token, id, "csrf-token", time.Now().Add(time.Hour), "127.0.0.1", "test"); err != nil {
		t.Fatalf("create session for editor: %v", err)
	}
	u, csrf, err := store.UserBySession(ctx, token)
	if err != nil || u.ID != id || csrf != "csrf-token" {
		t.Fatalf("session lookup: %+v %q err=%v", u, csrf, err)
	}
	// Sesi kedaluwarsa ditolak.
	if err := store.CreateSession(ctx, "old", id, "c", time.Now().Add(-time.Hour), "", ""); err != nil {
		t.Fatalf("create expired: %v", err)
	}
	if _, _, err := store.UserBySession(ctx, "old"); err != ErrNotFound {
		t.Fatalf("expired session should be rejected, got %v", err)
	}
	// Pengguna nonaktif tidak bisa memakai sesi.
	u.Enabled = false
	_ = store.UpdateUserProfile(ctx, u)
	if _, _, err := store.UserBySession(ctx, token); err != ErrNotFound {
		t.Fatalf("disabled user session should be rejected, got %v", err)
	}
}

func TestIntegrationContentAndJobs(t *testing.T) {
	store, cleanup := openTestDB(t)
	defer cleanup()
	ctx := context.Background()

	id, err := store.CreateContent(ctx, &general.Content{
		Kind: general.KindText, Title: "Artikel", Prompt: "p", Format: "blog", Language: "id",
		Tone: "professional", Body: "isi artikel", WordCount: 2, Status: general.StatusReady,
		Tags: []string{"seo", "go"}, Folder: "marketing", MetaTitle: "MT", MetaDesc: "MD", Keywords: "k1, k2",
	})
	if err != nil {
		t.Fatalf("create content: %v", err)
	}
	c, err := store.GetContent(ctx, id)
	if err != nil {
		t.Fatalf("get content: %v", err)
	}
	if len(c.Tags) != 2 || c.Tags[0] != "seo" || c.Folder != "marketing" || c.MetaTitle != "MT" || c.Keywords != "k1, k2" {
		t.Fatalf("content roundtrip mismatch: %+v", c)
	}
	// Pencarian berdasarkan tag.
	list, err := store.ListContents(ctx, "seo", 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("tag search: %d results, err=%v", len(list), err)
	}

	job := &general.Job{Kind: general.KindVideo, Title: "v", Prompt: "p", Status: general.JobQueued,
		Params: map[string]string{"duration": "5"}, UserID: 1, Model: "m", Progress: 0}
	jobID, err := store.CreateJob(ctx, job)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	job.ID = jobID
	job.Status = general.JobRunning
	job.Progress = 42
	if err := store.UpdateJob(ctx, job); err != nil {
		t.Fatalf("update job: %v", err)
	}
	got, err := store.GetJob(ctx, jobID)
	if err != nil || got.Progress != 42 || got.Model != "m" || got.Params["duration"] != "5" {
		t.Fatalf("job roundtrip mismatch: %+v err=%v", got, err)
	}
}

func TestIntegrationUsageAndAudit(t *testing.T) {
	store, cleanup := openTestDB(t)
	defer cleanup()
	ctx := context.Background()

	uid, err := store.CreateUser(ctx, &general.User{Username: "carol", PasswordHash: "x", Enabled: true})
	if err != nil {
		t.Fatalf("user: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := store.RecordUsage(ctx, &general.UsageEntry{UserID: uid, Kind: general.KindText, Action: "generate", Model: "m", Tokens: 100, CostUSD: 0.25, CreatedAt: time.Now()}); err != nil {
			t.Fatalf("record usage: %v", err)
		}
	}
	tokens, cost, err := store.UsageTotal(ctx)
	if err != nil || tokens != 300 || cost < 0.74 || cost > 0.76 {
		t.Fatalf("usage total: tokens=%d cost=%v err=%v", tokens, cost, err)
	}
	used, err := store.UsageCount(ctx, uid, time.Now().Format("2006-01"))
	if err != nil || used != 3 {
		t.Fatalf("period usage: %d err=%v", used, err)
	}

	if err := store.AuditLog(ctx, "content_create", "detail", "carol", "10.0.0.1"); err != nil {
		t.Fatalf("audit: %v", err)
	}
	entries, total, err := store.QueryAudit(ctx, AuditFilter{Query: "carol", Limit: 10})
	if err != nil || total != 1 || len(entries) != 1 || entries[0].IP != "10.0.0.1" {
		t.Fatalf("audit query: %d/%d err=%v", len(entries), total, err)
	}
	if _, total, _ := store.QueryAudit(ctx, AuditFilter{Action: "no_such"}); total != 0 {
		t.Fatalf("action filter should return 0, got %d", total)
	}
}

func TestIntegrationProviderEncryption(t *testing.T) {
	store, cleanup := openTestDB(t)
	defer cleanup()
	ctx := context.Background()

	// Tanpa kunci enkripsi, API key harus ditolak (tidak disimpan plaintext).
	if _, err := store.CreateProvider(ctx, &general.Provider{Name: "x", Kind: general.KindText, Mode: general.ModeCloud, BaseURL: "http://x"}, "secret"); err == nil {
		t.Fatal("storing a key without encryption must fail")
	}
}

func TestIntegrationPublishedHistory(t *testing.T) {
	store, cleanup := openTestDB(t)
	defer cleanup()
	ctx := context.Background()

	if err := store.RecordPublish(ctx, 1, 2, "http://target", 201, "ok"); err != nil {
		t.Fatalf("record publish: %v", err)
	}
	list, err := store.ListPublished(ctx, 10)
	if err != nil || len(list) != 1 || list[0].StatusCode != 201 {
		t.Fatalf("published list: %v err=%v", list, err)
	}
}

func TestIntegrationScheduledPublishDue(t *testing.T) {
	store, cleanup := openTestDB(t)
	defer cleanup()
	ctx := context.Background()

	at := time.Now().Add(-time.Minute)
	id, err := store.CreatePublishSchedule(ctx, 1, 0, "http://target/publish", "{}", at, "Judul")
	if err != nil {
		t.Fatalf("create schedule: %v", err)
	}
	due, err := store.ListPendingPublish(ctx, time.Now(), 10)
	if err != nil || len(due) != 1 || due[0].ID != id {
		t.Fatalf("due schedules: %v err=%v", due, err)
	}
	// Jadwal di masa depan tidak boleh ikut.
	if _, err := store.CreatePublishSchedule(ctx, 1, 0, "http://target/publish", "{}", time.Now().Add(time.Hour), "Nanti"); err != nil {
		t.Fatalf("create future schedule: %v", err)
	}
	due, _ = store.ListPendingPublish(ctx, time.Now(), 10)
	if len(due) != 1 {
		t.Fatalf("future schedule should not be due, got %d", len(due))
	}
}

func TestIntegrationTableCounts(t *testing.T) {
	store, cleanup := openTestDB(t)
	defer cleanup()
	ctx := context.Background()

	counts, err := store.TableCounts(ctx)
	if err != nil {
		t.Fatalf("table counts: %v", err)
	}
	for _, tbl := range []string{"users", "contents", "jobs"} {
		if _, ok := counts[tbl]; !ok {
			t.Errorf("missing count for %s", tbl)
		}
	}
}

var _ = fmt.Sprint

// TestIntegrationUpgradeFromLegacySchema memastikan database lama (dibuat
// sebelum v2) ikut ter-upgrade: kolom audit dan indeks baru harus ditambahkan.
func TestIntegrationUpgradeFromLegacySchema(t *testing.T) {
	store, cleanup := openTestDB(t)
	defer cleanup()
	ctx := context.Background()
	db := store.DB

	// Turunkan activity_log ke bentuk v1 (tanpa username/ip/indeks).
	if _, err := db.ExecContext(ctx, "DROP TABLE IF EXISTS activity_log"); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE activity_log (
		id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
		action VARCHAR(60) NOT NULL,
		detail VARCHAR(500) NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`); err != nil {
		t.Fatalf("create legacy: %v", err)
	}
	// Kolom v2 lain juga dihapus untuk menguji jalur ADD COLUMN.
	for _, stmt := range []string{
		"ALTER TABLE activity_log DROP COLUMN username",
	} {
		_, _ = db.ExecContext(ctx, stmt) // abaikan bila kolom tidak ada
	}

	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate legacy: %v", err)
	}

	// Kolom audit harus ada dan bisa dipakai.
	if err := store.AuditLog(ctx, "login", "detail", "admin", "10.1.2.3"); err != nil {
		t.Fatalf("audit log after upgrade: %v", err)
	}
	entries, total, err := store.QueryAudit(ctx, AuditFilter{Query: "10.1.2.3", Limit: 10})
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	if total != 1 || len(entries) != 1 {
		t.Fatalf("expected 1 audit entry, got %d/%d", len(entries), total)
	}
	if entries[0].Username != "admin" || entries[0].IP != "10.1.2.3" {
		t.Fatalf("audit columns not populated: %+v", entries[0])
	}

	// Migrasi harus idempoten (dijalankan dua kali).
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	// Indeks aksi harus tersedia untuk filter.
	if _, err := db.ExecContext(ctx, "SELECT action FROM activity_log WHERE action = 'login'"); err != nil {
		t.Fatalf("indexed column query: %v", err)
	}
	var idx int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='activity_log' AND INDEX_NAME='idx_activity_action'").Scan(&idx); err != nil {
		t.Fatalf("check index: %v", err)
	}
	if idx == 0 {
		t.Fatal("idx_activity_action was not created")
	}
}

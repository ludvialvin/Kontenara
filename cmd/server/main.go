// Command server menjalankan aplikasi Kontenara (API + dashboard).
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"kontenara/internal/auth"
	"kontenara/internal/config"
	"kontenara/internal/database"
	"kontenara/internal/generator"
	"kontenara/internal/httpapi"
	"kontenara/internal/job"
	"kontenara/internal/secret"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("kontenara: %v", err)
	}
}

func run() error {
	cfg := config.Load(os.Args[1:])
	ctx := context.Background()

	box, err := secret.Load("data/master.key", true)
	if err != nil {
		return fmt.Errorf("memuat kunci enkripsi: %w", err)
	}
	if os.Getenv(secret.EnvKey) == "" {
		log.Printf("info: memakai kunci enkripsi dari data/master.key; set %s untuk produksi", secret.EnvKey)
	}

	database.SetNamaDB(config.DefaultName, config.LegacyDBName)
	db, err := database.OpenIn(ctx, cfg.DSNWithName, cfg.DSNNoDB(), cfg.DBName)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		return err
	}

	store := database.NewStore(db, box.Encrypt, box.Decrypt)
	if err := seedAdmin(ctx, store); err != nil {
		return err
	}
	if err := store.MarkStaleJobsFailed(ctx); err != nil {
		log.Printf("peringatan: menandai job lama: %v", err)
	}

	gen := generator.New(store, cfg.UploadDir)
	q := job.NewQueue(store, gen, 2)
	q.Start(ctx)
	defer q.Stop()

	srv, err := httpapi.New(store, gen, q, httpapi.Options{SecureCookies: cfg.CookieSecure, Config: cfg, Box: box})
	if err != nil {
		return err
	}

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      15 * time.Minute,
		IdleTimeout:       90 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("Kontenara berjalan di http://localhost%s", cfg.Addr)
		errCh <- httpSrv.ListenAndServe()
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	select {
	case sig := <-stop:
		log.Printf("menerima sinyal %s, mematikan server...", sig)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// seedAdmin membuat administrator bawaan bila belum ada akun.
func seedAdmin(ctx context.Context, store *database.Store) error {
	username := os.Getenv("ADMIN_USERNAME")
	password := os.Getenv("ADMIN_PASSWORD")
	if username == "" {
		username = "admin"
	}
	if password == "" {
		password = "admin12345"
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hash password admin: %w", err)
	}
	created, err := store.EnsureAdminV2(ctx, auth.NormalizeUsername(username), hash)
	if err != nil {
		return err
	}
	if created {
		log.Printf("akun admin bawaan dibuat: %s", username)
	}
	return nil
}

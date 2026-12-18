package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekneturu/backend/internal/config"
	"tekneturu/backend/internal/dates"
	"tekneturu/backend/internal/db"
	"tekneturu/backend/internal/httpapi"
	"tekneturu/backend/internal/importer"
	"tekneturu/backend/internal/seed"
	"tekneturu/backend/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("Başlatma hatası", "error", err)
		os.Exit(1)
	}
}
func run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err = cfg.RequireDatabase(); err != nil {
		return err
	}
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "serve" {
		if err = cfg.ValidateServe(); err != nil {
			return err
		}
	}
	clock, err := dates.NewClock(cfg.Location, cfg.DemoToday)
	if err != nil {
		return err
	}
	pool, err := db.Connect(ctx, cfg.DatabaseURL, 45*time.Second)
	if err != nil {
		return errors.New("PostgreSQL bağlantısı kurulamadı. DATABASE_URL ve veritabanı durumunu kontrol edin.")
	}
	defer pool.Close()
	switch cmd {
	case "migrate":
		versions, err := db.Migrate(ctx, pool)
		if err == nil {
			slog.Info("Şema güncel", "migration", versions)
		}
		return err
	case "seed":
		return seed.Run(ctx, pool, clock.Today(), seed.Options{
			EnvAdminUsername: cfg.AdminUsername,
			KayaAdmin:        seed.Admin{Username: cfg.Demo2AdminUsername, Password: cfg.Demo2AdminPassword},
		})
	case "import":
		return importCSV(ctx, pool, os.Args[2:])
	case "serve":
		handler, err := httpapi.New(cfg, store.New(pool), clock)
		if err != nil {
			return err
		}
		srv := &http.Server{Addr: cfg.Addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: cfg.GeminiTimeout + 20*time.Second, IdleTimeout: 60 * time.Second}
		done := make(chan error, 1)
		go func() { done <- srv.ListenAndServe() }()
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			stop, finish := context.WithTimeout(context.Background(), 15*time.Second)
			defer finish()
			return srv.Shutdown(stop)
		}
	default:
		return fmt.Errorf("geçersiz komut %q (serve, migrate, seed, import)", cmd)
	}
}

// importCSV, bir teknenin tamamlanmış tur geçmişini CSV'den yükler:
//
//	api import -boat <slug> -file <yol.csv>
func importCSV(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	slug := fs.String("boat", "", "teknenin slug değeri (ör. prenses-mirac)")
	path := fs.String("file", "", "CSV dosya yolu")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *slug == "" || *path == "" {
		return errors.New("kullanım: api import -boat <slug> -file <yol.csv>")
	}
	f, err := os.Open(*path)
	if err != nil {
		return err
	}
	defer f.Close()
	rows, err := importer.Parse(f)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var boatID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM boats WHERE slug=$1`, *slug).Scan(&boatID); err != nil {
			return fmt.Errorf("%q slug'lı tekne bulunamadı", *slug)
		}
		res, err := importer.Load(ctx, tx, boatID, rows)
		if err == nil {
			slog.Info("İçe aktarma tamamlandı", "tekne", *slug, "eklenen", res.Inserted, "atlanan_mevcut_tarih", res.Skipped)
		}
		return err
	})
}

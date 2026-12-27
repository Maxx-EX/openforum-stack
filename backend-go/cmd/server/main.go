// Command server runs the OpenForum API and serves the built PWA.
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

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/handler"
	"github.com/openforum/openforum/backend-go/internal/logbuf"
	"github.com/openforum/openforum/backend-go/internal/media"
	"github.com/openforum/openforum/backend-go/internal/messaging"
	"github.com/openforum/openforum/backend-go/internal/middleware"
	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/router"
	"github.com/openforum/openforum/backend-go/internal/security"
	"github.com/openforum/openforum/backend-go/internal/service"
	"github.com/openforum/openforum/backend-go/internal/store"
	"github.com/openforum/openforum/backend-go/internal/ws"
)

// Version and edition are injected at build time:
//
//	go build -ldflags "-X main.version=1.2.3 -X main.edition=pro"
var (
	version = "dev"
	edition = "standard"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("openforum: %v", err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	if err := os.MkdirAll(cfg.App.DataDir, 0o755); err != nil {
		return err
	}

	// A build-time version wins over the config default so `--version`, logs and
	// the /healthz payload agree with the release artefact.
	if version != "dev" {
		cfg.App.Version = version
	}
	if edition != "standard" || cfg.App.Edition == "" {
		cfg.App.Edition = edition
	}
	log.Printf("OpenForum %s edition=%s env=%s", cfg.App.Version, cfg.App.Edition, cfg.App.Env)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	st, err := store.Open(ctx, cfg)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	if cfg.DB.AutoMigrate {
		if err := st.Migrate(); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}

	jwtSvc, err := auth.NewJWTService(cfg.JWT.Issuer, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL,
		cfg.JWT.KeyDir, cfg.JWT.PrivateKeyPEM, cfg.JWT.PublicKeyPEM)
	if err != nil {
		return fmt.Errorf("jwt: %w", err)
	}
	cipher, err := security.NewCipher(cfg.Security.Secret)
	if err != nil {
		return fmt.Errorf("cipher: %w", err)
	}
	mediaStore, err := media.New(cfg, cfg.App.BaseURL, cfg.Security.Secret)
	if err != nil {
		return fmt.Errorf("storage: %w", err)
	}

	svc := service.New(service.Options{
		DB: st.DB, Cache: st.Cache, Cfg: cfg, JWT: jwtSvc, Cipher: cipher,
		San: security.NewSanitizer(), Media: mediaStore,
		Mail: messaging.NewMailer(cfg.Mail), SMS: messaging.NewSMS(cfg.SMS),
	})

	// An administrator's saved mail configuration wins over env defaults.
	svc.LoadMailSettings(context.Background())
	svc.LoadOAuthSettings(context.Background())

	loader := middleware.NewLoader(st.DB, st.Cache, jwtSvc)
	hub := ws.New(svc, loader, st.Cache, cfg.Security.AllowedOrigins)
	svc.Hub = hub

	h := handler.New(svc, cfg)
	engine := router.New(router.Options{Cfg: cfg, Svc: svc, Hub: hub, Loader: loader, Store: st, H: h})

	// Background work: seeding, transcoding and the housekeeping loop.
	if svc.IsInstalled() {
		svc.SeedBaseline(ctx)
	}
	svc.StartVideoWorkers(ctx)
	go housekeeping(ctx, svc)
	go streamLogs(ctx)

	srv := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}
	errCh := make(chan error, 1)
	go func() {
		fmt.Printf("OpenForum %s (%s) listening on %s — db=%s cache=%s storage=%s\n",
			cfg.App.Version, cfg.App.Edition, cfg.HTTP.Addr, cfg.DB.Driver,
			cacheDriverName(st), cfg.Storage.Driver)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		return err
	}
	shutdownCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	return srv.Shutdown(shutdownCtx)
}

func cacheDriverName(st *store.Store) string {
	if st.Redis != nil {
		return "redis"
	}
	return "memory"
}

// housekeeping refreshes derived counters and expires time-bound records.
func housekeeping(ctx context.Context, svc *service.Service) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := svc.RecountHotScores(ctx); err != nil {
				log.Printf("housekeeping: hot scores: %v", err)
			}
			if _, err := svc.ExpireCertifications(ctx); err != nil {
				log.Printf("housekeeping: certifications: %v", err)
			}
			expireSubscriptions(ctx, svc)
			cleanExpiredSessions(ctx, svc)
		}
	}
}

func expireSubscriptions(ctx context.Context, svc *service.Service) {
	svc.DB.WithContext(ctx).Model(&model.Subscription{}).
		Where("status = ? AND expires_at < ?", "active", service.Now()).
		Update("status", "expired")
	svc.DB.WithContext(ctx).Model(&model.ChannelSubscription{}).
		Where("expires_at IS NOT NULL AND expires_at < ?", service.Now()).
		Delete(&model.ChannelSubscription{})
}

func cleanExpiredSessions(ctx context.Context, svc *service.Service) {
	cutoff := service.Now().AddDate(0, 0, -7)
	svc.DB.WithContext(ctx).Where("expires_at < ?", cutoff).Delete(&model.UserSession{})
	svc.DB.WithContext(ctx).Where("expires_at < ?", service.Now()).Delete(&model.OAuthState{})
	svc.DB.WithContext(ctx).Where("created_at < ?", cutoff).Delete(&model.LoginAttempt{})
}

// streamLogs is a placeholder for structured log shipping; the in-memory ring
// buffer is populated by the logger middleware.
func streamLogs(ctx context.Context) {
	_ = logbuf.New(10)
	<-ctx.Done()
}

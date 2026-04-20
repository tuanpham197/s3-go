package main

import (
	"database/sql"
	_ "embed"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	_ "modernc.org/sqlite"

	"github.com/org/s3-video-manager/config"
	"github.com/org/s3-video-manager/internal/handler"
	"github.com/org/s3-video-manager/internal/middleware"
	"github.com/org/s3-video-manager/internal/store"
)

//go:embed db/schema.sql
var schema string

func main() {
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("startup: %v", err)
	}

	conn, err := sql.Open("sqlite", cfg.DBDSN)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer conn.Close()

	if _, err := conn.Exec(schema); err != nil {
		log.Fatalf("apply schema: %v", err)
	}

	st := store.New(conn)

	authHandler := handler.NewAuthHandler(cfg)
	videoHandler := handler.NewVideoHandler(st)
	uploadHandler := handler.NewUploadHandler(st, cfg.EncryptionKey)
	intHandler := handler.NewIntegrationsHandler(st, cfg.EncryptionKey)
	syncHandler := handler.NewSyncHandler(st, cfg.EncryptionKey)

	loginRL := middleware.NewRateLimiter(5, 60)

	r := chi.NewRouter()
	r.Use(chimiddleware.Recoverer)
	r.Use(middleware.Logger)
	r.Use(middleware.SecurityHeaders)
	r.Use(middleware.CORS(cfg.AllowedOrigin))

	// Public routes
	r.Get("/healthz", handler.NewHealthzHandler(conn))
	r.With(loginRL.Limit).Post("/api/auth/login", authHandler.Login)

	// Protected routes
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireAuth(cfg.JWTSecret, authHandler.Denylist()))

		// Auth
		r.Post("/api/auth/logout", authHandler.Logout)
		r.Get("/api/auth/session", authHandler.Session)

		// Videos
		r.Get("/api/videos", videoHandler.List)
		r.Post("/api/videos", videoHandler.Create)
		r.Get("/api/videos/{id}", videoHandler.Get)
		r.Patch("/api/videos/{id}", videoHandler.Update)
		r.Delete("/api/videos/{id}", videoHandler.Delete)

		// Upload
		r.Post("/api/upload/presign", uploadHandler.Presign)
		r.Post("/api/upload/complete", uploadHandler.Complete)

		// Integrations
		r.Get("/api/integrations/s3", intHandler.GetS3Config)
		r.Put("/api/integrations/s3", intHandler.SaveS3Config)
		r.Get("/api/integrations/sheets", intHandler.GetSheetsConfig)
		r.Put("/api/integrations/sheets", intHandler.SaveSheetsConfig)

		// Sync
		r.Post("/api/sync", syncHandler.Trigger)
		r.Get("/api/sync/history", syncHandler.History)
	})

	log.Printf("server starting on :%s", cfg.Port)
	if err := http.ListenAndServe(":"+cfg.Port, r); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

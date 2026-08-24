// Command server is the Go rewrite of lumo-movies-svc (originally Spring
// Boot). Endpoint paths, params, status codes, and stored data all mirror
// the Java service exactly — see internal/movies and internal/trending for
// the per-package notes on where behavior was intentionally preserved
// (including a couple of the original's own quirks) vs. where a Java-only
// implementation detail (Hibernate cascades, optimistic-lock @Version
// checks) was replaced with a plain, equivalent SQL statement.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"lumo-movies-svc/internal/actors"
	"lumo-movies-svc/internal/authmw"
	"lumo-movies-svc/internal/config"
	"lumo-movies-svc/internal/dbx"
	"lumo-movies-svc/internal/metrics"
	"lumo-movies-svc/internal/movies"
	"lumo-movies-svc/internal/reqlog"
	"lumo-movies-svc/internal/tmdb"
	"lumo-movies-svc/internal/trending"
)

// protectedPaths mirrors SecurityConfig.PROTECTED_PATHS exactly.
var protectedPaths = []string{
	"/post-movie-comment", "/update-movie-comment", "/delete-movie-comment", "/react-movie-comment",
}

func main() {
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := dbx.Dial(ctx, cfg.DatabaseURL, cfg.DBUsername, cfg.DBPassword)
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}
	defer pool.Close()

	dbx.StartKeepAlivePing(ctx, pool, log.Printf)

	shutdownMetrics, err := metrics.Start(ctx, cfg.GrafanaEnabled, cfg.GrafanaEndpoint, cfg.GrafanaAuth)
	if err != nil {
		log.Printf("metrics exporter did not start: %v", err)
		shutdownMetrics = func(context.Context) error { return nil }
	}
	defer shutdownMetrics(context.Background())

	tmdbClient := tmdb.New(cfg.TMDBBaseURL, cfg.TMDBAPIKey)

	actorsRepo := actors.NewRepository(pool)
	moviesRepo := movies.NewRepository(pool)
	generateSvc := movies.NewGenerateService(tmdbClient, moviesRepo, actorsRepo)
	moviesSvc := movies.NewService(moviesRepo, generateSvc)
	moviesHandlers := movies.NewHandlers(moviesSvc, generateSvc)

	trendingRepo := trending.NewRepository(pool)
	trendingSvc := trending.NewService(tmdbClient, trendingRepo, moviesRepo, generateSvc)
	trendingHandlers := trending.NewHandlers(trendingSvc)

	mux := http.NewServeMux()
	moviesHandlers.Register(mux)
	trendingHandlers.Register(mux)
	mux.HandleFunc("GET /heartbeat", func(w http.ResponseWriter, r *http.Request) {
		log.Println("==>>>>>>>>>>>>  Heartbeat request received...!")
	})
	// management.endpoints.web.exposure.include=health — Render's own health
	// check and any uptime monitor hit this.
	mux.HandleFunc("GET /actuator/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"UP"}`))
	})

	handler := reqlog.Middleware(authmw.Gateway(cfg.InternalSecret, protectedPaths)(mux))

	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		log.Printf("lumo-movies-svc (Go) listening on :%s", cfg.Port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}

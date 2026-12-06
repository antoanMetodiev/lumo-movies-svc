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
	"lumo-movies-svc/internal/blocklist"
	"lumo-movies-svc/internal/cachepurge"
	"lumo-movies-svc/internal/config"
	"lumo-movies-svc/internal/dbindex"
	"lumo-movies-svc/internal/dbx"
	"lumo-movies-svc/internal/errtrack"
	"lumo-movies-svc/internal/i18n"
	"lumo-movies-svc/internal/indexnow"
	"lumo-movies-svc/internal/metrics"
	"lumo-movies-svc/internal/movies"
	"lumo-movies-svc/internal/ratings"
	"lumo-movies-svc/internal/reqlog"
	"lumo-movies-svc/internal/semantic"
	"lumo-movies-svc/internal/tmdb"
	"lumo-movies-svc/internal/trending"
)

// protectedPaths mirrors SecurityConfig.PROTECTED_PATHS exactly.
var protectedPaths = []string{
	"/post-movie-comment", "/update-movie-comment", "/delete-movie-comment", "/react-movie-comment",
	// The admin's DMCA takedowns (internal/movies/takedown.go) — called by the site's server with the secret.
	"/admin",
}

func main() {
	cfg := config.Load()
	defer errtrack.Init("lumo-movies-svc")()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := dbx.Dial(ctx, cfg.DatabaseURL, cfg.DBUsername, cfg.DBPassword)
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}
	defer pool.Close()

	dbx.StartKeepAlivePing(ctx, pool, log.Printf)

	if err := blocklist.EnsureTable(ctx, pool); err != nil {
		log.Printf("blocked_titles: could not create the table: %v", err)
	}

	// Catalog changes -> purge the site's edge cache (internal/cachepurge).
	cachepurge.Start(ctx, pool, os.Getenv("CACHE_PURGE_URL"), cfg.InternalSecret, os.Getenv("CACHE_PURGE_DISABLED") == "true")

	// New titles -> IndexNow (Bing, Yandex, …) within ~10 min; Oracle only.
	indexnow.Start(ctx, pool, indexnow.Movies)

	// The indexes the catalog queries need (internal/dbindex), in the background.
	dbindex.Start(ctx, pool, dbindex.Movies)
	// Actors without a profile picture: removed at start (internal/actors/purge.go).
	actors.StartPurge(ctx, pool)

	shutdownMetrics, err := metrics.Start(ctx, cfg.GrafanaEnabled, cfg.GrafanaEndpoint, cfg.GrafanaAuth)
	if err != nil {
		log.Printf("metrics exporter did not start: %v", err)
		shutdownMetrics = func(context.Context) error { return nil }
	}
	defer shutdownMetrics(context.Background())

	tmdbClient := tmdb.New(cfg.TMDBBaseURL, cfg.TMDBAPIKey)
	ratings.NewRefresher(pool, tmdbClient).Start(ctx)

	actorsRepo := actors.NewRepository(pool)
	moviesRepo := movies.NewRepository(pool)
	generateSvc := movies.NewGenerateService(tmdbClient, moviesRepo, actorsRepo)
	// Search by description (internal/semantic; EMBED_URL = the embed container, Oracle only).
	semanticSvc := semantic.New(semantic.Config{TitleTable: "movies", Kind: "movie"}, pool, os.Getenv("EMBED_URL"))
	semanticSvc.Start(ctx)
	moviesSvc := movies.NewService(moviesRepo, generateSvc).WithSemantic(semanticSvc)
	translator := i18n.New(pool, "movie")
	moviesHandlers := movies.NewHandlers(moviesSvc, generateSvc).WithTranslator(translator)

	trendingRepo := trending.NewRepository(pool)
	trendingSvc := trending.NewService(tmdbClient, trendingRepo, moviesRepo, generateSvc)
	trendingHandlers := trending.NewHandlers(trendingSvc).WithTranslator(translator)

	mux := http.NewServeMux()
	moviesHandlers.Register(mux)
	movies.NewTakedown(pool).Register(mux)
	trendingHandlers.Register(mux)
	mux.HandleFunc("GET /heartbeat", func(w http.ResponseWriter, r *http.Request) {
		log.Println("==>>>>>>>>>>>>  Heartbeat request received...!")
	})
	// db-keepalive is separate from StartKeepAlivePing's twice-daily
	// in-process ticker: that ticker only fires while this instance is
	// already running, so it can't stop the DB from idling out while Render
	// itself has the service asleep. This is a public, unauthenticated route
	// (outside protectedPaths) meant to be hit by an external
	// cron/lumo-api-gateway's heartbeat.StartFleetDBKeepAlive so the request
	// itself both wakes the instance and touches the DB. Same shape as
	// lumo-payments-svc/lumo-user-svc's own /db-keepalive.
	mux.HandleFunc("GET /db-keepalive", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		var one int
		if err := pool.QueryRow(pingCtx, "SELECT 1").Scan(&one); err != nil {
			log.Printf("db-keepalive: query failed: %v", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	// management.endpoints.web.exposure.include=health — Render's own health
	// check and any uptime monitor hit this.
	mux.HandleFunc("GET /actuator/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"UP"}`))
	})
	// Plain, non-legacy-named alias of the endpoint above -- this is what
	// lumo-api-gateway's heartbeat.StartFleetHealthPing pings on its own
	// 2-minute schedule to keep every downstream service warm on Render's
	// free tier, independent of an end user ever hitting this service.
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"UP"}`))
	})

	handler := reqlog.Middleware(authmw.Gateway(cfg.InternalSecret, protectedPaths)(mux))

	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      errtrack.Middleware(handler),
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

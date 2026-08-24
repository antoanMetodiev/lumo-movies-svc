# lumo-movies-svc

Movie catalog microservice for AuroraFlix — rewritten from Java/Spring Boot
to Go, endpoint-for-endpoint and behavior-for-behavior compatible, to
compare real-world RAM usage on Render's free tier.

## Run locally

```bash
go run ./cmd/server
```

Needs the same environment variables the Java service used: `DATABASE_URL`,
`DATABASE_USERNAME`, `DATABASE_PASSWORD`, `TMDB_API_KEY`, `TMDB_BASE_URL`,
`INTERNAL_SERVICE_SECRET`, and optionally `GRAFANA_OTLP_ENABLED` /
`GRAFANA_OTLP_ENDPOINT` / `GRAFANA_OTLP_AUTH`.

## Deploy

`Dockerfile` builds a static binary on a distroless base image — no JDK, no
Gradle. Render picks it up the same way it did the Java Dockerfile.

## Structure

- `cmd/server` — entrypoint, wiring
- `internal/models` — wire types (JSON field names match the old Jackson
  output exactly, including its quirks — see the comments in models.go)
- `internal/movies` — the movie catalog, comments, reactions, and the
  TMDB-backed catalog generator (mirrors MovieController/MovieCommentsController
  + MovieService/GenerateMoviesService)
- `internal/trending` — the homepage trending list (mirrors
  TrendingMoviesController/TrendingMoviesService)
- `internal/actors`, `internal/tmdb`, `internal/authmw`, `internal/dbx`,
  `internal/metrics`, `internal/config` — supporting pieces, each with a
  package doc comment pointing at the Java class it replaces

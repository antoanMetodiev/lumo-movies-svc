// Package dbtest spins up a real, throwaway Postgres instance (via
// testcontainers-go + Docker) for integration tests that need to exercise
// actual SQL — repository/service code that a pure-function unit test can't
// reach. Requires a running Docker daemon; tests using this package are
// skipped automatically with `go test -short`.
package dbtest

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// The ryuk reaper sidecar (used to garbage-collect containers if a test
// process dies uncleanly) needs the container to dial back to the host. On
// Windows with Docker Desktop's named-pipe/WSL2 networking that callback
// reliably hangs forever instead of failing fast. StartPool always
// terminates its container via t.Cleanup, so the reaper isn't needed for
// correctness here — disable it so container startup doesn't hang.
func init() {
	if _, set := os.LookupEnv("TESTCONTAINERS_RYUK_DISABLED"); !set {
		os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	}
}

// schema mirrors the tables Hibernate originally created for these entities
// — actors, movies (+images/comments/reactions join tables), movies_actors,
// and trending_movies — using exactly the column names/types the repository
// code in internal/movies, internal/actors and internal/trending scans
// against.
const schema = `
CREATE TABLE actors (
	id                  uuid PRIMARY KEY,
	image_url           text,
	biography           text,
	facebook_username   text,
	instagram_username  text,
	twitter_username    text,
	youtube_channel     text,
	imdb_id             text,
	birthday            text,
	known_for           text,
	place_of_birth      text,
	gender              text,
	popularity          text,
	name_in_real_life   text NOT NULL
);

CREATE TABLE movies (
	id                  uuid PRIMARY KEY,
	version             bigint NOT NULL DEFAULT 0,
	title               text NOT NULL,
	poster_img_url      text NOT NULL,
	special_text        text,
	trailer_url         text,
	search_tag          text NOT NULL,
	genres              text NOT NULL,
	description         text,
	release_date        text,
	tmdb_rating         text,
	background_img_url  text,
	created_at          timestamptz NOT NULL,
	video_url           text NOT NULL,
	tmdb_id             text,
	fmoon_player        text,
	abs_player          text,
	vidme_player        text,
	players_checked     boolean NOT NULL DEFAULT false,
	subtitle_checked_by text[]  NOT NULL DEFAULT '{}',
	has_bg_audio        boolean NOT NULL DEFAULT false,
	trailer_urls        text NOT NULL DEFAULT '{}'
);

CREATE TABLE movies_images (
	id          uuid PRIMARY KEY,
	version     bigint NOT NULL DEFAULT 0,
	image_type  text NOT NULL,
	image_url   text NOT NULL,
	movie_id    uuid NOT NULL REFERENCES movies(id)
);

CREATE TABLE movies_actors (
	movie_id  uuid NOT NULL REFERENCES movies(id),
	actor_id  uuid NOT NULL REFERENCES actors(id),
	PRIMARY KEY (movie_id, actor_id)
);

CREATE TABLE movies_comments (
	id                  uuid PRIMARY KEY,
	version             bigint NOT NULL DEFAULT 0,
	comment_text        text NOT NULL,
	author_username     text NOT NULL,
	author_full_name    text NOT NULL,
	author_img_url      text,
	author_id           text NOT NULL,
	rating              double precision,
	created_at          text NOT NULL,
	movie_id            uuid NOT NULL REFERENCES movies(id)
);

CREATE TABLE movie_comment_reactions (
	id             uuid PRIMARY KEY,
	comment_id     uuid NOT NULL REFERENCES movies_comments(id),
	user_id        text NOT NULL,
	username       text NOT NULL,
	full_name      text NOT NULL,
	img_url        text,
	reaction_type  text NOT NULL,
	created_at     text NOT NULL
);

CREATE TABLE trending_movies (
	id                  uuid PRIMARY KEY,
	version             bigint NOT NULL DEFAULT 0,
	title               text NOT NULL,
	poster_img_url      text NOT NULL,
	special_text        text,
	trailer_url         text,
	search_tag          text NOT NULL,
	genres              text NOT NULL,
	description         text,
	release_date        text,
	tmdb_rating         text,
	background_img_url  text,
	created_at          timestamptz NOT NULL,
	movie_id            text NOT NULL,
	trailer_video_url   text NOT NULL,
	logo_url            text
);

CREATE TABLE blocked_titles (
	tmdb_id    text PRIMARY KEY,
	title      text NOT NULL DEFAULT '',
	reason     text NOT NULL DEFAULT '',
	blocked_at timestamptz NOT NULL DEFAULT now()
);

-- TMDB translations (tools/translations-backfill creates the real one).
CREATE TABLE title_translations (
	kind               text NOT NULL,
	tmdb_id            text NOT NULL,
	locale             text NOT NULL,
	title              text,
	description        text,
	special_text       text,
	poster_img_url     text,
	background_img_url text,
	logo_url           text,
	trailer_url        text,
	media_checked      boolean NOT NULL DEFAULT false,
	updated_at         timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (kind, tmdb_id, locale)
);

-- TMDB facts (tools/translations-backfill creates the real one) — only the
-- columns the subtitle pipeline reads.
CREATE TABLE title_facts (
	kind              text NOT NULL,
	tmdb_id           text NOT NULL,
	original_title    text,
	original_language text,
	PRIMARY KEY (kind, tmdb_id)
);
`

// allTables lists every table Reset truncates, in no particular order —
// TRUNCATE ... CASCADE in a single statement handles FK dependencies itself.
var allTables = []string{
	"movie_comment_reactions", "movies_comments", "movies_images", "movies_actors",
	"trending_movies", "movies", "actors", "title_translations", "title_facts", "blocked_titles",
}

// Start launches a fresh Postgres container, applies schema, and returns a
// connected pool plus a shutdown func that closes the pool and terminates
// the container. Intended for a package's TestMain, so every test in that
// package shares one container instead of paying container-startup cost
// per test.
func Start(ctx context.Context) (pool *pgxpool.Pool, shutdown func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	ctr, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("testdb"),
		postgres.WithUsername("testuser"),
		postgres.WithPassword("testpass"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
			wait.ForListeningPort("5432/tcp"),
		),
	)
	if err != nil {
		return nil, nil, err
	}

	connStr, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		testcontainers.TerminateContainer(ctr)
		return nil, nil, err
	}

	pool, err = pgxpool.New(ctx, connStr)
	if err != nil {
		testcontainers.TerminateContainer(ctr)
		return nil, nil, err
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		testcontainers.TerminateContainer(ctr)
		return nil, nil, err
	}

	if _, err := pool.Exec(ctx, schema); err != nil {
		pool.Close()
		testcontainers.TerminateContainer(ctr)
		return nil, nil, err
	}

	shutdown = func() {
		pool.Close()
		testcontainers.TerminateContainer(ctr)
	}
	return pool, shutdown, nil
}

// Reset empties every table (CASCADE handles FK ordering) so each test using
// a shared pool starts from a clean slate.
func Reset(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, "TRUNCATE "+joinTables()+" RESTART IDENTITY CASCADE")
	return err
}

func joinTables() string {
	out := allTables[0]
	for _, t := range allTables[1:] {
		out += ", " + t
	}
	return out
}

// StartPool launches a dedicated Postgres container for a single test,
// applies schema, and returns a connected pool. The container and pool are
// both torn down via t.Cleanup. Skips the test outright under
// `go test -short` (no Docker dependency in that mode). Prefer Start (via a
// package's TestMain) plus Reset for packages with many integration tests —
// a container per test is simple but slow.
func StartPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping Postgres integration test in -short mode")
	}

	pool, shutdown, err := Start(context.Background())
	if err != nil {
		t.Fatalf("failed to start postgres container (is Docker running?): %v", err)
	}
	t.Cleanup(shutdown)

	return pool
}

package movies

import (
	"context"
	"net/url"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"lumo-movies-svc/internal/dbindex"
)

// The title search was rewritten (2026-12-03) from
// "title ILIKE … OR tmdb_id IN (subquery)" to a UNION so it can use the
// trigram indexes. These tests run the old SQL and the repository's new SQL
// on the same rows and require the very same answer.
//
//	docker run -d --rm --name dbindex-test -e POSTGRES_PASSWORD=pw -p 15433:5432 postgres:16
//	DBINDEX_TEST_DATABASE_URL=postgres://postgres:pw@localhost:15433/postgres go test ./internal/movies/ -run Search -count=1 -v
//
// Skipped without the variable, with -short, and for any host but localhost.

const oldTitleCondition = `(title ILIKE '%' || $1 || '%' OR tmdb_id IN (SELECT tmdb_id FROM title_translations WHERE kind = 'movie' AND title ILIKE '%' || $1 || '%'))`

const searchSchema = `
DROP TABLE IF EXISTS movies_actors, movies, title_translations, actor_translations, actors CASCADE;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE TABLE actors (id uuid PRIMARY KEY, name_in_real_life text NOT NULL, imdb_id text);
CREATE TABLE actor_translations (imdb_id text, locale text, name text, PRIMARY KEY (imdb_id, locale));
CREATE TABLE title_translations (kind text, tmdb_id text, locale text, title text, PRIMARY KEY (kind, tmdb_id, locale));
CREATE TABLE movies (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), title varchar(255) NOT NULL, poster_img_url text NOT NULL DEFAULT 'p',
	release_date varchar(255), video_url varchar(255) NOT NULL DEFAULT 'v', tmdb_id varchar(255), tmdb_rating varchar(255),
	genres varchar(255), special_text text, has_bg_audio boolean, created_at timestamptz DEFAULT now(),
	players_checked boolean NOT NULL DEFAULT false);
CREATE TABLE movies_actors (movie_id uuid NOT NULL REFERENCES movies(id), actor_id uuid NOT NULL REFERENCES actors(id));

INSERT INTO movies (title, tmdb_id) VALUES
	('Dune', '438631'), ('Dune: Part Two', '693134'), ('DUNE (1984)', '841'),
	('Paddington', '116149'), ('Paddington 2', '346648'), ('Paddington in Peru', '516729'),
	('Paddington in Peru', '516729'),  -- a duplicate row, as the real catalog has
	('Amélie', '194'), ('Spider-Man: No Way Home', '634649'), ('O''Brother', '134'),
	('100% Wolf', '503314'), ('Under_score', '1'), ('Без превод', NULL), ('Blade Runner 2049', '335984');
INSERT INTO title_translations VALUES
	('movie', '116149', 'bg', 'Падингтън'), ('movie', '346648', 'bg', 'Падингтън 2'), ('movie', '516729', 'bg', 'Падингтън в Перу'),
	('movie', '438631', 'bg', 'Дюн'), ('movie', '693134', 'bg', 'Дюн: Част втора'),
	('movie', '634649', 'bg', 'Спайдър-мен: Няма път към дома'),
	('tv', '116149', 'bg', 'Сериал, не филм'),  -- another kind must never match
	('movie', '999999', 'bg', 'Превод без филм');
INSERT INTO actors VALUES
	(gen_random_uuid(), 'Antonio Banderas', 'nm0000104'), (gen_random_uuid(), 'Ben Whishaw', 'nm0924210'),
	(gen_random_uuid(), 'BANDERAS Junior', 'nm1'), (gen_random_uuid(), 'Ана Папазова', 'nm2'), (gen_random_uuid(), 'Zoë Kravitz', 'nm3');
`

var searchTerms = []string{"dune", "DUNE", "Dun", "паддинг", "Падинг", "ПАДИНГ", "перу", "дюн", "ин", "a", "2", "",
	"%", "_", "100%", "o'b", "amé", "AMÉ", "spider-man", "спайдър", "сериал", "превод", "2049", "zzz"}

func searchPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	raw := os.Getenv("DBINDEX_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("DBINDEX_TEST_DATABASE_URL not set — see search_integration_test.go")
	}
	if u, err := url.Parse(raw); err != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") {
		t.Fatal("DBINDEX_TEST_DATABASE_URL must be a local throwaway database")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, searchSchema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, _, err := dbindex.Ensure(ctx, pool, dbindex.Movies); err != nil {
		t.Fatal(err)
	}
	return pool
}

func oldIDs(t *testing.T, pool *pgxpool.Pool, query string, args ...any) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func TestSearchFindsTheSameAsBefore(t *testing.T) {
	pool := searchPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	anyHit := false

	for _, term := range searchTerms {
		want := oldIDs(t, pool, `SELECT id::text FROM movies WHERE `+oldTitleCondition, term)
		anyHit = anyHit || len(want) > 0

		var wantCount int64
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM movies WHERE `+oldTitleCondition, term).Scan(&wantCount); err != nil {
			t.Fatal(err)
		}
		gotCount, err := repo.FindMoviesCountByTitle(ctx, term)
		if err != nil || gotCount != wantCount {
			t.Errorf("%q: count %d (%v), want %d", term, gotCount, err, wantCount)
		}

		full, err := repo.FindByTitleOrSearchTag(ctx, term)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, m := range full {
			got = append(got, m.ID.String())
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%q: full search %v, want %v", term, got, want)
		}

		// Suggestions: same order (title), same pages.
		wantPage := oldIDs(t, pool, `SELECT id::text FROM movies WHERE `+oldTitleCondition+` ORDER BY title ASC LIMIT 1000`, term)
		page, err := repo.SearchMoviesMatchingResults(ctx, term, 1000, 0)
		if err != nil {
			t.Fatal(err)
		}
		got = got[:0]
		for _, m := range page {
			got = append(got, m.ID.String())
		}
		slices.Sort(got)
		if !slices.Equal(got, wantPage) {
			t.Errorf("%q: suggestions %v, want %v", term, got, wantPage)
		}
	}
	if !anyHit {
		t.Fatal("no term matched anything — the test data is wrong")
	}
}

func TestSearchFindsBulgarianTitles(t *testing.T) {
	pool := searchPool(t)
	repo := NewRepository(pool)
	got, err := repo.SearchMoviesMatchingResults(context.Background(), "падингтън в", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Both rows of the duplicated movie, nothing of the "tv" translation.
	if len(got) != 2 || got[0].Title != "Paddington in Peru" {
		t.Fatalf("got %+v", got)
	}
}

func TestSuggestionsPageInTitleOrder(t *testing.T) {
	pool := searchPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	var titles []string
	for offset := 0; offset < 10; offset += 2 {
		page, err := repo.SearchMoviesMatchingResults(ctx, "a", 2, offset)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range page {
			titles = append(titles, m.Title)
		}
	}
	if !slices.IsSorted(titles) || len(titles) < 6 {
		t.Fatalf("pages not in title order: %v", titles)
	}
}

// The actor filter and suggestions went from LOWER(x) LIKE LOWER(y) to ILIKE.
func TestActorMatchIsUnchanged(t *testing.T) {
	pool := searchPool(t)
	for _, term := range []string{"bander", "BANDER", "whi", "ана", "АНА", "zoë", "ZOË", "a", "", "%", "nobody"} {
		want := oldIDs(t, pool, `SELECT id::text FROM actors WHERE LOWER(name_in_real_life) LIKE LOWER('%' || $1 || '%')`, term)
		got := oldIDs(t, pool, `SELECT id::text FROM actors WHERE name_in_real_life ILIKE '%' || $1 || '%'`, term)
		if !slices.Equal(got, want) {
			t.Errorf("%q: ILIKE %v, LOWER LIKE %v", term, got, want)
		}
	}
}

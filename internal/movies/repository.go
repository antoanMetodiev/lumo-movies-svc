// Package movies mirrors feather.repositories.MovieRepository +
// feather.services.MovieService/GenerateMoviesService — same SQL, same
// business rules, same endpoint contracts.
package movies

import (
	"context"
	"errors"
	"lumo-movies-svc/internal/enrich"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"lumo-movies-svc/internal/blocklist"
	"lumo-movies-svc/internal/models"
)

var ErrNotFound = errors.New("not found")

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func scanCinemaRecordResponse(row pgx.CollectableRow) (models.CinemaRecordResponse, error) {
	var c models.CinemaRecordResponse
	err := row.Scan(&c.ID, &c.Title, &c.PosterImgURL, &c.ReleaseDate, &c.VideoURL, &c.TmdbID, &c.TmdbRating, &c.Genres, &c.SpecialText, &c.HasBgAudio)
	return c, err
}

// GetThirtyMoviesRawData mirrors MovieRepository.getThirthyMoviesRawData.
func (r *Repository) GetThirtyMoviesRawData(ctx context.Context, size, offset int) ([]models.CinemaRecordResponse, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, title, poster_img_url, release_date, video_url, tmdb_id, tmdb_rating, genres, special_text, COALESCE(has_bg_audio, false)
		 FROM movies ORDER BY created_at DESC LIMIT $1 OFFSET $2`, size, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, scanCinemaRecordResponse)
}

// movieTitleMatchSQL is the title-search condition ($1 = the search text):
// the English title or any translated one contains it, case-insensitively.
// Written as a UNION so each half can use its trigram index (movies_title_index,
// title_translations_title_trgm — see internal/dbindex); the earlier
// "title ILIKE … OR tmdb_id IN (subquery)" form forced a full scan of both
// tables on every search. Same rows as before (dbindex search test).
const movieTitleMatchSQL = `id IN (
	SELECT id FROM movies WHERE title ILIKE '%' || $1 || '%'
	UNION
	SELECT m.id FROM movies m JOIN title_translations t ON t.kind = 'movie' AND t.tmdb_id = m.tmdb_id
	WHERE t.title ILIKE '%' || $1 || '%')`

// movieSearchOrderSQL ranks title-search matches ($1 = the search text): a
// title that is exactly the search text first (any case, English or
// translated), then the best rated (tmdb_rating is text: NULLIF+CAST), then
// A–Z. People most likely look for the well-known titles (owner, 2026-12-07).
const movieSearchOrderSQL = ` ORDER BY
	(LOWER(title) = LOWER($1) OR EXISTS (
		SELECT 1 FROM title_translations tt
		WHERE tt.kind = 'movie' AND tt.tmdb_id = movies.tmdb_id AND LOWER(tt.title) = LOWER($1))) DESC,
	CAST(NULLIF(tmdb_rating, '') AS DOUBLE PRECISION) DESC NULLS LAST,
	title ASC, id ASC`

// FindMoviesCountByTitle mirrors
// findMoviesCountByTitleOrSearchTagContainingIgnoreCase (which, despite the
// name, only ever checked `title`). Like FindByTitleOrSearchTag and
// SearchMoviesMatchingResults, it also matches the Bulgarian / Greek /
// Spanish titles in title_translations ("Генезис" finds Inception).
func (r *Repository) FindMoviesCountByTitle(ctx context.Context, title string) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `SELECT count(*) FROM movies WHERE `+movieTitleMatchSQL, title).Scan(&count)
	return count, err
}

// FindByTitleOrSearchTag mirrors findByTitleOrSearchTagContainingIgnoreCase.
func (r *Repository) FindByTitleOrSearchTag(ctx context.Context, title string) ([]models.CinemaRecordResponse, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, title, poster_img_url, release_date, video_url, tmdb_id, tmdb_rating, genres, special_text, COALESCE(has_bg_audio, false)
		 FROM movies WHERE `+movieTitleMatchSQL+movieSearchOrderSQL, title)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, scanCinemaRecordResponse)
}

func (r *Repository) FindMoviesCountByGenre(ctx context.Context, genre string) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM movies WHERE LOWER(genres) LIKE LOWER('%' || $1 || '%')`, genre).Scan(&count)
	return count, err
}

func (r *Repository) FindByGenreNextTwentyMovies(ctx context.Context, genre string, size, offset int) ([]models.CinemaRecordResponse, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, title, poster_img_url, release_date, video_url, tmdb_id, tmdb_rating, genres, special_text, COALESCE(has_bg_audio, false)
		 FROM movies WHERE LOWER(genres) LIKE LOWER('%' || $1 || '%')
		 ORDER BY created_at DESC LIMIT $2 OFFSET $3`, genre, size, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, scanCinemaRecordResponse)
}

// DiscoverMovies mirrors MovieRepository.discoverMovies — identical SQL,
// including the tmdb_rating NULLIF+CAST sort trick (it's stored as text).
// bgAudio keeps only the movies with a Bulgarian dub (has_bg_audio, see
// SetBgAudioMovies).
func (r *Repository) DiscoverMovies(ctx context.Context, genre, year, actorName, sort *string, bgAudio bool, size, offset int, ids []string) ([]models.CinemaRecordResponse, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT m.id, m.title, m.poster_img_url, m.release_date, m.video_url, m.tmdb_id, m.tmdb_rating, m.genres, m.special_text, COALESCE(m.has_bg_audio, false)
		FROM movies m
		WHERE ($1::text IS NULL OR LOWER(m.genres) LIKE LOWER('%' || $1 || '%'))
		AND ($2::text IS NULL OR m.release_date LIKE $2 || '%')
		AND ($3::text IS NULL OR EXISTS (
		  SELECT 1 FROM movies_actors ma JOIN actors a ON a.id = ma.actor_id
		  WHERE ma.movie_id = m.id AND a.name_in_real_life ILIKE '%' || $3 || '%'
		))
		AND (NOT $7 OR m.has_bg_audio)
		AND ($8::uuid[] IS NULL OR m.id = ANY($8::uuid[]))
		ORDER BY
		  (array_position($8::uuid[], m.id) - 1) / `+aboutRatingBucket+` ASC NULLS LAST,
		  CASE WHEN $8::uuid[] IS NOT NULL THEN CAST(NULLIF(m.tmdb_rating, '') AS DOUBLE PRECISION) END DESC NULLS LAST,
		  array_position($8::uuid[], m.id) ASC NULLS LAST,
		  CASE WHEN $4 = 'top_rated' THEN CAST(NULLIF(m.tmdb_rating, '') AS DOUBLE PRECISION) END DESC NULLS LAST,
		  CASE WHEN $4 = 'oldest' THEN m.release_date END ASC,
		  CASE WHEN $4 = 'newest' OR $4 IS NULL THEN m.release_date END DESC,
		  m.created_at DESC
		LIMIT $5 OFFSET $6`,
		genre, year, actorName, sort, size, offset, bgAudio, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, scanCinemaRecordResponse)
}

// MovieYears lists the release years that have at least one title, newest
// first — the year filter's options on /movies (no empty years). release_date
// is text (YYYY-MM-DD); rows without a usable year are left out.
func (r *Repository) MovieYears(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT LEFT(release_date, 4) AS y FROM movies
		WHERE release_date ~ '^[12][0-9]{3}'
		ORDER BY y DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *Repository) DiscoverMoviesCount(ctx context.Context, genre, year, actorName *string, bgAudio bool, ids []string) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM movies m
		WHERE ($1::text IS NULL OR LOWER(m.genres) LIKE LOWER('%' || $1 || '%'))
		AND ($2::text IS NULL OR m.release_date LIKE $2 || '%')
		AND ($3::text IS NULL OR EXISTS (
		  SELECT 1 FROM movies_actors ma JOIN actors a ON a.id = ma.actor_id
		  WHERE ma.movie_id = m.id AND a.name_in_real_life ILIKE '%' || $3 || '%'
		))
		AND (NOT $4 OR m.has_bg_audio)
		AND ($5::uuid[] IS NULL OR m.id = ANY($5::uuid[]))`, genre, year, actorName, bgAudio, ids).Scan(&count)
	return count, err
}

// FindByVideoURL loads a movie's own columns (not its associations) by an
// exact video_url match — mirrors MovieRepository.findByVideoURL. Used for
// dedup checks against a fully-known, freshly-constructed URL (generate.go,
// trending/service.go); GetConcreteMovieDetails uses FindByVideoURLSuffix
// instead since it only has the trailing id and exact match is too brittle
// there.
func (r *Repository) FindByVideoURL(ctx context.Context, videoURL string) (*models.Movie, error) {
	row := r.pool.QueryRow(ctx, movieColumnsSQL+" FROM movies WHERE video_url = $1", videoURL)
	m, err := scanMovie(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// FindByVideoURLSuffix loads a movie's own columns (not its associations) by
// the trailing "/{tmdbId}" segment of its video_url, matching the same
// trailing-id convention used everywhere else (extractTMDBMovieIDFromVideoURL,
// the my-app frontend's parseMovieIdFromSlug) instead of requiring an exact,
// byte-for-byte match against a reconstructed "https://vidsrc.icu/embed/movie/"
// + id string. An exact-match lookup is brittle: any drift in the stored
// video_url (different scheme, mirror domain, trailing slash) makes it
// silently return zero rows and the endpoint 500 as "not found" even though
// the movie clearly exists (e.g. it still shows up in search/discover).
func (r *Repository) FindByVideoURLSuffix(ctx context.Context, tmdbIDSuffix string) (*models.Movie, error) {
	row := r.pool.QueryRow(ctx,
		movieColumnsSQL+" FROM movies WHERE right(video_url, length($1) + 1) = '/' || $1",
		tmdbIDSuffix)
	m, err := scanMovie(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// FindByTmdbID loads a movie's own columns by the tmdb_id column directly.
// This is now the primary lookup path for GetConcreteMovieDetails — records
// are being backfilled with a real tmdb_id, and once a row has one it's an
// exact, indexable match instead of the brittle video_url suffix scan below.
func (r *Repository) FindByTmdbID(ctx context.Context, tmdbID string) (*models.Movie, error) {
	row := r.pool.QueryRow(ctx, movieColumnsSQL+" FROM movies WHERE tmdb_id = $1", tmdbID)
	m, err := scanMovie(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

// FindByID loads a movie's own columns by primary key.
func (r *Repository) FindByID(ctx context.Context, id uuid.UUID) (*models.Movie, error) {
	row := r.pool.QueryRow(ctx, movieColumnsSQL+" FROM movies WHERE id = $1", id)
	m, err := scanMovie(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

const movieColumnsSQL = `SELECT id, version, title, poster_img_url, special_text, trailer_url,
	search_tag, genres, description, release_date, tmdb_rating, background_img_url, created_at,
	video_url, tmdb_id, players_checked, trailer_urls, COALESCE(has_bg_audio, false)`

func scanMovie(row pgx.Row) (models.Movie, error) {
	var m models.Movie
	var trailerURLsRaw *string
	err := row.Scan(
		&m.ID, &m.Version, &m.Title, &m.PosterImgURL, &m.SpecialText, &m.TrailerURL,
		&m.SearchTag, &m.Genres, &m.Description, &m.ReleaseDate, &m.TmdbRating, &m.BackgroundImgURL, &m.CreatedAt,
		&m.VideoURL, &m.TmdbID, &m.PlayersChecked, &trailerURLsRaw, &m.HasBgAudio,
	)
	if err != nil {
		return m, err
	}
	m.TrailerURLs = decodeStringList(trailerURLsRaw)
	return m, nil
}

// decodeStringList mirrors StringListConverter.convertToEntityAttribute:
// "{}" or NULL -> empty list, otherwise a "{a,b,c}" string split on commas
// (no escaping — matches the Java converter's own limitation exactly).
func decodeStringList(raw *string) []string {
	if raw == nil || *raw == "" || *raw == "{}" {
		return []string{}
	}
	cleaned := strings.NewReplacer("{", "", "}", "").Replace(*raw)
	if cleaned == "" {
		return []string{}
	}
	return strings.Split(cleaned, ",")
}

// encodeStringList mirrors StringListConverter.convertToDatabaseColumn.
func encodeStringList(list []string) string {
	if len(list) == 0 {
		return "{}"
	}
	return "{" + strings.Join(list, ",") + "}"
}

func (r *Repository) Count(ctx context.Context) (int64, error) {
	var count int64
	err := r.pool.QueryRow(ctx, "SELECT count(*) FROM movies").Scan(&count)
	return count, err
}

// FindActorLatestMovies mirrors MovieRepository.findActorLatestMovies.
func (r *Repository) FindActorLatestMovies(ctx context.Context, imdbID string) ([]models.ActorLatestMovies, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT m.video_url, m.poster_img_url, m.title, m.tmdb_rating, m.release_date, m.tmdb_id
		FROM movies m
		JOIN movies_actors ma ON ma.movie_id = m.id
		JOIN actors a ON ma.actor_id = a.id
		WHERE a.imdb_id = $1`, imdbID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.ActorLatestMovies
	for rows.Next() {
		var a models.ActorLatestMovies
		var tmdbRating, releaseDate, tmdbID *string
		if err := rows.Scan(&a.VideoURL, &a.PosterURL, &a.Title, &tmdbRating, &releaseDate, &tmdbID); err != nil {
			return nil, err
		}
		if tmdbRating != nil {
			a.TmdbRating = *tmdbRating
		}
		if releaseDate != nil {
			a.ReleaseDate = *releaseDate
		}
		if tmdbID != nil {
			a.TmdbID = *tmdbID
		}
		a.Type = "MOVIE"
		out = append(out, a)
	}
	if out == nil {
		out = []models.ActorLatestMovies{}
	}
	return out, rows.Err()
}

// SearchMoviesMatchingResults is the autocomplete-style search backing
// search-movies-matching-results — paginated via limit/offset so callers
// (e.g. the "add titles" search in a playlist) can page through more than
// one screenful of matches instead of being stuck with a hard 5-row cap.
// ORDER BY is required for LIMIT/OFFSET to paginate deterministically —
// without it, Postgres is free to return rows in a different order between
// calls, which would skip or duplicate rows across pages.
func (r *Repository) SearchMoviesMatchingResults(ctx context.Context, searchTitle string, limit, offset int) ([]models.CinemaRecordResponse, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, title, poster_img_url, release_date, video_url, tmdb_id, tmdb_rating, genres, special_text, COALESCE(has_bg_audio, false)
		 FROM movies WHERE `+movieTitleMatchSQL+movieSearchOrderSQL+` LIMIT $2 OFFSET $3`, searchTitle, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, scanCinemaRecordResponse)
}

// LoadCastList mirrors Movie.castList (@ManyToMany via movies_actors),
// EAGER-loaded in Java — fetched on demand here instead, only where the full
// Movie entity's JSON shape is actually needed (GET /get-movie-details).
func (r *Repository) LoadCastList(ctx context.Context, movieID uuid.UUID) ([]models.Actor, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT a.id, a.image_url, a.biography, a.facebook_username, a.instagram_username,
			a.twitter_username, a.youtube_channel, a.imdb_id, a.birthday, a.known_for,
			a.place_of_birth, a.gender, a.popularity, a.name_in_real_life
		FROM actors a JOIN movies_actors ma ON ma.actor_id = a.id
		WHERE ma.movie_id = $1`, movieID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.Actor
	for rows.Next() {
		var a models.Actor
		if err := rows.Scan(&a.ID, &a.ImageURL, &a.Biography, &a.FacebookUsername, &a.InstagramUsername,
			&a.TwitterUsername, &a.YoutubeChannel, &a.ImdbID, &a.Birthday, &a.KnownFor,
			&a.PlaceOfBirth, &a.Gender, &a.Popularity, &a.NameInRealLife); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if out == nil {
		out = []models.Actor{}
	}
	return out, rows.Err()
}

// LoadImagesList mirrors Movie.imagesList. version is COALESCE'd to 0: a
// batch of ~464 legacy movies (pre-dating this Go rewrite) has NULL version
// on every one of their movies_images rows, which used to make this scan
// fail outright — since version here is just Hibernate's optimistic-lock
// column (never read by any caller), defaulting a missing value to 0 is
// harmless and fixes /get-movie-details 500ing for all of them (e.g. The
// Social Network, Parasite, Parasite in Love).
func (r *Repository) LoadImagesList(ctx context.Context, movieID uuid.UUID) ([]models.MovieImage, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, COALESCE(version, 0), image_type, image_url FROM movies_images WHERE movie_id = $1`, movieID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.MovieImage
	for rows.Next() {
		var img models.MovieImage
		if err := rows.Scan(&img.ID, &img.Version, &img.ImageType, &img.ImageURL); err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	if out == nil {
		out = []models.MovieImage{}
	}
	return out, rows.Err()
}

// LoadMovieComments mirrors Movie.movieComments (used only inside the full
// Movie JSON returned by /get-movie-details — the comments list/pagination
// endpoints use GetNext10Comments below instead). version is COALESCE'd to 0
// for the same reason as LoadImagesList: legacy rows can have a NULL version.
func (r *Repository) LoadMovieComments(ctx context.Context, movieID uuid.UUID) ([]models.MovieComment, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, COALESCE(version, 0), comment_text, author_username, author_full_name, author_img_url,
			author_id, rating, created_at
		FROM movies_comments WHERE movie_id = $1 ORDER BY created_at DESC`, movieID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanComments(rows)
}

// InsertMovie mirrors GenerateMoviesService.saveMovie + Movie.addAllImages:
// one movie row, its images, and the movies_actors links to already-managed
// actor ids. Runs in a transaction since it's several statements that must
// land together.
//
// The VALUES tuple below previously listed $1 through $20 against only 18
// columns (3 stray extra placeholders past the 17 actual args, id included)
// — Postgres rejects that outright at prepare time ("INSERT has more
// expressions than target columns", SQLSTATE 42601), so every call here was
// failing before ever reaching the images/cast inserts below. Fixed to the
// correct $1..$17.
func (r *Repository) InsertMovie(ctx context.Context, m *models.Movie, castActorIDs []uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}

	// Taken down on a copyright request (internal/movies/takedown.go): never again.
	if m.TmdbID != nil {
		blocked, err := blocklist.IsBlocked(ctx, tx, *m.TmdbID)
		if err != nil {
			return err
		}
		if blocked {
			return blocklist.ErrBlocked
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO movies (id, version, title, poster_img_url, special_text, trailer_url,
			search_tag, genres, description, release_date, tmdb_rating, background_img_url, created_at,
			video_url, tmdb_id, players_checked, trailer_urls)
		VALUES ($1,0,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		m.ID, m.Title, m.PosterImgURL, m.SpecialText, m.TrailerURL,
		m.SearchTag, m.Genres, m.Description, m.ReleaseDate, m.TmdbRating, m.BackgroundImgURL, m.CreatedAt,
		m.VideoURL, m.TmdbID, m.PlayersChecked, encodeStringList(m.TrailerURLs),
	)
	if err != nil {
		return err
	}

	for _, img := range m.ImagesList {
		if img.ID == uuid.Nil {
			img.ID = uuid.New()
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO movies_images (id, version, image_type, image_url, movie_id) VALUES ($1,0,$2,$3,$4)`,
			img.ID, img.ImageType, img.ImageURL, m.ID)
		if err != nil {
			return err
		}
	}

	for _, actorID := range castActorIDs {
		_, err = tx.Exec(ctx,
			`INSERT INTO movies_actors (movie_id, actor_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
			m.ID, actorID)
		if err != nil {
			return err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	// Translations, artwork and facts for the new title — in the background
	// (internal/enrich); the sync in tools/translations-backfill catches misses.
	if m.TmdbID != nil {
		enrich.Title(r.pool, "movie", *m.TmdbID)
	}
	return nil
}

// FindMoviesWithoutSubtitles backs GET /get50moviesWithoutSubtitles: up to 50
// movies still awaiting a players check. Only rows with a tmdb_id are
// eligible — that's the sole key AddSubtitles/UpdateSubtitlesByTmdbID has to
// save the checked player back, so a row without one can't round-trip.
func (r *Repository) FindMoviesWithoutSubtitles(ctx context.Context) ([]models.SubtitleCandidate, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT m.tmdb_id, m.title, m.release_date, f.original_title, f.original_language
		FROM movies m
		LEFT JOIN title_facts f ON f.kind = 'movie' AND f.tmdb_id = m.tmdb_id
		WHERE m.players_checked = false AND m.tmdb_id IS NOT NULL
		ORDER BY m.created_at ASC
		LIMIT 50`)
	if err != nil {
		return nil, err
	}
	return scanSubtitleCandidates(rows)
}

// scanSubtitleCandidates reads (tmdb_id, title, release_date, original_title,
// original_language) rows. Year is release_date's first 4 characters, ""
// when it's missing.
func scanSubtitleCandidates(rows pgx.Rows) ([]models.SubtitleCandidate, error) {
	defer rows.Close()

	out := []models.SubtitleCandidate{}
	for rows.Next() {
		var c models.SubtitleCandidate
		var releaseDate *string
		if err := rows.Scan(&c.TmdbID, &c.Title, &releaseDate, &c.OriginalTitle, &c.OriginalLanguage); err != nil {
			return nil, err
		}
		if releaseDate != nil {
			c.ReleaseDate = *releaseDate
			if len(*releaseDate) >= 4 {
				c.Year = (*releaseDate)[:4]
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// FindNewestMoviesForSubtitleFallback backs
// GET /get-newest-movies-for-subtitle-fallback (cloud-movies-subtitles-generators):
// one page of movies, newest release_date first, that every provider in
// checkedBy has already checked (the scrapers, which found nothing), and
// that provider hasn't checked yet — except movies released on or after
// recheckSince ("" = none), which are returned even when provider already
// checked them, since Bulgarian subtitles for new films appear late.
// Keyset-paginated on (release_date, tmdb_id) descending: pass the last
// row's ReleaseDate/TmdbID as beforeDate/beforeID, "" for the first page.
// Movies without a release_date come last. One row per tmdb_id.
func (r *Repository) FindNewestMoviesForSubtitleFallback(ctx context.Context, provider string, checkedBy []string, recheckSince, beforeDate, beforeID string, limit int) ([]models.SubtitleCandidate, error) {
	if checkedBy == nil {
		checkedBy = []string{}
	}
	rows, err := r.pool.Query(ctx, `
		SELECT t.tmdb_id, t.title, t.release_date, t.original_title, t.original_language
		FROM (
			SELECT DISTINCT ON (m.tmdb_id)
			       m.tmdb_id, m.title, COALESCE(m.release_date, '') AS release_date,
			       f.original_title, f.original_language
			FROM movies m
			LEFT JOIN title_facts f ON f.kind = 'movie' AND f.tmdb_id = m.tmdb_id
			WHERE m.tmdb_id IS NOT NULL
			  AND m.subtitle_checked_by @> $2::text[]
			  AND ($1 = ''
			       OR NOT ($1 = ANY(m.subtitle_checked_by))
			       OR ($3 <> '' AND COALESCE(m.release_date, '') >= $3))
			ORDER BY m.tmdb_id, m.created_at
		) t
		WHERE $5 = '' OR (t.release_date, t.tmdb_id) < ($4, $5)
		ORDER BY t.release_date DESC, t.tmdb_id DESC
		LIMIT $6`, provider, checkedBy, recheckSince, beforeDate, beforeID, limit)
	if err != nil {
		return nil, err
	}
	return scanSubtitleCandidates(rows)
}

// FindRecentMoviesForSubtitleRecheck backs GET /get-recent-movies-for-subtitle-recheck:
// every movie with a tmdb_id released between since and until (inclusive,
// both "YYYY-MM-DD"), newest first, whether or not it's already been
// checked. Fresh releases often aren't on FilmiZip yet, or are there without
// a Bulgarian subtitle, the first time the scraper looks — once
// players_checked is true, FindMoviesWithoutSubtitles never hands them out
// again, so this is the scraper's only way back to them. Which of these
// already have a subtitle lives in a separate database the scraper owns, so
// filtering those out is left to it. release_date is always written as
// TMDB's "YYYY-MM-DD" (see generate.go), so plain text comparison orders it
// correctly.
func (r *Repository) FindRecentMoviesForSubtitleRecheck(ctx context.Context, since, until string) ([]models.SubtitleCandidate, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT m.tmdb_id, m.title, m.release_date, f.original_title, f.original_language
		FROM movies m
		LEFT JOIN title_facts f ON f.kind = 'movie' AND f.tmdb_id = m.tmdb_id
		WHERE m.tmdb_id IS NOT NULL
		  AND m.release_date >= $1 AND m.release_date <= $2
		  AND length(m.release_date) >= 4
		ORDER BY m.release_date DESC
		LIMIT 500`, since, until)
	if err != nil {
		return nil, err
	}
	return scanSubtitleCandidates(rows)
}

// FindMoviesForSubtitleBackfill backs GET /get-movies-for-subtitle-backfill:
// one page of every movie with a tmdb_id, checked or not, keyset-paginated
// by tmdb_id (text order) — pass the last page's final TmdbID as after, ""
// for the first page. One row per tmdb_id even if the catalog has duplicates.
// With a provider, movies that provider has already looked up
// (subtitle_checked_by, see MarkSubtitleChecked) are left out; "" means no
// filter. Like the recheck list, filtering out the ones that already have a
// subtitle is left to the scraper, which owns that database.
// checkedBy (may be empty) keeps only movies every one of those providers
// has already checked.
func (r *Repository) FindMoviesForSubtitleBackfill(ctx context.Context, after string, limit int, provider string, checkedBy []string) ([]models.SubtitleCandidate, error) {
	if checkedBy == nil {
		checkedBy = []string{}
	}
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (m.tmdb_id)
		       m.tmdb_id, m.title, m.release_date, f.original_title, f.original_language
		FROM movies m
		LEFT JOIN title_facts f ON f.kind = 'movie' AND f.tmdb_id = m.tmdb_id
		WHERE m.tmdb_id IS NOT NULL AND m.tmdb_id > $1
		  AND ($3 = '' OR NOT ($3 = ANY(m.subtitle_checked_by)))
		  AND m.subtitle_checked_by @> $4::text[]
		ORDER BY m.tmdb_id, m.created_at
		LIMIT $2`, after, limit, provider, checkedBy)
	if err != nil {
		return nil, err
	}
	return scanSubtitleCandidates(rows)
}

// MarkSubtitleChecked backs POST /mark-subtitle-checked: records that a
// subtitle provider has looked the movie up (found a subtitle or not), so
// the backfill doesn't hand it to that provider again. Idempotent. The bool
// reports whether any row has that tmdb_id.
func (r *Repository) MarkSubtitleChecked(ctx context.Context, tmdbID, provider string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE movies
		SET subtitle_checked_by = CASE
			WHEN $2 = ANY(subtitle_checked_by) THEN subtitle_checked_by
			ELSE array_append(subtitle_checked_by, $2)
		END
		WHERE tmdb_id = $1`, tmdbID, provider)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// SetBgAudioMovies backs POST /set-bg-audio-movies: has_bg_audio becomes
// true for exactly these tmdb_ids and false for every other movie — the list
// is the whole of ZenoPlay's "БГ Аудио" category, as crawled by
// lumo-movies-subtitles-svc. Only rows whose flag changes are written. The
// count is how many movies have Bulgarian audio afterwards.
func (r *Repository) SetBgAudioMovies(ctx context.Context, tmdbIDs []string) (int64, error) {
	if _, err := r.pool.Exec(ctx, `
		UPDATE movies
		SET has_bg_audio = COALESCE(tmdb_id = ANY($1::text[]), false)
		WHERE has_bg_audio IS DISTINCT FROM COALESCE(tmdb_id = ANY($1::text[]), false)`, tmdbIDs); err != nil {
		return 0, err
	}
	var count int64
	err := r.pool.QueryRow(ctx, "SELECT count(*) FROM movies WHERE has_bg_audio").Scan(&count)
	return count, err
}

// UpdateSubtitlesByTmdbID backs POST /add-subtitles: looks the movie up by
// tmdb_id and saves the players-checked flag onto it in one statement. The
// bool return reports whether a row actually matched, so the handler can
// tell "saved" from "no such tmdbId" apart.
func (r *Repository) UpdateSubtitlesByTmdbID(ctx context.Context, tmdbID string, playersChecked bool) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		"UPDATE movies SET players_checked = $2 WHERE tmdb_id = $1",
		tmdbID, playersChecked)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// UpdateTmdbID mirrors MovieService.davai()'s single-column save.
func (r *Repository) UpdateTmdbID(ctx context.Context, id uuid.UUID, tmdbID string) error {
	_, err := r.pool.Exec(ctx, "UPDATE movies SET tmdb_id = $2 WHERE id = $1", id, tmdbID)
	return err
}

// UpdateTrailerURL mirrors MovieService.saveToDB (the addTrailers temp job).
func (r *Repository) UpdateTrailerURL(ctx context.Context, id uuid.UUID, trailerURL string) error {
	_, err := r.pool.Exec(ctx, "UPDATE movies SET trailer_url = $2 WHERE id = $1", id, trailerURL)
	return err
}

// GetAllMovies mirrors the temp-code MovieRepository.getAllMovies /
// getAllMoviesWithVideoURLs, used only by the addTrailers/davai debug routes.
func (r *Repository) GetAllMoviesBasic(ctx context.Context) ([]struct {
	ID       uuid.UUID
	VideoURL string
}, error) {
	rows, err := r.pool.Query(ctx, "SELECT id, video_url FROM movies")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []struct {
		ID       uuid.UUID
		VideoURL string
	}
	for rows.Next() {
		var row struct {
			ID       uuid.UUID
			VideoURL string
		}
		if err := rows.Scan(&row.ID, &row.VideoURL); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

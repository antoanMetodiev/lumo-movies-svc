// Package trending mirrors feather.repositories.TrendingMoviesRepository +
// feather.services.TrendingMoviesService + feather.controllers.TrendingMoviesController.
package trending

import (
	"context"
	"errors"
	"lumo-movies-svc/internal/enrich"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"lumo-movies-svc/internal/blocklist"
	"lumo-movies-svc/internal/models"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

const trendingColumns = `id, version, title, poster_img_url, special_text, trailer_url,
	search_tag, genres, description, release_date, tmdb_rating, background_img_url, created_at,
	movie_id, trailer_video_url, logo_url`

func scanTrending(row pgx.CollectableRow) (models.TrendingMovie, error) {
	var t models.TrendingMovie
	err := row.Scan(
		&t.ID, &t.Version, &t.Title, &t.PosterImgURL, &t.SpecialText, &t.TrailerURL,
		&t.SearchTag, &t.Genres, &t.Description, &t.ReleaseDate, &t.TmdbRating, &t.BackgroundImgURL, &t.CreatedAt,
		&t.MovieID, &t.TrailerVideoURL, &t.LogoURL,
	)
	return t, err
}

// Get10TrendingMovies mirrors TrendingMoviesRepository.get10TrendingMovies.
func (r *Repository) Get10TrendingMovies(ctx context.Context) ([]models.TrendingMovie, error) {
	rows, err := r.pool.Query(ctx, "SELECT "+trendingColumns+" FROM trending_movies ORDER BY created_at DESC LIMIT 10")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list, err := pgx.CollectRows(rows, scanTrending)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []models.TrendingMovie{}
	}
	return list, nil
}

func (r *Repository) FindByMovieID(ctx context.Context, movieID string) (*models.TrendingMovie, error) {
	row, err := r.pool.Query(ctx, "SELECT "+trendingColumns+" FROM trending_movies WHERE movie_id = $1", movieID)
	if err != nil {
		return nil, err
	}
	defer row.Close()

	t, err := pgx.CollectExactlyOneRow(row, scanTrending)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

func (r *Repository) Save(ctx context.Context, t *models.TrendingMovie) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	// A movie taken down on a copyright request stays out of the trending rows too.
	if blocked, err := blocklist.IsBlocked(ctx, r.pool, t.MovieID); err != nil || blocked {
		return err
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO trending_movies (id, version, title, poster_img_url, special_text, trailer_url,
			search_tag, genres, description, release_date, tmdb_rating, background_img_url, created_at,
			movie_id, trailer_video_url, logo_url)
		VALUES ($1,0,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		t.ID, t.Title, t.PosterImgURL, t.SpecialText, t.TrailerURL,
		t.SearchTag, t.Genres, t.Description, t.ReleaseDate, t.TmdbRating, t.BackgroundImgURL, t.CreatedAt,
		t.MovieID, t.TrailerVideoURL, t.LogoURL)
	if err != nil {
		return err
	}
	// Translations, artwork and facts for the new title — in the background
	// (internal/enrich); the sync in tools/translations-backfill catches misses.
	enrich.Title(r.pool, "movie", t.MovieID)
	return nil
}

// DeleteAll mirrors JpaRepository.deleteAll() as called by removeTrendingMovies.
func (r *Repository) DeleteAll(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, "DELETE FROM trending_movies")
	return err
}

package trending

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"lumo-movies-svc/internal/models"
)

func trendStrp(s string) *string { return &s }

func newTestTrendingMovie(movieID, title string) *models.TrendingMovie {
	return &models.TrendingMovie{
		Title:           title,
		PosterImgURL:    "https://image.tmdb.org/p.jpg",
		SearchTag:       title,
		Genres:          "Action, Sci-Fi",
		CreatedAt:       time.Now().UTC(),
		MovieID:         movieID,
		TrailerVideoURL: "https://www.youtube.com/watch?v=abc123",
		TrailerURL:      trendStrp("https://www.youtube.com/watch?v=abc123"),
	}
}

// --- Save / FindByMovieID ---

func TestSave_ThenFindByMovieID(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	tm := newTestTrendingMovie("27205", "Inception")
	if err := repo.Save(ctx, tm); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if tm.ID == uuid.Nil {
		t.Fatal("Save() did not assign an id")
	}

	got, err := repo.FindByMovieID(ctx, "27205")
	if err != nil {
		t.Fatalf("FindByMovieID() error = %v", err)
	}
	if got == nil {
		t.Fatal("FindByMovieID() = nil, want the saved trending movie")
	}
	if got.Title != "Inception" {
		t.Errorf("Title = %q, want %q", got.Title, "Inception")
	}
}

func TestFindByMovieID_NotFound_ReturnsNilNotError(t *testing.T) {
	repo := newTestRepo(t)

	got, err := repo.FindByMovieID(context.Background(), "nonexistent")
	if err != nil {
		t.Fatalf("FindByMovieID() error = %v, want nil error", err)
	}
	if got != nil {
		t.Errorf("FindByMovieID() = %+v, want nil", got)
	}
}

// --- Get10TrendingMovies ---

func TestGet10TrendingMovies_OrderedNewestFirstLimitedToTen(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	for i := 0; i < 12; i++ {
		tm := newTestTrendingMovie(string(rune('a'+i)), "Movie")
		tm.CreatedAt = time.Now().UTC().Add(time.Duration(i) * time.Second)
		if err := repo.Save(ctx, tm); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
	}

	got, err := repo.Get10TrendingMovies(ctx)
	if err != nil {
		t.Fatalf("Get10TrendingMovies() error = %v", err)
	}
	if len(got) != 10 {
		t.Fatalf("Get10TrendingMovies() len = %d, want 10", len(got))
	}
	// The last-inserted (highest created_at) movie should come first.
	if got[0].MovieID != string(rune('a'+11)) {
		t.Errorf("Get10TrendingMovies()[0].MovieID = %q, want the newest entry", got[0].MovieID)
	}
}

func TestGet10TrendingMovies_Empty_ReturnsEmptyNotNil(t *testing.T) {
	repo := newTestRepo(t)

	got, err := repo.Get10TrendingMovies(context.Background())
	if err != nil {
		t.Fatalf("Get10TrendingMovies() error = %v", err)
	}
	if got == nil {
		t.Error("Get10TrendingMovies() = nil, want an empty (non-nil) slice")
	}
	if len(got) != 0 {
		t.Errorf("Get10TrendingMovies() len = %d, want 0", len(got))
	}
}

// --- DeleteAll ---

func TestDeleteAll(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.Save(ctx, newTestTrendingMovie("1", "A")); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if err := repo.Save(ctx, newTestTrendingMovie("2", "B")); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	if err := repo.DeleteAll(ctx); err != nil {
		t.Fatalf("DeleteAll() error = %v", err)
	}

	got, err := repo.Get10TrendingMovies(ctx)
	if err != nil {
		t.Fatalf("Get10TrendingMovies() error = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Get10TrendingMovies() after DeleteAll = %+v, want empty", got)
	}
}

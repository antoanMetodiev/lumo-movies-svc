package movies

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"lumo-movies-svc/internal/blocklist"
	"lumo-movies-svc/internal/models"
)

// The admin's DMCA takedown (takedown.go) against a real Postgres (dbtest).

func insertTakedownMovie(t *testing.T, repo *Repository, title, tmdbID string) *models.Movie {
	t.Helper()
	m := newTestMovie(title, "https://vidsrc.icu/embed/movie/"+tmdbID)
	m.TmdbID = &tmdbID
	if err := repo.InsertMovie(context.Background(), m, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	return m
}

func countRows(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestTakedown_RemoveDeletesTheMovieWithEverythingHangingOffIt(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTakedownMovie(t, repo, "Removed Movie", "4242")
	keep := insertTakedownMovie(t, repo, "Other Movie", "4343")

	c := newTestComment("nice")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}
	if err := repo.InsertReaction(ctx, &models.CommentReaction{
		CommentID: c.ID, UserID: "u2", Username: "u2", FullName: "U Two",
		ReactionType: models.ReactionLike, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		t.Fatalf("InsertReaction() error = %v", err)
	}
	if _, err := testPool.Exec(ctx,
		`INSERT INTO movies_images (id, version, image_type, image_url, movie_id) VALUES ($1, 0, 'POSTER', 'x.jpg', $2)`,
		uuid.New(), m.ID); err != nil {
		t.Fatalf("insert image: %v", err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO trending_movies (id, version, title, poster_img_url, search_tag, genres, created_at, movie_id, trailer_video_url)
		VALUES ($1, 0, 'Removed Movie', 'p.jpg', 'x', 'Action,', now(), '4242', '')`, uuid.New()); err != nil {
		t.Fatalf("insert trending: %v", err)
	}

	title, removed, err := NewTakedown(testPool).Remove(ctx, "4242", "DMCA notice from Studio X")
	if err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if title != "Removed Movie" || removed != 1 {
		t.Fatalf("Remove() = (%q, %d), want (\"Removed Movie\", 1)", title, removed)
	}

	for sql, want := range map[string]int{
		`SELECT count(*) FROM movies WHERE tmdb_id = '4242'`:         0,
		`SELECT count(*) FROM movies_comments`:                       0,
		`SELECT count(*) FROM movie_comment_reactions`:               0,
		`SELECT count(*) FROM movies_images`:                         0,
		`SELECT count(*) FROM trending_movies`:                       0,
		`SELECT count(*) FROM blocked_titles WHERE tmdb_id = '4242'`: 1,
		`SELECT count(*) FROM movies WHERE tmdb_id = '4343'`:         1,
	} {
		if got := countRows(t, sql); got != want {
			t.Errorf("%s = %d, want %d", sql, got, want)
		}
	}
	if found, _ := repo.FindByID(ctx, keep.ID); found == nil {
		t.Error("the other movie must stay")
	}

	list, err := NewTakedown(testPool).List(ctx)
	if err != nil || len(list) != 1 || list[0].Title != "Removed Movie" || list[0].Reason != "DMCA notice from Studio X" {
		t.Fatalf("List() = %+v, %v", list, err)
	}
}

func TestTakedown_BlockedTitleCanNotBeAddedAgain(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	insertTakedownMovie(t, repo, "Removed Movie", "5000")
	if _, _, err := NewTakedown(testPool).Remove(ctx, "5000", ""); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}

	id := "5000"
	again := newTestMovie("Removed Movie", "https://vidsrc.icu/embed/movie/5000")
	again.TmdbID = &id
	if err := repo.InsertMovie(ctx, again, nil); !errors.Is(err, blocklist.ErrBlocked) {
		t.Fatalf("InsertMovie() of a blocked title = %v, want ErrBlocked", err)
	}
	if got := countRows(t, `SELECT count(*) FROM movies WHERE tmdb_id = '5000'`); got != 0 {
		t.Fatalf("blocked movie was inserted (%d rows)", got)
	}

	// Restoring lifts the block: it can be added (ordered) again.
	restored, err := NewTakedown(testPool).Restore(ctx, "5000")
	if err != nil || !restored {
		t.Fatalf("Restore() = %v, %v", restored, err)
	}
	if err := repo.InsertMovie(ctx, again, nil); err != nil {
		t.Fatalf("InsertMovie() after Restore() error = %v", err)
	}
	if restored, _ := NewTakedown(testPool).Restore(ctx, "5000"); restored {
		t.Error("Restore() of a title that isn't blocked should report false")
	}
}

func TestTakedown_RemovingATitleNotInTheCatalogStillBlocksIt(t *testing.T) {
	newTestRepo(t)
	title, removed, err := NewTakedown(testPool).Remove(context.Background(), "777", "")
	if err != nil || title != "" || removed != 0 {
		t.Fatalf("Remove() = (%q, %d, %v)", title, removed, err)
	}
	blocked, err := blocklist.IsBlocked(context.Background(), testPool, "777")
	if err != nil || !blocked {
		t.Fatalf("IsBlocked() = %v, %v", blocked, err)
	}
}

func TestTakedown_MovieWithoutTmdbIDIsNeverBlocked(t *testing.T) {
	repo := newTestRepo(t)
	if _, _, err := NewTakedown(testPool).Remove(context.Background(), "1", ""); err != nil {
		t.Fatal(err)
	}
	// No tmdb_id at all (old rows): nothing to match against, insert goes through.
	if err := repo.InsertMovie(context.Background(), newTestMovie("Old", "https://vidsrc.icu/embed/movie/x"), nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
}

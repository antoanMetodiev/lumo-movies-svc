package movies

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"lumo-movies-svc/internal/actors"
	"lumo-movies-svc/internal/models"
)

func testStrp(s string) *string { return &s }

func newTestMovie(title, videoURL string) *models.Movie {
	return &models.Movie{
		Title:        title,
		PosterImgURL: "https://image.tmdb.org/p.jpg",
		SearchTag:    title,
		Genres:       "Action,Sci-Fi,",
		ReleaseDate:  testStrp("2010-07-16"),
		TmdbRating:   testStrp("8.8"),
		CreatedAt:    time.Now().UTC(),
		VideoURL:     videoURL,
	}
}

// --- InsertMovie / FindByVideoURL / FindByID ---

func TestInsertMovie_ThenFindByVideoURL(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	m := newTestMovie("Inception", "https://vidsrc.icu/embed/movie/27205")
	if err := repo.InsertMovie(ctx, m, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	if m.ID == uuid.Nil {
		t.Fatal("InsertMovie() did not assign an id")
	}

	got, err := repo.FindByVideoURL(ctx, "https://vidsrc.icu/embed/movie/27205")
	if err != nil {
		t.Fatalf("FindByVideoURL() error = %v", err)
	}
	if got == nil {
		t.Fatal("FindByVideoURL() = nil, want the inserted movie")
	}
	if got.Title != "Inception" {
		t.Errorf("Title = %q, want %q", got.Title, "Inception")
	}
	if len(got.TrailerURLs) != 0 {
		t.Errorf("TrailerURLs = %v, want empty (none were set)", got.TrailerURLs)
	}
}

func TestFindByVideoURL_NotFound_ReturnsNilNotError(t *testing.T) {
	repo := newTestRepo(t)

	got, err := repo.FindByVideoURL(context.Background(), "https://vidsrc.icu/embed/movie/nonexistent")
	if err != nil {
		t.Fatalf("FindByVideoURL() error = %v, want nil error", err)
	}
	if got != nil {
		t.Errorf("FindByVideoURL() = %+v, want nil", got)
	}
}

// FindByVideoURLSuffix must still find the row when the stored video_url
// doesn't exactly equal "https://vidsrc.icu/embed/movie/{id}" (e.g. a
// different scheme or mirror domain) — this is the case GetMovieDetails
// silently 500'd on before the exact-match FindByVideoURL was replaced with
// this trailing-id lookup.
func TestFindByVideoURLSuffix_MatchesOnTrailingID(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	m := newTestMovie("The Social Network", "https://vidsrc2.ru/embed/movie/37799")
	if err := repo.InsertMovie(ctx, m, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	got, err := repo.FindByVideoURLSuffix(ctx, "37799")
	if err != nil {
		t.Fatalf("FindByVideoURLSuffix() error = %v", err)
	}
	if got == nil {
		t.Fatal("FindByVideoURLSuffix() = nil, want the inserted movie despite the differing domain")
	}
	if got.Title != "The Social Network" {
		t.Errorf("Title = %q, want %q", got.Title, "The Social Network")
	}
}

func TestFindByVideoURLSuffix_DoesNotMatchOnPartialID(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	m := newTestMovie("Inception", "https://vidsrc.icu/embed/movie/27205")
	if err := repo.InsertMovie(ctx, m, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	got, err := repo.FindByVideoURLSuffix(ctx, "7205")
	if err != nil {
		t.Fatalf("FindByVideoURLSuffix() error = %v, want nil error", err)
	}
	if got != nil {
		t.Errorf("FindByVideoURLSuffix(%q) = %+v, want nil (must not match a numeric substring)", "7205", got)
	}
}

func TestFindByVideoURLSuffix_NotFound_ReturnsNilNotError(t *testing.T) {
	repo := newTestRepo(t)

	got, err := repo.FindByVideoURLSuffix(context.Background(), "nonexistent")
	if err != nil {
		t.Fatalf("FindByVideoURLSuffix() error = %v, want nil error", err)
	}
	if got != nil {
		t.Errorf("FindByVideoURLSuffix() = %+v, want nil", got)
	}
}

func TestInsertMovie_WithTrailerURLsAndImages(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	m := newTestMovie("Interstellar", "https://vidsrc.icu/embed/movie/157336")
	m.TrailerURLs = []string{"https://youtube.com/watch?v=a", "https://youtube.com/watch?v=b"}
	m.ImagesList = []models.MovieImage{
		{ImageType: models.ImageTypePoster, ImageURL: "/poster1.jpg"},
		{ImageType: models.ImageTypeBackdrop, ImageURL: "/backdrop1.jpg"},
	}

	if err := repo.InsertMovie(ctx, m, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	got, err := repo.FindByID(ctx, m.ID)
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if len(got.TrailerURLs) != 2 || got.TrailerURLs[0] != "https://youtube.com/watch?v=a" {
		t.Errorf("TrailerURLs = %v, want the two saved URLs round-tripped", got.TrailerURLs)
	}

	images, err := repo.LoadImagesList(ctx, m.ID)
	if err != nil {
		t.Fatalf("LoadImagesList() error = %v", err)
	}
	if len(images) != 2 {
		t.Fatalf("LoadImagesList() len = %d, want 2", len(images))
	}
}

func TestInsertMovie_LinksCastActors(t *testing.T) {
	repo := newTestRepo(t)
	actorRepo := actors.NewRepository(testPool)
	ctx := context.Background()

	a := &models.Actor{NameInRealLife: "Leonardo DiCaprio", ImdbID: testStrp("nm0000138")}
	if err := actorRepo.Save(ctx, a); err != nil {
		t.Fatalf("actor Save() error = %v", err)
	}

	m := newTestMovie("Inception", "https://vidsrc.icu/embed/movie/27205")
	if err := repo.InsertMovie(ctx, m, []uuid.UUID{a.ID}); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	cast, err := repo.LoadCastList(ctx, m.ID)
	if err != nil {
		t.Fatalf("LoadCastList() error = %v", err)
	}
	if len(cast) != 1 || cast[0].NameInRealLife != "Leonardo DiCaprio" {
		t.Errorf("LoadCastList() = %+v, want [Leonardo DiCaprio]", cast)
	}
}

// --- GetThirtyMoviesRawData / Count ---

func TestGetThirtyMoviesRawData_OrderedNewestFirst(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	old := newTestMovie("Old Movie", "https://vidsrc.icu/embed/movie/1")
	old.CreatedAt = time.Now().UTC().Add(-time.Hour)
	newer := newTestMovie("New Movie", "https://vidsrc.icu/embed/movie/2")
	newer.CreatedAt = time.Now().UTC()

	if err := repo.InsertMovie(ctx, old, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	if err := repo.InsertMovie(ctx, newer, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	got, err := repo.GetThirtyMoviesRawData(ctx, 30, 0)
	if err != nil {
		t.Fatalf("GetThirtyMoviesRawData() error = %v", err)
	}
	if len(got) != 2 || got[0].Title != "New Movie" {
		t.Errorf("GetThirtyMoviesRawData() = %+v, want [New Movie, Old Movie]", got)
	}
}

func TestGetThirtyMoviesRawData_RespectsSizeAndOffset(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		m := newTestMovie("Movie", "https://vidsrc.icu/embed/movie/"+uuid.NewString())
		if err := repo.InsertMovie(ctx, m, nil); err != nil {
			t.Fatalf("InsertMovie() error = %v", err)
		}
	}

	got, err := repo.GetThirtyMoviesRawData(ctx, 2, 0)
	if err != nil {
		t.Fatalf("GetThirtyMoviesRawData() error = %v", err)
	}
	if len(got) != 2 {
		t.Errorf("GetThirtyMoviesRawData(size=2) len = %d, want 2", len(got))
	}

	rest, err := repo.GetThirtyMoviesRawData(ctx, 30, 2)
	if err != nil {
		t.Fatalf("GetThirtyMoviesRawData() error = %v", err)
	}
	if len(rest) != 3 {
		t.Errorf("GetThirtyMoviesRawData(offset=2) len = %d, want 3", len(rest))
	}
}

func TestCount(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	count, err := repo.Count(ctx)
	if err != nil {
		t.Fatalf("Count() error = %v", err)
	}
	if count != 0 {
		t.Fatalf("Count() = %d on an empty table, want 0", count)
	}

	if err := repo.InsertMovie(ctx, newTestMovie("A", "https://vidsrc.icu/embed/movie/1"), nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	count, err = repo.Count(ctx)
	if err != nil {
		t.Fatalf("Count() error = %v", err)
	}
	if count != 1 {
		t.Errorf("Count() = %d, want 1", count)
	}
}

// --- FindByTitleOrSearchTag / FindMoviesCountByTitle ---

func TestFindByTitleOrSearchTag_CaseInsensitiveSubstring(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.InsertMovie(ctx, newTestMovie("The Dark Knight", "https://vidsrc.icu/embed/movie/1"), nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	if err := repo.InsertMovie(ctx, newTestMovie("Interstellar", "https://vidsrc.icu/embed/movie/2"), nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	got, err := repo.FindByTitleOrSearchTag(ctx, "dark")
	if err != nil {
		t.Fatalf("FindByTitleOrSearchTag() error = %v", err)
	}
	if len(got) != 1 || got[0].Title != "The Dark Knight" {
		t.Errorf("FindByTitleOrSearchTag(\"dark\") = %+v, want [The Dark Knight]", got)
	}

	count, err := repo.FindMoviesCountByTitle(ctx, "dark")
	if err != nil {
		t.Fatalf("FindMoviesCountByTitle() error = %v", err)
	}
	if count != 1 {
		t.Errorf("FindMoviesCountByTitle(\"dark\") = %d, want 1", count)
	}
}

// --- FindByGenreNextTwentyMovies / FindMoviesCountByGenre ---

func TestFindByGenreNextTwentyMovies_CaseInsensitiveSubstring(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	scifi := newTestMovie("Dune", "https://vidsrc.icu/embed/movie/1")
	scifi.Genres = "Sci-Fi,Adventure,"
	comedy := newTestMovie("Superbad", "https://vidsrc.icu/embed/movie/2")
	comedy.Genres = "Comedy,"

	if err := repo.InsertMovie(ctx, scifi, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	if err := repo.InsertMovie(ctx, comedy, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	got, err := repo.FindByGenreNextTwentyMovies(ctx, "sci-fi", 20, 0)
	if err != nil {
		t.Fatalf("FindByGenreNextTwentyMovies() error = %v", err)
	}
	if len(got) != 1 || got[0].Title != "Dune" {
		t.Errorf("FindByGenreNextTwentyMovies(\"sci-fi\") = %+v, want [Dune]", got)
	}

	count, err := repo.FindMoviesCountByGenre(ctx, "sci-fi")
	if err != nil {
		t.Fatalf("FindMoviesCountByGenre() error = %v", err)
	}
	if count != 1 {
		t.Errorf("FindMoviesCountByGenre(\"sci-fi\") = %d, want 1", count)
	}
}

// --- DiscoverMovies / DiscoverMoviesCount ---

func TestDiscoverMovies_FiltersByGenreYearAndActor(t *testing.T) {
	repo := newTestRepo(t)
	actorRepo := actors.NewRepository(testPool)
	ctx := context.Background()

	nolan := &models.Actor{NameInRealLife: "Christopher Nolan Actor", ImdbID: testStrp("nm1")}
	if err := actorRepo.Save(ctx, nolan); err != nil {
		t.Fatalf("actor Save() error = %v", err)
	}

	match := newTestMovie("Inception", "https://vidsrc.icu/embed/movie/1")
	match.Genres = "Sci-Fi,"
	match.ReleaseDate = testStrp("2010-07-16")
	if err := repo.InsertMovie(ctx, match, []uuid.UUID{nolan.ID}); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	wrongGenre := newTestMovie("Superbad", "https://vidsrc.icu/embed/movie/2")
	wrongGenre.Genres = "Comedy,"
	wrongGenre.ReleaseDate = testStrp("2010-01-01")
	if err := repo.InsertMovie(ctx, wrongGenre, []uuid.UUID{nolan.ID}); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	wrongYear := newTestMovie("Dune", "https://vidsrc.icu/embed/movie/3")
	wrongYear.Genres = "Sci-Fi,"
	wrongYear.ReleaseDate = testStrp("2021-10-22")
	if err := repo.InsertMovie(ctx, wrongYear, []uuid.UUID{nolan.ID}); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	genre := "sci-fi"
	year := "2010"
	actorName := "Christopher"
	got, err := repo.DiscoverMovies(ctx, &genre, &year, &actorName, nil, false, 20, 0)
	if err != nil {
		t.Fatalf("DiscoverMovies() error = %v", err)
	}
	if len(got) != 1 || got[0].Title != "Inception" {
		t.Errorf("DiscoverMovies(genre=sci-fi, year=2010, actor=Christopher) = %+v, want [Inception]", got)
	}

	count, err := repo.DiscoverMoviesCount(ctx, &genre, &year, &actorName, false)
	if err != nil {
		t.Fatalf("DiscoverMoviesCount() error = %v", err)
	}
	if count != 1 {
		t.Errorf("DiscoverMoviesCount() = %d, want 1", count)
	}
}

func TestDiscoverMovies_NilFiltersMatchEverything(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.InsertMovie(ctx, newTestMovie("A", "https://vidsrc.icu/embed/movie/1"), nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	if err := repo.InsertMovie(ctx, newTestMovie("B", "https://vidsrc.icu/embed/movie/2"), nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	got, err := repo.DiscoverMovies(ctx, nil, nil, nil, nil, false, 20, 0)
	if err != nil {
		t.Fatalf("DiscoverMovies() error = %v", err)
	}
	if len(got) != 2 {
		t.Errorf("DiscoverMovies(all nil filters) len = %d, want 2", len(got))
	}
}

func TestDiscoverMovies_SortTopRated(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	low := newTestMovie("Low Rated", "https://vidsrc.icu/embed/movie/1")
	low.TmdbRating = testStrp("5.0")
	high := newTestMovie("High Rated", "https://vidsrc.icu/embed/movie/2")
	high.TmdbRating = testStrp("9.0")

	if err := repo.InsertMovie(ctx, low, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	if err := repo.InsertMovie(ctx, high, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	sort := "top_rated"
	got, err := repo.DiscoverMovies(ctx, nil, nil, nil, &sort, false, 20, 0)
	if err != nil {
		t.Fatalf("DiscoverMovies() error = %v", err)
	}
	if len(got) != 2 || got[0].Title != "High Rated" {
		t.Errorf("DiscoverMovies(sort=top_rated) = %+v, want [High Rated, Low Rated]", got)
	}
}

func TestDiscoverMovies_SortOldest(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	old := newTestMovie("Old", "https://vidsrc.icu/embed/movie/1")
	old.ReleaseDate = testStrp("1990-01-01")
	newer := newTestMovie("New", "https://vidsrc.icu/embed/movie/2")
	newer.ReleaseDate = testStrp("2020-01-01")

	if err := repo.InsertMovie(ctx, old, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	if err := repo.InsertMovie(ctx, newer, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	sort := "oldest"
	got, err := repo.DiscoverMovies(ctx, nil, nil, nil, &sort, false, 20, 0)
	if err != nil {
		t.Fatalf("DiscoverMovies() error = %v", err)
	}
	if len(got) != 2 || got[0].Title != "Old" {
		t.Errorf("DiscoverMovies(sort=oldest) = %+v, want [Old, New]", got)
	}
}

// --- SearchMoviesMatchingResults ---

func TestSearchMoviesMatchingResults_PaginatesViaLimitOffset(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	for i := 0; i < 7; i++ {
		m := newTestMovie("Matchable Movie", "https://vidsrc.icu/embed/movie/"+uuid.NewString())
		if err := repo.InsertMovie(ctx, m, nil); err != nil {
			t.Fatalf("InsertMovie() error = %v", err)
		}
	}

	firstPage, err := repo.SearchMoviesMatchingResults(ctx, "Matchable", 5, 0)
	if err != nil {
		t.Fatalf("SearchMoviesMatchingResults() error = %v", err)
	}
	if len(firstPage) != 5 {
		t.Errorf("SearchMoviesMatchingResults(limit=5, offset=0) len = %d, want 5", len(firstPage))
	}

	secondPage, err := repo.SearchMoviesMatchingResults(ctx, "Matchable", 5, 5)
	if err != nil {
		t.Fatalf("SearchMoviesMatchingResults() error = %v", err)
	}
	if len(secondPage) != 2 {
		t.Errorf("SearchMoviesMatchingResults(limit=5, offset=5) len = %d, want 2 (7 total - 5 already paged)", len(secondPage))
	}
}

// --- FindActorLatestMovies ---

func TestFindActorLatestMovies(t *testing.T) {
	repo := newTestRepo(t)
	actorRepo := actors.NewRepository(testPool)
	ctx := context.Background()

	a := &models.Actor{NameInRealLife: "Tom Hardy", ImdbID: testStrp("nm0362766")}
	if err := actorRepo.Save(ctx, a); err != nil {
		t.Fatalf("actor Save() error = %v", err)
	}

	m := newTestMovie("Dunkirk", "https://vidsrc.icu/embed/movie/374720")
	if err := repo.InsertMovie(ctx, m, []uuid.UUID{a.ID}); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	got, err := repo.FindActorLatestMovies(ctx, "nm0362766")
	if err != nil {
		t.Fatalf("FindActorLatestMovies() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("FindActorLatestMovies() len = %d, want 1", len(got))
	}
	if got[0].Title != "Dunkirk" || got[0].Type != "MOVIE" {
		t.Errorf("FindActorLatestMovies()[0] = %+v, want Title=Dunkirk, Type=MOVIE", got[0])
	}
}

func TestFindActorLatestMovies_NoMatch_ReturnsEmptyNotNil(t *testing.T) {
	repo := newTestRepo(t)

	got, err := repo.FindActorLatestMovies(context.Background(), "nm9999999")
	if err != nil {
		t.Fatalf("FindActorLatestMovies() error = %v", err)
	}
	if got == nil {
		t.Error("FindActorLatestMovies() = nil, want an empty (non-nil) slice for JSON [] wire compatibility")
	}
	if len(got) != 0 {
		t.Errorf("FindActorLatestMovies() len = %d, want 0", len(got))
	}
}

// --- UpdateTmdbID / UpdateTrailerURL ---

func TestUpdateTmdbID(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	m := newTestMovie("A", "https://vidsrc.icu/embed/movie/1")
	if err := repo.InsertMovie(ctx, m, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	if err := repo.UpdateTmdbID(ctx, m.ID, "12345"); err != nil {
		t.Fatalf("UpdateTmdbID() error = %v", err)
	}

	got, err := repo.FindByID(ctx, m.ID)
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if got.TmdbID == nil || *got.TmdbID != "12345" {
		t.Errorf("TmdbID = %v, want \"12345\"", got.TmdbID)
	}
}

func TestUpdateTrailerURL(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	m := newTestMovie("A", "https://vidsrc.icu/embed/movie/1")
	if err := repo.InsertMovie(ctx, m, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	if err := repo.UpdateTrailerURL(ctx, m.ID, "https://youtube.com/watch?v=xyz"); err != nil {
		t.Fatalf("UpdateTrailerURL() error = %v", err)
	}

	got, err := repo.FindByID(ctx, m.ID)
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if got.TrailerURL == nil || *got.TrailerURL != "https://youtube.com/watch?v=xyz" {
		t.Errorf("TrailerURL = %v, want \"https://youtube.com/watch?v=xyz\"", got.TrailerURL)
	}
}

// --- GetAllMoviesBasic ---

func TestGetAllMoviesBasic(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.InsertMovie(ctx, newTestMovie("A", "https://vidsrc.icu/embed/movie/1"), nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	if err := repo.InsertMovie(ctx, newTestMovie("B", "https://vidsrc.icu/embed/movie/2"), nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}

	got, err := repo.GetAllMoviesBasic(ctx)
	if err != nil {
		t.Fatalf("GetAllMoviesBasic() error = %v", err)
	}
	if len(got) != 2 {
		t.Errorf("GetAllMoviesBasic() len = %d, want 2", len(got))
	}
}

// --- FindRecentMoviesForSubtitleRecheck ---

func TestFindRecentMoviesForSubtitleRecheck_OnlyInWindowWithTmdbID_NewestFirst(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	insert := func(title, tmdbID, releaseDate string, checked bool) {
		t.Helper()
		m := newTestMovie(title, "https://vidsrc.icu/embed/movie/"+title)
		m.ReleaseDate = testStrp(releaseDate)
		if tmdbID != "" {
			m.TmdbID = testStrp(tmdbID)
		}
		m.PlayersChecked = checked
		if err := repo.InsertMovie(ctx, m, nil); err != nil {
			t.Fatalf("InsertMovie(%q) error = %v", title, err)
		}
	}
	insert("old", "1", "2026-01-31", true)       // before the window
	insert("older-in", "2", "2026-02-01", true)  // window start, inclusive
	insert("newer-in", "3", "2026-07-15", false) // inside, not yet checked
	insert("today", "4", "2026-08-01", true)     // window end, inclusive
	insert("future", "5", "2026-08-02", false)   // not released yet
	insert("no-tmdb", "", "2026-05-01", true)    // can't round-trip without tmdb_id

	got, err := repo.FindRecentMoviesForSubtitleRecheck(ctx, "2026-02-01", "2026-08-01")
	if err != nil {
		t.Fatalf("FindRecentMoviesForSubtitleRecheck() error = %v", err)
	}

	var ids []string
	for _, c := range got {
		ids = append(ids, c.TmdbID)
		if c.Year != "2026" {
			t.Errorf("tmdbId %s Year = %q, want %q", c.TmdbID, c.Year, "2026")
		}
	}
	want := []string{"4", "3", "2"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Errorf("tmdbIds = %v, want %v", ids, want)
	}
}

// --- FindMoviesForSubtitleBackfill ---

func TestFindMoviesForSubtitleBackfill_PagesByTmdbIDWithFacts(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	insert := func(title, tmdbID string, checked bool) {
		t.Helper()
		m := newTestMovie(title, "https://vidsrc.icu/embed/movie/"+title)
		m.ReleaseDate = testStrp("2001-05-04")
		if tmdbID != "" {
			m.TmdbID = testStrp(tmdbID)
		}
		m.PlayersChecked = checked
		if err := repo.InsertMovie(ctx, m, nil); err != nil {
			t.Fatalf("InsertMovie(%q) error = %v", title, err)
		}
	}
	insert("a", "10", true)
	insert("b", "20", false)
	insert("b-dup", "20", true) // duplicate tmdb_id: one row only
	insert("c", "30", true)
	insert("no-tmdb", "", true)

	if _, err := repo.pool.Exec(ctx, `
		INSERT INTO title_facts (kind, tmdb_id, original_title, original_language)
		VALUES ('movie', '20', 'Amores perros', 'es'), ('tv', '30', 'Not this one', 'ja')`); err != nil {
		t.Fatalf("insert title_facts: %v", err)
	}

	page1, err := repo.FindMoviesForSubtitleBackfill(ctx, "", 2, "", nil)
	if err != nil {
		t.Fatalf("FindMoviesForSubtitleBackfill() error = %v", err)
	}
	if len(page1) != 2 || page1[0].TmdbID != "10" || page1[1].TmdbID != "20" {
		t.Fatalf("page1 = %+v, want tmdbIds 10, 20", page1)
	}
	if page1[0].OriginalTitle != nil || page1[0].Year != "2001" {
		t.Errorf("page1[0] = %+v, want no original title, year 2001", page1[0])
	}
	if got := page1[1]; got.OriginalTitle == nil || *got.OriginalTitle != "Amores perros" ||
		got.OriginalLanguage == nil || *got.OriginalLanguage != "es" {
		t.Errorf("page1[1] = %+v, want original title/language from title_facts", got)
	}

	page2, err := repo.FindMoviesForSubtitleBackfill(ctx, page1[1].TmdbID, 2, "", nil)
	if err != nil {
		t.Fatalf("FindMoviesForSubtitleBackfill() error = %v", err)
	}
	if len(page2) != 1 || page2[0].TmdbID != "30" || page2[0].OriginalTitle != nil {
		t.Fatalf("page2 = %+v, want only tmdbId 30 without movie facts", page2)
	}
}

// --- MarkSubtitleChecked ---

func TestMarkSubtitleChecked_FiltersBackfillPerProvider(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	for _, id := range []string{"10", "20"} {
		m := newTestMovie("m"+id, "https://vidsrc.icu/embed/movie/"+id)
		m.ReleaseDate = testStrp("2001-05-04")
		m.TmdbID = testStrp(id)
		if err := repo.InsertMovie(ctx, m, nil); err != nil {
			t.Fatalf("InsertMovie(%s) error = %v", id, err)
		}
	}

	for i := 0; i < 2; i++ { // twice: must stay a single entry
		if found, err := repo.MarkSubtitleChecked(ctx, "10", "ZenoPlay"); err != nil || !found {
			t.Fatalf("MarkSubtitleChecked() = %v, %v; want true, nil", found, err)
		}
	}
	if found, err := repo.MarkSubtitleChecked(ctx, "999", "ZenoPlay"); err != nil || found {
		t.Fatalf("MarkSubtitleChecked(unknown) = %v, %v; want false, nil", found, err)
	}

	var checkedBy []string
	if err := repo.pool.QueryRow(ctx, "SELECT subtitle_checked_by FROM movies WHERE tmdb_id = '10'").Scan(&checkedBy); err != nil {
		t.Fatalf("read subtitle_checked_by: %v", err)
	}
	if strings.Join(checkedBy, ",") != "ZenoPlay" {
		t.Errorf("subtitle_checked_by = %v, want [ZenoPlay]", checkedBy)
	}

	ids := func(provider string) string {
		t.Helper()
		got, err := repo.FindMoviesForSubtitleBackfill(ctx, "", 10, provider, nil)
		if err != nil {
			t.Fatalf("FindMoviesForSubtitleBackfill(%q) error = %v", provider, err)
		}
		var out []string
		for _, c := range got {
			out = append(out, c.TmdbID)
		}
		return strings.Join(out, ",")
	}
	if got := ids("ZenoPlay"); got != "20" {
		t.Errorf("ZenoPlay backfill = %q, want %q", got, "20")
	}
	if got := ids("FilmiZip"); got != "10,20" {
		t.Errorf("FilmiZip backfill = %q, want %q", got, "10,20")
	}
	if got := ids(""); got != "10,20" {
		t.Errorf("unfiltered backfill = %q, want %q", got, "10,20")
	}
}

// --- SetBgAudioMovies + the ?audio=bg filter ---

func TestSetBgAudioMovies_FlagsExactlyTheListAndFiltersDiscover(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	dubbed := newTestMovie("The Housemaid", "https://vidsrc.icu/embed/movie/1368166")
	dubbed.TmdbID = testStrp("1368166")
	wasDubbed := newTestMovie("Brain on Fire", "https://vidsrc.icu/embed/movie/340027")
	wasDubbed.TmdbID = testStrp("340027")
	noTmdb := newTestMovie("No TMDB", "https://vidsrc.icu/embed/movie/x")
	for _, m := range []*models.Movie{dubbed, wasDubbed, noTmdb} {
		if err := repo.InsertMovie(ctx, m, nil); err != nil {
			t.Fatalf("InsertMovie() error = %v", err)
		}
	}

	if _, err := repo.SetBgAudioMovies(ctx, []string{"340027", "999"}); err != nil {
		t.Fatalf("SetBgAudioMovies() error = %v", err)
	}
	// The next crawl: 340027 left the category, 1368166 joined it.
	count, err := repo.SetBgAudioMovies(ctx, []string{"1368166", "999"})
	if err != nil {
		t.Fatalf("SetBgAudioMovies() error = %v", err)
	}
	if count != 1 {
		t.Errorf("SetBgAudioMovies() count = %d, want 1", count)
	}

	got, err := repo.DiscoverMovies(ctx, nil, nil, nil, nil, true, 20, 0)
	if err != nil {
		t.Fatalf("DiscoverMovies(bgAudio) error = %v", err)
	}
	if len(got) != 1 || got[0].Title != "The Housemaid" {
		t.Errorf("DiscoverMovies(bgAudio) = %+v, want [The Housemaid]", got)
	}

	total, err := repo.DiscoverMoviesCount(ctx, nil, nil, nil, true)
	if err != nil {
		t.Fatalf("DiscoverMoviesCount(bgAudio) error = %v", err)
	}
	if total != 1 {
		t.Errorf("DiscoverMoviesCount(bgAudio) = %d, want 1", total)
	}

	all, err := repo.DiscoverMoviesCount(ctx, nil, nil, nil, false)
	if err != nil {
		t.Fatalf("DiscoverMoviesCount() error = %v", err)
	}
	if all != 3 {
		t.Errorf("DiscoverMoviesCount() = %d, want 3", all)
	}
}

// --- CountActorWorks ---

func TestCountActorWorks(t *testing.T) {
	repo := newTestRepo(t)
	actorRepo := actors.NewRepository(testPool)
	ctx := context.Background()

	save := func(name string, imdbID *string) uuid.UUID {
		t.Helper()
		a := &models.Actor{NameInRealLife: name, ImdbID: imdbID}
		if err := actorRepo.Save(ctx, a); err != nil {
			t.Fatalf("actor Save(%s) error = %v", name, err)
		}
		return a.ID
	}
	hardy := save("Tom Hardy", testStrp("nm7770001"))
	hardyDup := save("Tom Hardy", testStrp("nm7770001")) // leftover duplicate row, same IMDb id
	murphy := save("Cillian Murphy", testStrp("nm7770002"))
	noImdb := save("Extra", nil)
	empty := save("Extra 2", testStrp(""))

	insert := func(title, url string, cast ...uuid.UUID) {
		t.Helper()
		if err := repo.InsertMovie(ctx, newTestMovie(title, url), cast); err != nil {
			t.Fatalf("InsertMovie(%s) error = %v", title, err)
		}
	}
	insert("CAW Dunkirk", "https://vidsrc.icu/embed/movie/7770001", hardy, murphy, noImdb)
	insert("CAW Inception", "https://vidsrc.icu/embed/movie/7770002", hardy, murphy, empty)
	insert("CAW Legend", "https://vidsrc.icu/embed/movie/7770003", hardyDup)

	got, err := repo.CountActorWorks(ctx)
	if err != nil {
		t.Fatalf("CountActorWorks() error = %v", err)
	}
	byID := map[string]int{}
	for _, c := range got {
		if c.ImdbID == "" {
			t.Errorf("CountActorWorks() returned an empty imdbId: %+v", c)
		}
		byID[c.ImdbID] = c.Works
	}
	if byID["nm7770001"] != 3 {
		t.Errorf("Tom Hardy works = %d, want 3 (duplicate actor rows merged by imdb_id)", byID["nm7770001"])
	}
	if byID["nm7770002"] != 2 {
		t.Errorf("Cillian Murphy works = %d, want 2", byID["nm7770002"])
	}
}

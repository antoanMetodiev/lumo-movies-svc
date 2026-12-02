package trending

import (
	"context"
	"strings"
	"time"

	"lumo-movies-svc/internal/models"
	"lumo-movies-svc/internal/movies"
	"lumo-movies-svc/internal/tmdb"
)

type Service struct {
	tmdb     *tmdb.Client
	repo     *Repository
	movies   *movies.Repository
	generate *movies.GenerateService
}

func NewService(tmdbClient *tmdb.Client, repo *Repository, moviesRepo *movies.Repository, generate *movies.GenerateService) *Service {
	return &Service{tmdb: tmdbClient, repo: repo, movies: moviesRepo, generate: generate}
}

func (s *Service) GetTrendingMovies(ctx context.Context) ([]models.TrendingMovie, error) {
	return s.repo.Get10TrendingMovies(ctx)
}

func (s *Service) RemoveTrendingMovies(ctx context.Context) error {
	return s.repo.DeleteAll(ctx)
}

// GenerateTrendingMovies mirrors TrendingMoviesService.generateTrendingMovies
// — deliberately not one DB transaction (same reasoning as the Java
// version's own comment: this makes 10+ sequential TMDB calls that can take
// well over a minute, and each write commits on its own).
func (s *Service) GenerateTrendingMovies(ctx context.Context) error {
	if err := s.RemoveTrendingMovies(ctx); err != nil {
		return err
	}

	listURL := s.tmdb.URL("/3/trending/movie/day", "")
	body, status, err := s.tmdb.Get(listURL)
	if err != nil {
		return err
	}
	if status != 200 || body == nil {
		return nil
	}

	results := tmdb.Arr(body, "results")
	count := 0

	for _, elem := range results {
		if count >= 10 {
			break
		}

		movieJSON := tmdb.AsObj(elem)
		if movieJSON == nil {
			continue
		}

		movieID := tmdb.Str(movieJSON, "id")
		title := tmdb.Str(movieJSON, "title")
		description := tmdb.Str(movieJSON, "overview")
		releaseDate := tmdb.Str(movieJSON, "release_date")
		backgroundIMG := tmdb.Str(movieJSON, "backdrop_path")
		posterIMG := tmdb.Str(movieJSON, "poster_path")
		movieRating := tmdb.Str(movieJSON, "vote_average")

		if strings.TrimSpace(posterIMG) == "" {
			continue
		}
		if strings.TrimSpace(releaseDate) == "" {
			continue
		}
		parsed, err := time.Parse("2006-01-02", releaseDate)
		if err != nil {
			continue
		}
		if parsed.After(time.Now()) {
			continue
		}
		if parsed.Year() < 1990 {
			continue
		}
		if movieRating == "0.0" {
			continue
		}

		trailerURL := s.getTrailerURL(movieID)
		if strings.TrimSpace(trailerURL) == "" {
			continue
		}

		genres, tagline := s.getGenresAndTagline(movieID)
		logoURL := s.getLogo(movieID)

		tm := &models.TrendingMovie{
			MovieID:          movieID,
			Title:            title,
			ReleaseDate:      &releaseDate,
			BackgroundImgURL: &backgroundIMG,
			PosterImgURL:     posterIMG,
			TmdbRating:       &movieRating,
			TrailerVideoURL:  trailerURL,
			TrailerURL:       &trailerURL,
			CreatedAt:        time.Now().UTC(),
			SearchTag:        title,
			Genres:           genres,
		}
		if description != "" {
			tm.Description = &description
		}
		if tagline != "" {
			tm.SpecialText = &tagline
		}
		if logoURL != "" {
			tm.LogoURL = &logoURL
		}

		if err := s.saveTrendingMovie(ctx, tm); err != nil {
			return err
		}

		count++
	}

	return nil
}

// saveTrendingMovie mirrors TrendingMoviesService.saveTrendingMovie.
func (s *Service) saveTrendingMovie(ctx context.Context, tm *models.TrendingMovie) error {
	existing, err := s.repo.FindByMovieID(ctx, tm.MovieID)
	if err != nil {
		return err
	}
	if existing != nil {
		return nil
	}

	videoURL := "https://vidsrc.icu/embed/movie/" + tm.MovieID

	catalogMovie, err := s.movies.FindByVideoURL(ctx, videoURL)
	if err != nil {
		return err
	}
	if catalogMovie == nil {
		s.generate.SearchForMovieByID(ctx, tm.MovieID)
	}

	catalogMovie, err = s.movies.FindByVideoURL(ctx, videoURL)
	if err != nil {
		return err
	}
	if catalogMovie != nil {
		return s.repo.Save(ctx, tm)
	}
	return nil
}

func (s *Service) getGenresAndTagline(movieID string) (genres, tagline string) {
	body, status, err := s.tmdb.Get(s.tmdb.URL("/3/movie/"+movieID, "&language=en-US"))
	if err != nil || status != 200 || body == nil {
		return "", ""
	}

	tagline = tmdb.Str(body, "tagline")

	var parts []string
	for _, g := range tmdb.Arr(body, "genres") {
		obj := tmdb.AsObj(g)
		parts = append(parts, tmdb.Str(obj, "name"))
	}
	genres = strings.Join(parts, ", ")
	return genres, tagline
}

func (s *Service) getLogo(movieID string) string {
	body, status, err := s.tmdb.Get(s.tmdb.URL("/3/movie/"+movieID+"/images", ""))
	if err != nil || status != 200 || body == nil {
		return ""
	}

	for _, elem := range tmdb.Arr(body, "logos") {
		logo := tmdb.AsObj(elem)
		iso := tmdb.Str(logo, "iso_639_1")
		filePath := tmdb.Str(logo, "file_path")
		if strings.EqualFold(iso, "en") && filePath != "" {
			return "https://image.tmdb.org/t/p/original" + filePath
		}
	}
	return ""
}

func (s *Service) getTrailerURL(movieID string) string {
	body, status, err := s.tmdb.Get(s.tmdb.URL("/3/movie/"+movieID+"/videos", "&language=en-US"))
	if err != nil || status != 200 || body == nil {
		return ""
	}

	for _, elem := range tmdb.Arr(body, "results") {
		video := tmdb.AsObj(elem)
		if strings.EqualFold(tmdb.Str(video, "type"), "Trailer") && strings.EqualFold(tmdb.Str(video, "site"), "YouTube") {
			return "https://www.youtube.com/watch?v=" + tmdb.Str(video, "key")
		}
	}
	return ""
}

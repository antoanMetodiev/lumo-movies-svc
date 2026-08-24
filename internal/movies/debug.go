package movies

import "context"

// AddTrailers mirrors MovieController/MovieService's "Temp Code" GET
// /add-trailers: for every movie, look up its TMDB id from the video_url and
// backfill trailer_url from TMDB's /videos endpoint. Kept for parity even
// though the Java source itself flags this as leftover debug code.
func (g *GenerateService) AddTrailers(ctx context.Context) error {
	all, err := g.repo.GetAllMoviesBasic(ctx)
	if err != nil {
		return err
	}

	for _, m := range all {
		tmdbID := extractTMDBMovieIDFromVideoURL(m.VideoURL)
		if tmdbID == "" {
			continue
		}
		trailer := g.getTrailerFromAPI(tmdbID)
		if trailer == "" {
			continue
		}
		if err := g.repo.UpdateTrailerURL(ctx, m.ID, trailer); err != nil {
			return err
		}
	}
	return nil
}

// Davai mirrors MovieService.davai() — backfills tmdb_id from each movie's
// video_url for every row (also Temp Code in the original).
func (g *GenerateService) Davai(ctx context.Context) error {
	all, err := g.repo.GetAllMoviesBasic(ctx)
	if err != nil {
		return err
	}

	for _, m := range all {
		tmdbID := extractTMDBMovieIDFromVideoURL(m.VideoURL)
		if tmdbID == "" {
			continue
		}
		if err := g.repo.UpdateTmdbID(ctx, m.ID, tmdbID); err != nil {
			return err
		}
	}
	return nil
}

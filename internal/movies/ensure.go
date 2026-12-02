package movies

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"lumo-movies-svc/internal/tmdb"
)

// POST /ensure-movie — "make sure this movie is in the catalog".
//
// The БГ аудио scrapers (lumo-movies-subtitles-svc: filmi2k, zamunda.do.am)
// find dubbed movies we don't have yet. Instead of skipping them, they ask
// here: the movie is found on TMDB — by TMDB id, by IMDb id, or by title +
// year — and added through the same pipeline as a search (SearchForMovieByID,
// with its rules: a poster, released, 1990 or later, rated). The answer says
// which TMDB id it is and whether it's in the catalog now, so the scraper
// can attach the Bulgarian audio to it.
//
//	{"tmdbId": "", "imdbId": "tt4998632", "title": "Ambulance", "year": "2022"}
//	→ {"tmdbId": "763285", "inCatalog": true, "added": true}
//
// 404 when TMDB has no confident match.

type ensureMovieRequest struct {
	TmdbID string `json:"tmdbId"`
	ImdbID string `json:"imdbId"`
	Title  string `json:"title"`
	Year   string `json:"year"`
}

type ensureMovieResponse struct {
	TmdbID    string `json:"tmdbId"`
	InCatalog bool   `json:"inCatalog"`
	Added     bool   `json:"added"`
}

var imdbIDRe = regexp.MustCompile(`^tt\d{5,10}$`)

func (h *Handlers) ensureMovie(w http.ResponseWriter, r *http.Request) {
	var req ensureMovieRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	req.TmdbID = strings.TrimSpace(req.TmdbID)
	req.ImdbID = strings.TrimSpace(req.ImdbID)
	req.Title = strings.TrimSpace(req.Title)
	req.Year = strings.TrimSpace(req.Year)
	if req.TmdbID == "" && !imdbIDRe.MatchString(req.ImdbID) && req.Title == "" {
		http.Error(w, "tmdbId, imdbId or title is required", http.StatusBadRequest)
		return
	}

	// Adding a movie is ~a dozen TMDB calls; don't let the caller's timeout
	// cut an insert in half.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 90*time.Second)
	defer cancel()

	tmdbID := req.TmdbID
	if tmdbID == "" && req.ImdbID != "" {
		tmdbID = h.gen.findTmdbIDByImdb(req.ImdbID)
	}
	if tmdbID == "" && req.Title != "" {
		tmdbID = h.gen.findTmdbIDByTitle(req.Title, req.Year)
	}
	if tmdbID == "" {
		http.Error(w, "no confident TMDB match", http.StatusNotFound)
		return
	}

	resp := ensureMovieResponse{TmdbID: tmdbID}
	existing, err := h.gen.repo.FindByTmdbID(ctx, tmdbID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if existing == nil {
		h.gen.SearchForMovieByID(ctx, tmdbID)
		if existing, err = h.gen.repo.FindByTmdbID(ctx, tmdbID); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		resp.Added = existing != nil
	}
	resp.InCatalog = existing != nil
	writeJSON(w, resp)
}

// findTmdbIDByImdb: TMDB's /find by IMDb id; "" when it isn't a movie there.
func (g *GenerateService) findTmdbIDByImdb(imdbID string) string {
	body, status, err := g.tmdb.Get(g.tmdb.URL("/3/find/"+url.PathEscape(imdbID), "&external_source=imdb_id"))
	if err != nil || status != http.StatusOK {
		return ""
	}
	for _, elem := range tmdb.Arr(body, "movie_results") {
		if id := tmdb.Str(tmdb.AsObj(elem), "id"); id != "" {
			return id
		}
	}
	return ""
}

// findTmdbIDByTitle searches TMDB and takes only an exact title (or original
// title) match released the same year (±1 — sites and TMDB disagree on
// festival vs. cinema release). Anything less certain is no match: a wrong
// movie with Bulgarian audio is worse than a missing one. A Bulgarian title
// (some sources only give that) is searched with language=bg-BG, so the
// results' "title" is TMDB's Bulgarian one.
func (g *GenerateService) findTmdbIDByTitle(title, year string) string {
	extra := "&query=" + url.QueryEscape(title)
	if cyrillicRe.MatchString(title) {
		extra += "&language=bg-BG"
	}
	body, status, err := g.tmdb.Get(g.tmdb.URL("/3/search/movie", extra))
	if err != nil || status != http.StatusOK {
		return ""
	}
	want := normalizeTitle(title)
	wantYear, _ := strconv.Atoi(year)
	for _, elem := range tmdb.Arr(body, "results") {
		movie := tmdb.AsObj(elem)
		if movie == nil {
			continue
		}
		if normalizeTitle(tmdb.Str(movie, "title")) != want && normalizeTitle(tmdb.Str(movie, "original_title")) != want {
			continue
		}
		if wantYear > 0 {
			released := tmdb.Str(movie, "release_date")
			gotYear := 0
			if len(released) >= 4 {
				gotYear, _ = strconv.Atoi(released[:4])
			}
			if gotYear == 0 || gotYear < wantYear-1 || gotYear > wantYear+1 {
				continue
			}
		}
		if id := tmdb.Str(movie, "id"); id != "" {
			return id
		}
	}
	return ""
}

var (
	nonAlnumRe = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	cyrillicRe = regexp.MustCompile(`\p{Cyrillic}`)
)

// normalizeTitle: lower case, letters and digits only, "&" read as "and".
func normalizeTitle(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "&", " and "))
	return strings.TrimSpace(nonAlnumRe.ReplaceAllString(s, " "))
}

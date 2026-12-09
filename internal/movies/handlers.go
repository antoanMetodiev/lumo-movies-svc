package movies

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"lumo-movies-svc/internal/authmw"
	"lumo-movies-svc/internal/errtrack"
	"lumo-movies-svc/internal/i18n"
	"lumo-movies-svc/internal/semantic"
)

// Handlers mirrors MovieController + MovieCommentsController — same paths,
// same params, same status codes.
type Handlers struct {
	svc *Service
	gen *GenerateService
	tr  *i18n.Translator
}

func NewHandlers(svc *Service, gen *GenerateService) *Handlers {
	return &Handlers{svc: svc, gen: gen}
}

// WithTranslator turns on ?lang=bg|el|es for the catalog's read endpoints.
func (h *Handlers) WithTranslator(tr *i18n.Translator) *Handlers {
	h.tr = tr
	return h
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("writeJSON: %v", err)
	}
}

func queryInt(r *http.Request, key string, def int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func optStr(r *http.Request, key string) *string {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil
	}
	return &v
}

// Register wires every route onto mux — mirrors the @GetMapping/@PostMapping/
// etc. annotations exactly, path for path.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /add-trailers", h.addTrailers)
	mux.HandleFunc("GET /davai", h.davai)

	mux.HandleFunc("POST /add-movies-by-actor/{imdb_id}", h.addMoviesByActor)
	mux.HandleFunc("GET /search-movies-matching-results/{searchTitle}", h.searchMoviesMatchingResults)
	mux.HandleFunc("GET /actor/latest-movies/{imdb_id}", h.actorLatestMovies)
	mux.HandleFunc("GET /get-searched-movies-count", h.getSearchedMoviesCount)
	mux.HandleFunc("GET /get-movies-by-title", h.getMoviesByTitle)
	mux.HandleFunc("GET /get-movies-count-by-genre", h.getMoviesCountByGenre)
	mux.HandleFunc("GET /get-next-twenty-movies-by-genre", h.getNextTwentyMoviesByGenre)
	mux.HandleFunc("GET /get-movie-details", h.getMovieDetails)
	mux.HandleFunc("GET /get-movie-titles", h.getMovieTitles)
	mux.HandleFunc("GET /get-movie-facts", h.getMovieFacts)
	mux.HandleFunc("GET /get-next-thirty-movies", h.getNextThirtyMovies)
	mux.HandleFunc("POST /search-movies", h.searchMovies)
	mux.HandleFunc("GET /get-all-movies-count", h.getAllMoviesCount)
	mux.HandleFunc("GET /discover-movies", h.discoverMovies)
	mux.HandleFunc("GET /discover-movies-count", h.discoverMoviesCount)
	mux.HandleFunc("GET /get-movie-years", h.getMovieYears)
	mux.HandleFunc("GET /suggest-movie-actors", h.suggestMovieActors)
	mux.HandleFunc("GET /get-actor", h.getActor)

	mux.HandleFunc("GET /get50moviesWithoutSubtitles", h.getMoviesWithoutSubtitles)
	mux.HandleFunc("POST /add-subtitles", h.addSubtitles)
	mux.HandleFunc("GET /get-recent-movies-for-subtitle-recheck", h.getRecentMoviesForSubtitleRecheck)
	mux.HandleFunc("GET /get-movies-for-subtitle-backfill", h.getMoviesForSubtitleBackfill)
	mux.HandleFunc("GET /get-newest-movies-for-subtitle-fallback", h.getNewestMoviesForSubtitleFallback)
	mux.HandleFunc("POST /mark-subtitle-checked", h.markSubtitleChecked)
	mux.HandleFunc("POST /set-bg-audio-movies", h.setBgAudioMovies)
	mux.HandleFunc("POST /ensure-movie", h.ensureMovie)

	mux.HandleFunc("DELETE /delete-movie-comment", h.deleteMovieComment)
	mux.HandleFunc("PUT /update-movie-comment", h.updateMovieComment)
	mux.HandleFunc("GET /get-next-10-movie-comments", h.getNext10Comments)
	mux.HandleFunc("POST /post-movie-comment", h.postComment)
	mux.HandleFunc("PUT /react-movie-comment", h.reactToComment)
	mux.HandleFunc("GET /get-movie-comments-reactions", h.getMovieCommentsReactions)
}

// --- Temp code endpoints ---

func (h *Handlers) addTrailers(w http.ResponseWriter, r *http.Request) {
	if err := h.gen.AddTrailers(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *Handlers) davai(w http.ResponseWriter, r *http.Request) {
	if err := h.gen.Davai(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// --- Catalog endpoints ---

func (h *Handlers) addMoviesByActor(w http.ResponseWriter, r *http.Request) {
	imdbID := r.PathValue("imdb_id")
	// Fire-and-forget, matching the Java controller's try/catch-and-log —
	// the caller gets a 200 as soon as the request is accepted. Must not use
	// r.Context() inside the goroutine: net/http cancels the request context
	// as soon as this handler returns, which happens almost immediately here
	// — every downstream DB write in AddMoviesByActor would then fail with
	// "context canceled" after the (real, multi-second) TMDB fetches finish.
	// WithoutCancel keeps any request-scoped values without inheriting that
	// cancellation (same bug/fix as lumo-movies-generator-by-actors's
	// addMoviesByActor and lumo-series-svc's searchSeries).
	ctx := context.WithoutCancel(r.Context())
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("addMoviesByActor(%q) panic: %v", imdbID, rec)
				errtrack.ReportPanic("addMoviesByActor", rec)
			}
		}()
		h.gen.AddMoviesByActor(ctx, imdbID)
	}()
}

func (h *Handlers) searchMoviesMatchingResults(w http.ResponseWriter, r *http.Request) {
	searchTitle := r.PathValue("searchTitle")
	limit := queryInt(r, "limit", 10)
	offset := queryInt(r, "offset", 0)
	results, err := h.svc.SearchMoviesMatchingResults(r.Context(), searchTitle, limit, offset)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.tr.WriteJSON(w, r, results)
}

func (h *Handlers) actorLatestMovies(w http.ResponseWriter, r *http.Request) {
	imdbID := r.PathValue("imdb_id")
	results, err := h.svc.GetActorLatestMovies(r.Context(), imdbID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.tr.WriteJSON(w, r, results)
}

func (h *Handlers) getSearchedMoviesCount(w http.ResponseWriter, r *http.Request) {
	count, err := h.svc.GetSearchedMoviesCount(r.Context(), r.URL.Query().Get("title"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, count)
}

func (h *Handlers) getMoviesByTitle(w http.ResponseWriter, r *http.Request) {
	results, err := h.svc.GetMoviesByTitle(r.Context(), r.URL.Query().Get("title"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.tr.WriteJSON(w, r, results)
}

func (h *Handlers) getMoviesCountByGenre(w http.ResponseWriter, r *http.Request) {
	count, err := h.svc.FindMoviesCountByGenre(r.Context(), r.URL.Query().Get("genres"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, count)
}

func (h *Handlers) getNextTwentyMoviesByGenre(w http.ResponseWriter, r *http.Request) {
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 20)
	genre := r.URL.Query().Get("receivedGenre")

	results, err := h.svc.GetNextTwentyMoviesByGenre(r.Context(), genre, page, size)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.tr.WriteJSON(w, r, results)
}

func (h *Handlers) getMovieDetails(w http.ResponseWriter, r *http.Request) {
	movieID := r.URL.Query().Get("movieId")
	movie, err := h.svc.GetConcreteMovieDetails(r.Context(), movieID)
	if err != nil {
		if err == ErrMovieNotFound {
			// 404, not 500: an unknown or removed id (or a broken URL, Sentry
			// BACKEND-6/7) is not a server error. Site and app read any non-2xx as "none".
			http.Error(w, "Movie not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.tr.WriteJSON(w, r, movie)
}

func (h *Handlers) getNextThirtyMovies(w http.ResponseWriter, r *http.Request) {
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 10)

	results, err := h.svc.GetEveryThirtyMovies(r.Context(), page, size)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.tr.WriteJSON(w, r, results)
}

func (h *Handlers) searchMovies(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	title := strings.TrimSpace(string(body))
	// unquote a JSON string body ("Inception" -> Inception), same effective
	// result as Spring's StringHttpMessageConverter reading a raw request body.
	if len(title) >= 2 && title[0] == '"' && title[len(title)-1] == '"' {
		var unquoted string
		if err := json.Unmarshal([]byte(title), &unquoted); err == nil {
			title = unquoted
		}
	}

	// See addMoviesByActor above for why the goroutine can't use r.Context().
	ctx := context.WithoutCancel(r.Context())
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("searchMovies(%q) panic: %v", title, rec)
				errtrack.ReportPanic("searchMovies", rec)
			}
		}()
		h.gen.SearchForMovies(ctx, title)
	}()
}

func (h *Handlers) getAllMoviesCount(w http.ResponseWriter, r *http.Request) {
	count, err := h.svc.GetAllMoviesCount(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, count)
}

func (h *Handlers) discoverMovies(w http.ResponseWriter, r *http.Request) {
	genre := optStr(r, "genre")
	// Search by description (internal/semantic): ?about=…
	about := semantic.CleanQuery(r.URL.Query().Get("about"))
	year := optStr(r, "year")
	actorName := optStr(r, "actorName")
	sort := optStr(r, "sort")
	page := queryInt(r, "page", 0)
	size := queryInt(r, "size", 30)

	results, err := h.svc.GetDiscoverMovies(r.Context(), genre, year, actorName, sort, bgAudioFilter(r), page, size, about)
	if errors.Is(err, semantic.ErrUnavailable) {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.tr.WriteJSON(w, r, results)
}

func (h *Handlers) getMovieYears(w http.ResponseWriter, r *http.Request) {
	years, err := h.svc.GetMovieYears(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if years == nil {
		years = []string{}
	}
	writeJSON(w, years)
}

func (h *Handlers) discoverMoviesCount(w http.ResponseWriter, r *http.Request) {
	genre := optStr(r, "genre")
	// Search by description (internal/semantic): ?about=…
	about := semantic.CleanQuery(r.URL.Query().Get("about"))
	year := optStr(r, "year")
	actorName := optStr(r, "actorName")

	count, err := h.svc.GetDiscoverMoviesCount(r.Context(), genre, year, actorName, bgAudioFilter(r), about)
	if errors.Is(err, semantic.ErrUnavailable) {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, count)
}

// bgAudioFilter reads ?audio=bg: only movies with a Bulgarian dub.
func bgAudioFilter(r *http.Request) bool {
	return r.URL.Query().Get("audio") == "bg"
}

func (h *Handlers) suggestMovieActors(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("query")
	results, err := h.gen.actorsRepo.SuggestActors(r.Context(), query, 8)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, results)
}

// --- Subtitle-checking pipeline endpoints ---

func (h *Handlers) getMoviesWithoutSubtitles(w http.ResponseWriter, r *http.Request) {
	results, err := h.svc.GetMoviesWithoutSubtitles(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, results)
}

// getRecentMoviesForSubtitleRecheck lets lumo-movies-subtitles-svc's
// periodic recheck revisit fresh releases it already checked once. ?months
// defaults to 6 and is clamped to 1..24.
func (h *Handlers) getRecentMoviesForSubtitleRecheck(w http.ResponseWriter, r *http.Request) {
	months := min(max(queryInt(r, "months", 6), 1), 24)
	results, err := h.svc.GetRecentMoviesForSubtitleRecheck(r.Context(), months, time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, results)
}

// getMoviesForSubtitleBackfill pages through the whole catalog for
// lumo-movies-subtitles-svc's backfill: ?after=<last tmdbId of the previous
// page> (empty for the first), ?limit defaults to 200, clamped to 1..1000,
// ?provider=<name> leaves out the movies that provider already checked,
// ?checkedBy=<a>,<b> keeps only movies all of those already checked. An
// empty array means the end.
func (h *Handlers) getMoviesForSubtitleBackfill(w http.ResponseWriter, r *http.Request) {
	limit := min(max(queryInt(r, "limit", 200), 1), 1000)
	provider := r.URL.Query().Get("provider")
	if provider != "" && !SubtitleProviders[provider] {
		http.Error(w, "unknown provider", http.StatusBadRequest)
		return
	}
	checkedBy, ok := checkedByParam(r)
	if !ok {
		http.Error(w, "unknown provider in checkedBy", http.StatusBadRequest)
		return
	}
	results, err := h.svc.GetMoviesForSubtitleBackfill(r.Context(), r.URL.Query().Get("after"), limit, provider, checkedBy)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, results)
}

// checkedByParam reads ?checkedBy=<provider>,<provider>: only titles every
// one of those providers has already checked are returned. Unknown names
// are rejected; empty means no filter.
func checkedByParam(r *http.Request) ([]string, bool) {
	out := []string{}
	for _, p := range strings.Split(r.URL.Query().Get("checkedBy"), ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !SubtitleProviders[p] {
			return nil, false
		}
		out = append(out, p)
	}
	return out, true
}

// getNewestMoviesForSubtitleFallback feeds cloud-movies-subtitles-generators,
// newest movies first: ?provider=<name> (its own name), ?checkedBy=<a>,<b>
// (only movies all of those already checked), ?recheckSince=YYYY-MM-DD
// (movies released since then come back even if provider checked them),
// ?beforeDate=&beforeId= (the last row of the previous page), ?limit
// defaults to 50, clamped to 1..500. An empty array means the end.
func (h *Handlers) getNewestMoviesForSubtitleFallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := min(max(queryInt(r, "limit", 50), 1), 500)
	provider := q.Get("provider")
	if provider != "" && !SubtitleProviders[provider] {
		http.Error(w, "unknown provider", http.StatusBadRequest)
		return
	}
	checkedBy, ok := checkedByParam(r)
	if !ok {
		http.Error(w, "unknown provider in checkedBy", http.StatusBadRequest)
		return
	}
	results, err := h.svc.GetNewestMoviesForSubtitleFallback(r.Context(), provider, checkedBy,
		q.Get("recheckSince"), q.Get("beforeDate"), q.Get("beforeId"), limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, results)
}

type markSubtitleCheckedRequest struct {
	TmdbID   string `json:"tmdbId"`
	Provider string `json:"provider"`
}

// markSubtitleChecked records that a subtitle provider looked the movie up
// — lumo-movies-subtitles-svc calls it after every lookup that got a real
// answer (found, not on the site, no Bulgarian subtitle), never after an
// error, so failed lookups get retried.
func (h *Handlers) markSubtitleChecked(w http.ResponseWriter, r *http.Request) {
	var req markSubtitleCheckedRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.TmdbID == "" || !SubtitleProviders[req.Provider] {
		http.Error(w, "tmdbId and a known provider are required", http.StatusBadRequest)
		return
	}

	if err := h.svc.MarkSubtitleChecked(r.Context(), req.TmdbID, req.Provider); err != nil {
		if err == ErrMovieNotFound {
			http.Error(w, "Movie not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type setBgAudioMoviesRequest struct {
	TmdbIDs []string `json:"tmdbIds"`
}

// setBgAudioMovies takes the TMDB ids of every movie in ZenoPlay's "БГ
// Аудио" category (lumo-movies-subtitles-svc crawls it) and makes them the
// movies flagged has_bg_audio. An empty list is refused: it would clear
// every flag, and a crawl that found nothing is a broken crawl.
func (h *Handlers) setBgAudioMovies(w http.ResponseWriter, r *http.Request) {
	var req setBgAudioMoviesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if len(req.TmdbIDs) == 0 {
		http.Error(w, "tmdbIds must not be empty", http.StatusBadRequest)
		return
	}

	count, err := h.svc.SetBgAudioMovies(r.Context(), req.TmdbIDs)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]int64{"bgAudioMovies": count})
}

type addSubtitlesRequest struct {
	TmdbID         string `json:"tmdbId"`
	PlayersChecked bool   `json:"playersChecked"`
}

func (h *Handlers) addSubtitles(w http.ResponseWriter, r *http.Request) {
	var req addSubtitlesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.TmdbID == "" {
		http.Error(w, "tmdbId is required", http.StatusBadRequest)
		return
	}

	if err := h.svc.AddSubtitles(r.Context(), req.TmdbID, req.PlayersChecked); err != nil {
		if err == ErrMovieNotFound {
			http.Error(w, "Movie not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

// --- Comments endpoints (protected: delete/update/post/react) ---

func (h *Handlers) deleteMovieComment(w http.ResponseWriter, r *http.Request) {
	commentID := r.URL.Query().Get("commentId")
	movieID := r.URL.Query().Get("movieId")
	requesterID := authmw.ClerkUserID(r)

	if err := h.svc.DeleteMovieComment(r.Context(), commentID, movieID, requesterID); err != nil {
		writeServiceError(w, err)
	}
}

func (h *Handlers) updateMovieComment(w http.ResponseWriter, r *http.Request) {
	commentID := r.URL.Query().Get("commentId")
	movieID := r.URL.Query().Get("movieId")
	commentText := r.URL.Query().Get("commentText")
	requesterID := authmw.ClerkUserID(r)

	if err := h.svc.UpdateMovieComment(r.Context(), commentID, movieID, commentText, requesterID); err != nil {
		writeServiceError(w, err)
	}
}

func (h *Handlers) getNext10Comments(w http.ResponseWriter, r *http.Request) {
	order := queryInt(r, "order", 1)
	movieIDStr := r.URL.Query().Get("currentCinemaRecordId")

	movieID, err := uuid.Parse(movieIDStr)
	if err != nil {
		http.Error(w, "invalid currentCinemaRecordId", http.StatusBadRequest) // a bad id is the caller's mistake, not a server error
		return
	}

	comments, err := h.svc.GetNext10Comments(r.Context(), order, movieID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, comments)
}

func (h *Handlers) postComment(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	authorID := authmw.ClerkUserID(r)

	err := h.svc.PostComment(r.Context(),
		q.Get("authorUsername"), q.Get("authorFullName"), q.Get("authorImgURL"),
		q.Get("commentText"), q.Get("createdAt"), authorID, q.Get("movieId"))
	if err != nil {
		writeServiceError(w, err)
	}
}

func (h *Handlers) reactToComment(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	requesterID := authmw.ClerkUserID(r)

	err := h.svc.ReactToComment(r.Context(),
		q.Get("commentId"), q.Get("reactionType"), requesterID,
		q.Get("authorUsername"), q.Get("authorFullName"), q.Get("authorImgURL"))
	if err != nil {
		writeServiceError(w, err)
	}
}

func (h *Handlers) getMovieCommentsReactions(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("commentIds")
	var ids []uuid.UUID
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := uuid.Parse(part)
		if err != nil {
			http.Error(w, "invalid commentIds", http.StatusBadRequest) // a bad id is the caller's mistake, not a server error
			return
		}
		ids = append(ids, id)
	}

	result, err := h.svc.GetReactionsForComments(r.Context(), ids)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, result)
}

// writeServiceError mirrors the two @ResponseStatus exceptions
// (CommentNotFoundException -> 404, CommentNotOwnedException -> 403) —
// anything else falls through to Spring's default: 500.
func writeServiceError(w http.ResponseWriter, err error) {
	switch err {
	case ErrCommentNotFound, ErrMovieNotFound:
		http.Error(w, err.Error(), http.StatusNotFound)
	case ErrCommentNotOwned:
		http.Error(w, err.Error(), http.StatusForbidden)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// getActor serves one actor by IMDb id — translated on ?lang — so the actor
// page can show the visitor's current language (and open without a castList).
func (h *Handlers) getActor(w http.ResponseWriter, r *http.Request) {
	actor, err := h.gen.actorsRepo.FindByIMDBID(r.Context(), r.URL.Query().Get("imdbId"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if actor == nil {
		http.NotFound(w, r)
		return
	}
	h.tr.WriteJSON(w, r, actor)
}

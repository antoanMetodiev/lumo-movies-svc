package trending

import (
	"log"
	"net/http"

	"lumo-movies-svc/internal/i18n"
)

type Handlers struct {
	svc *Service
	tr  *i18n.Translator
}

func NewHandlers(svc *Service) *Handlers {
	return &Handlers{svc: svc}
}

// WithTranslator turns on ?lang=bg|el|es for GET /get-trending-movies.
func (h *Handlers) WithTranslator(tr *i18n.Translator) *Handlers {
	h.tr = tr
	return h
}

func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("DELETE /remove-trending-movies", h.removeTrendingMovies)
	mux.HandleFunc("GET /get-trending-movies", h.getTrendingMovies)
	mux.HandleFunc("POST /find-new-trending-movies", h.findNewTrendingMovies)
}

func (h *Handlers) removeTrendingMovies(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.RemoveTrendingMovies(r.Context()); err != nil {
		log.Printf("removeTrendingMovies: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handlers) getTrendingMovies(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.GetTrendingMovies(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	h.tr.WriteJSON(w, r, list)
}

func (h *Handlers) findNewTrendingMovies(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.GenerateTrendingMovies(r.Context()); err != nil {
		log.Printf("generateTrendingMovies: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

package trending

import (
	"encoding/json"
	"log"
	"net/http"
)

type Handlers struct {
	svc *Service
}

func NewHandlers(svc *Service) *Handlers {
	return &Handlers{svc: svc}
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
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(list)
}

func (h *Handlers) findNewTrendingMovies(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.GenerateTrendingMovies(r.Context()); err != nil {
		log.Printf("generateTrendingMovies: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

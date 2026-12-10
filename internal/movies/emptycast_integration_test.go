package movies

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"lumo-movies-svc/internal/actors"
	"lumo-movies-svc/internal/tmdb"
)

// Flow (823219) has no cast on TMDB and must still get into the catalog; the
// same movie with a failing credits call must not (it would be saved without
// the cast it really has).
func TestSearchForMovieByID_NoCast(t *testing.T) {
	for _, tc := range []struct {
		name          string
		creditsStatus int
		wantSaved     bool
	}{
		{"TMDB lists nobody", http.StatusOK, true},
		{"credits call fails", http.StatusInternalServerError, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newTestRepo(t)
			mux := http.NewServeMux()
			mux.HandleFunc("/3/movie/823219", func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"id": 823219, "title": "Flow", "overview": "A cat.", "release_date": "2024-08-29",
					"poster_path": "/p.jpg", "backdrop_path": "/b.jpg", "vote_average": 8.3, "genres": [{"name": "Animation"}]}`))
			})
			mux.HandleFunc("/3/movie/823219/credits", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.creditsStatus)
				w.Write([]byte(`{"cast": []}`))
			})
			mux.HandleFunc("/3/movie/823219/videos", func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"results": []}`))
			})
			mux.HandleFunc("/3/movie/823219/images", func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"backdrops": [{"file_path": "/1"}, {"file_path": "/2"}], "posters": [{"file_path": "/3"}, {"file_path": "/4"}]}`))
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			g := NewGenerateService(tmdb.New(srv.URL, "k"), repo, actors.NewRepository(testPool))
			g.SearchForMovieByID(context.Background(), "823219")

			got, err := repo.FindByTmdbID(context.Background(), "823219")
			if err != nil {
				t.Fatal(err)
			}
			if (got != nil) != tc.wantSaved {
				t.Errorf("saved = %v, want %v", got != nil, tc.wantSaved)
			}
		})
	}
}

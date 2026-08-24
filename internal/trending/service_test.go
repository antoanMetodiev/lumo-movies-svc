package trending

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"lumo-movies-svc/internal/tmdb"
)

// newTestService builds a Service pointed at a test TMDB server, with no
// repo/movies/generate — safe for any method that doesn't touch the
// database (getGenresAndTagline, getLogo, getTrailerURL).
func newTestService(baseURL string) *Service {
	return &Service{tmdb: tmdb.New(baseURL, "test-api-key")}
}

// --- getGenresAndTagline ---

func TestGetGenresAndTagline_JoinsWithCommaSpace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tagline": "Mind is the scene of the crime.", "genres": [
			{"name": "Action"}, {"name": "Sci-Fi"}, {"name": "Thriller"}
		]}`))
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	genres, tagline := s.getGenresAndTagline("27205")
	if genres != "Action, Sci-Fi, Thriller" {
		t.Errorf("genres = %q, want %q (comma-space join, no trailing separator)", genres, "Action, Sci-Fi, Thriller")
	}
	if tagline != "Mind is the scene of the crime." {
		t.Errorf("tagline = %q, want %q", tagline, "Mind is the scene of the crime.")
	}
}

func TestGetGenresAndTagline_NoGenres_EmptyString(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tagline": "", "genres": []}`))
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	genres, tagline := s.getGenresAndTagline("1")
	if genres != "" {
		t.Errorf("genres = %q, want empty string when there are no genres", genres)
	}
	if tagline != "" {
		t.Errorf("tagline = %q, want empty string", tagline)
	}
}

func TestGetGenresAndTagline_NonOKStatus_ReturnsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	genres, tagline := s.getGenresAndTagline("1")
	if genres != "" || tagline != "" {
		t.Errorf("getGenresAndTagline() = (%q, %q), want (\"\", \"\") on a non-200 response", genres, tagline)
	}
}

func TestGetGenresAndTagline_NetworkError_ReturnsEmpty(t *testing.T) {
	s := newTestService("http://127.0.0.1:1")
	genres, tagline := s.getGenresAndTagline("1")
	if genres != "" || tagline != "" {
		t.Errorf("getGenresAndTagline() = (%q, %q), want (\"\", \"\") on a network error", genres, tagline)
	}
}

// --- getLogo ---

func TestGetLogo_FindsEnglishLogo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"logos": [
			{"iso_639_1": "fr", "file_path": "/fr.png"},
			{"iso_639_1": "en", "file_path": "/en.png"},
			{"iso_639_1": "de", "file_path": "/de.png"}
		]}`))
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	got := s.getLogo("550")
	want := "https://image.tmdb.org/t/p/original/en.png"
	if got != want {
		t.Errorf("getLogo() = %q, want %q", got, want)
	}
}

// TestGetLogo_IsoCodeCaseInsensitive documents strings.EqualFold matching —
// "EN" should be treated the same as "en".
func TestGetLogo_IsoCodeCaseInsensitive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"logos": [{"iso_639_1": "EN", "file_path": "/en.png"}]}`))
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	got := s.getLogo("550")
	want := "https://image.tmdb.org/t/p/original/en.png"
	if got != want {
		t.Errorf("getLogo() = %q, want %q (case-insensitive iso code match)", got, want)
	}
}

func TestGetLogo_NoEnglishLogo_ReturnsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"logos": [{"iso_639_1": "fr", "file_path": "/fr.png"}]}`))
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	if got := s.getLogo("550"); got != "" {
		t.Errorf("getLogo() = %q, want empty string when no English logo exists", got)
	}
}

func TestGetLogo_EnglishLogoWithEmptyFilePath_Skipped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"logos": [{"iso_639_1": "en", "file_path": ""}]}`))
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	if got := s.getLogo("550"); got != "" {
		t.Errorf("getLogo() = %q, want empty string when the matching logo has no file_path", got)
	}
}

func TestGetLogo_NonOKStatus_ReturnsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	if got := s.getLogo("550"); got != "" {
		t.Errorf("getLogo() = %q, want empty string on a non-200 response", got)
	}
}

// --- getTrailerURL ---

func TestGetTrailerURL_FindsYouTubeTrailer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results": [
			{"type": "Teaser", "site": "YouTube", "key": "teaser123"},
			{"type": "Trailer", "site": "Vimeo", "key": "vimeo456"},
			{"type": "Trailer", "site": "YouTube", "key": "abc123"}
		]}`))
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	got := s.getTrailerURL("550")
	want := "https://www.youtube.com/watch?v=abc123"
	if got != want {
		t.Errorf("getTrailerURL() = %q, want %q (skipping non-YouTube/non-Trailer entries)", got, want)
	}
}

func TestGetTrailerURL_TypeAndSiteCaseInsensitive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results": [{"type": "TRAILER", "site": "youtube", "key": "abc123"}]}`))
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	got := s.getTrailerURL("550")
	want := "https://www.youtube.com/watch?v=abc123"
	if got != want {
		t.Errorf("getTrailerURL() = %q, want %q (case-insensitive type/site match)", got, want)
	}
}

func TestGetTrailerURL_NoMatch_ReturnsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results": [{"type": "Teaser", "site": "YouTube", "key": "x"}]}`))
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	if got := s.getTrailerURL("550"); got != "" {
		t.Errorf("getTrailerURL() = %q, want empty string", got)
	}
}

func TestGetTrailerURL_NonOKStatus_ReturnsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	s := newTestService(srv.URL)
	if got := s.getTrailerURL("550"); got != "" {
		t.Errorf("getTrailerURL() = %q, want empty string on a non-200 response", got)
	}
}

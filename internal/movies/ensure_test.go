package movies

import (
	"os"
	"testing"

	"lumo-movies-svc/internal/tmdb"
)

func TestNormalizeTitle(t *testing.T) {
	cases := map[string]string{
		"The Strangers: Chapter 1": "the strangers chapter 1",
		"Fast & Furious":           "fast and furious",
		"  Убийствен   влак! ":     "убийствен влак",
	}
	for in, want := range cases {
		if got := normalizeTitle(in); got != want {
			t.Errorf("normalizeTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

// Real TMDB lookups — run with TMDB_API_KEY set.
func TestFindTmdbIDLive(t *testing.T) {
	key := os.Getenv("TMDB_API_KEY")
	if key == "" {
		t.Skip("TMDB_API_KEY not set")
	}
	g := &GenerateService{tmdb: tmdb.New("https://api.themoviedb.org", key)}

	if got := g.findTmdbIDByImdb("tt4998632"); got != "763285" { // Ambulance (2022)
		t.Errorf("imdb tt4998632 → %q, want 763285", got)
	}
	if got := g.findTmdbIDByTitle("Bullet Train", "2022"); got != "718930" {
		t.Errorf("Bullet Train 2022 → %q, want 718930", got)
	}
	if got := g.findTmdbIDByTitle("Убийствен влак", "2022"); got != "718930" {
		t.Errorf("Убийствен влак 2022 → %q, want 718930", got)
	}
	if got := g.findTmdbIDByTitle("Bullet Train", "1990"); got != "" {
		t.Errorf("Bullet Train 1990 → %q, want no match", got)
	}
}

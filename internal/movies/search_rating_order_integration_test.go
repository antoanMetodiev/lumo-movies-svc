package movies

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"testing"
)

// Search results, best rated first (owner, 2026-12-07): the title search puts
// an exact title on top, then ranks by tmdb_rating; the description search
// ranks each group of aboutRatingBucket closest titles by rating.
// Runs on searchPool's database (see search_integration_test.go).

func setRatings(t *testing.T, ctx context.Context, exec func(context.Context, string, ...any) error, ratings map[string]string) {
	t.Helper()
	for title, rating := range ratings {
		if err := exec(ctx, `UPDATE movies SET tmdb_rating = NULLIF($2, '') WHERE title = $1`, title, rating); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTitleSearch_ExactTitleFirstThenBestRated(t *testing.T) {
	pool := searchPool(t)
	ctx := context.Background()
	exec := func(ctx context.Context, sql string, args ...any) error {
		_, err := pool.Exec(ctx, sql, args...)
		return err
	}
	setRatings(t, ctx, exec, map[string]string{
		"Dune": "7.8", "Dune: Part Two": "8.2", "DUNE (1984)": "6.3",
		"Paddington": "7.2", "Paddington 2": "7.8", "Paddington in Peru": "", // no rating: last
	})
	repo := NewRepository(pool)

	titles := func(term string, limit, offset int) []string {
		t.Helper()
		got, err := repo.SearchMoviesMatchingResults(ctx, term, limit, offset)
		if err != nil {
			t.Fatalf("SearchMoviesMatchingResults(%q): %v", term, err)
		}
		out := []string{}
		for _, m := range got {
			out = append(out, m.Title)
		}
		return out
	}
	full := func(term string) []string {
		t.Helper()
		got, err := repo.FindByTitleOrSearchTag(ctx, term)
		if err != nil {
			t.Fatalf("FindByTitleOrSearchTag(%q): %v", term, err)
		}
		out := []string{}
		for _, m := range got {
			out = append(out, m.Title)
		}
		return out
	}

	cases := []struct {
		term string
		want []string
	}{
		// The exact title beats a better rated one.
		{"dune", []string{"Dune", "Dune: Part Two", "DUNE (1984)"}},
		{"DUNE", []string{"Dune", "Dune: Part Two", "DUNE (1984)"}},
		// An exact Bulgarian title counts too.
		{"Дюн", []string{"Dune", "Dune: Part Two"}},
		// No exact title: best rated first.
		{"dun", []string{"Dune: Part Two", "Dune", "DUNE (1984)"}},
		{"падинг", []string{"Paddington 2", "Paddington", "Paddington in Peru", "Paddington in Peru"}},
		{"paddington", []string{"Paddington", "Paddington 2", "Paddington in Peru", "Paddington in Peru"}},
	}
	for _, c := range cases {
		if got := titles(c.term, 50, 0); !slices.Equal(got, c.want) {
			t.Errorf("suggestions %q = %v, want %v", c.term, got, c.want)
		}
		if got := full(c.term); !slices.Equal(got, c.want) {
			t.Errorf("search page %q = %v, want %v", c.term, got, c.want)
		}
	}

	// Pages follow the same order, without gaps or repeats.
	var paged []string
	for off := 0; off < 4; off++ {
		paged = append(paged, titles("dun", 1, off)...)
	}
	if want := []string{"Dune: Part Two", "Dune", "DUNE (1984)"}; !slices.Equal(paged, want) {
		t.Errorf("paged dun = %v, want %v", paged, want)
	}
}

func TestDiscoverAbout_EachGroupBestRatedFirst(t *testing.T) {
	pool := searchPool(t)
	ctx := context.Background()
	// 35 titles, ranked by similarity A01 … A35. Rating rises with the rank,
	// so plain relevance order would be the opposite of rating order.
	n := 35
	ranked := make([]string, n)
	for i := range n {
		title := fmt.Sprintf("A%02d", i+1)
		rating := fmt.Sprintf("%.1f", 5+float64(i)*0.1)
		if i == 4 {
			rating = "" // no rating: last of its group
		}
		if err := pool.QueryRow(ctx,
			`INSERT INTO movies (title, tmdb_id, tmdb_rating, release_date) VALUES ($1, $2, NULLIF($3, ''), '2020-01-01') RETURNING id::text`,
			title, fmt.Sprint(90000+i), rating).Scan(&ranked[i]); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepository(pool)
	page := func(size, offset int) []string {
		t.Helper()
		got, err := repo.DiscoverMovies(ctx, nil, nil, nil, nil, false, size, offset, ranked)
		if err != nil {
			t.Fatalf("DiscoverMovies: %v", err)
		}
		out := []string{}
		for _, m := range got {
			out = append(out, m.Title)
		}
		return out
	}

	all := page(100, 0)
	want := expectedAboutOrder(t, n)
	if !slices.Equal(all, want) {
		t.Fatalf("order = %v\nwant    %v", all, want)
	}
	if got := append(page(24, 0), page(24, 24)...); !slices.Equal(got, want) {
		t.Fatalf("pages 1+2 = %v, want %v", got, want)
	}

	// A filter still applies inside the ranking (only 3 match the year).
	if _, err := pool.Exec(ctx, `UPDATE movies SET release_date = '1999-05-05' WHERE title IN ('A02', 'A07', 'A33')`); err != nil {
		t.Fatal(err)
	}
	year := "1999"
	got, err := repo.DiscoverMovies(ctx, nil, &year, nil, nil, false, 10, 0, ranked)
	if err != nil {
		t.Fatal(err)
	}
	var gotTitles []string
	for _, m := range got {
		gotTitles = append(gotTitles, m.Title)
	}
	if want := []string{"A07", "A02", "A33"}; !slices.Equal(gotTitles, want) {
		t.Fatalf("year 1999 = %v, want %v", gotTitles, want)
	}

	// Without a description nothing changes: newest first as before.
	if got, _ := repo.DiscoverMovies(ctx, nil, &year, nil, nil, false, 10, 0, nil); len(got) != 3 {
		t.Fatalf("no description, year 1999: %d rows, want 3", len(got))
	}
}

// expectedAboutOrder: A01 … An ranked by similarity, rating rising with the
// rank, A05 unrated → each group of aboutRatingBucket in reverse, A05 last
// of its group.
func expectedAboutOrder(t *testing.T, n int) []string {
	t.Helper()
	b, err := strconv.Atoi(aboutRatingBucket)
	if err != nil || b < 1 {
		t.Fatalf("aboutRatingBucket = %q", aboutRatingBucket)
	}
	var want []string
	for start := 0; start < n; start += b {
		end := min(start+b, n)
		unrated := false
		for i := end; i > start; i-- {
			if i == 5 {
				unrated = true
				continue
			}
			want = append(want, fmt.Sprintf("A%02d", i))
		}
		if unrated {
			want = append(want, "A05")
		}
	}
	return want
}

package dbtest

import (
	"context"
	"testing"
)

func TestStartPool_SchemaApplies(t *testing.T) {
	pool := StartPool(t)

	tables := []string{"actors", "movies", "movies_images", "movies_actors", "movies_comments", "movie_comment_reactions", "trending_movies"}
	for _, table := range tables {
		var count int
		err := pool.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&count)
		if err != nil {
			t.Errorf("querying table %q failed: %v", table, err)
		}
	}
}

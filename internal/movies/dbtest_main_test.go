package movies

import (
	"context"
	"flag"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"lumo-movies-svc/internal/dbtest"
)

// testPool is shared by every integration test in this package via
// TestMain, so the container's ~15-20s startup cost is paid once per test
// run, not once per test. The pure-logic tests elsewhere in this package
// (generate_test.go, handlers_test.go, stringlist_test.go) don't touch it.
var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	flag.Parse() // must run before testing.Short() is usable in a custom TestMain
	if testing.Short() {
		os.Exit(m.Run())
	}

	pool, shutdown, err := dbtest.Start(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, "dbtest.Start() failed (is Docker running?):", err)
		os.Exit(1)
	}
	testPool = pool

	code := m.Run()
	shutdown()
	os.Exit(code)
}

func newTestRepo(t *testing.T) *Repository {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping Postgres integration test in -short mode")
	}
	if err := dbtest.Reset(context.Background(), testPool); err != nil {
		t.Fatalf("dbtest.Reset() error = %v", err)
	}
	return NewRepository(testPool)
}

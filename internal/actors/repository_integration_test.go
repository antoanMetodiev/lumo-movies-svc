package actors

import (
	"context"
	"flag"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"lumo-movies-svc/internal/dbtest"
	"lumo-movies-svc/internal/models"
)

// testPool is shared by every test in this file via TestMain, so the
// container (and its ~15-20s startup cost) is paid once per test run, not
// once per test.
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

func strp(s string) *string { return &s }

func newActor(name, imdbID string) *models.Actor {
	return &models.Actor{
		NameInRealLife: name,
		ImageURL:       strp("/" + imdbID + ".jpg"),
		ImdbID:         strp(imdbID),
		Popularity:     strp("50.5"),
	}
}

// --- FindByIMDBID ---

func TestFindByIMDBID_Found(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	a := newActor("Leonardo DiCaprio", "nm0000138")
	if err := repo.Save(ctx, a); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	got, err := repo.FindByIMDBID(ctx, "nm0000138")
	if err != nil {
		t.Fatalf("FindByIMDBID() error = %v", err)
	}
	if got == nil {
		t.Fatal("FindByIMDBID() = nil, want the saved actor")
	}
	if got.NameInRealLife != "Leonardo DiCaprio" {
		t.Errorf("NameInRealLife = %q, want %q", got.NameInRealLife, "Leonardo DiCaprio")
	}
	if got.ID != a.ID {
		t.Errorf("ID = %v, want %v", got.ID, a.ID)
	}
}

func TestFindByIMDBID_NotFound_ReturnsNilNotError(t *testing.T) {
	repo := newTestRepo(t)

	got, err := repo.FindByIMDBID(context.Background(), "nm9999999")
	if err != nil {
		t.Fatalf("FindByIMDBID() error = %v, want nil error for a missing actor", err)
	}
	if got != nil {
		t.Errorf("FindByIMDBID() = %+v, want nil", got)
	}
}

// --- FindByID ---

func TestFindByID_Found(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	a := newActor("Kate Winslet", "nm0000701")
	if err := repo.Save(ctx, a); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	got, err := repo.FindByID(ctx, a.ID)
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if got == nil || got.NameInRealLife != "Kate Winslet" {
		t.Errorf("FindByID() = %+v, want Kate Winslet", got)
	}
}

func TestFindByID_NotFound_ReturnsNilNotError(t *testing.T) {
	repo := newTestRepo(t)

	got, err := repo.FindByID(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("FindByID() error = %v, want nil error for a missing actor", err)
	}
	if got != nil {
		t.Errorf("FindByID() = %+v, want nil", got)
	}
}

// --- Save ---

func TestSave_NewActor_AssignsID(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	a := newActor("Tom Hanks", "nm0000158")
	if a.ID != uuid.Nil {
		t.Fatal("test setup: expected a fresh actor with a nil id")
	}

	if err := repo.Save(ctx, a); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if a.ID == uuid.Nil {
		t.Error("Save() did not assign an id to a new actor")
	}
}

func TestSave_ExistingActor_UpdatesInPlace(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	a := newActor("Original Name", "nm0000001")
	if err := repo.Save(ctx, a); err != nil {
		t.Fatalf("initial Save() error = %v", err)
	}

	a.NameInRealLife = "Updated Name"
	a.Biography = strp("A new biography.")
	if err := repo.Save(ctx, a); err != nil {
		t.Fatalf("update Save() error = %v", err)
	}

	got, err := repo.FindByID(ctx, a.ID)
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if got.NameInRealLife != "Updated Name" {
		t.Errorf("NameInRealLife = %q, want %q (Save on an existing id should UPDATE, not duplicate)", got.NameInRealLife, "Updated Name")
	}
	if got.Biography == nil || *got.Biography != "A new biography." {
		t.Errorf("Biography = %v, want \"A new biography.\"", got.Biography)
	}

	count, err := repo.SuggestActors(ctx, "Original Name", 10)
	if err != nil {
		t.Fatalf("SuggestActors() error = %v", err)
	}
	if len(count) != 0 {
		t.Errorf("found %d actors still matching the old name, want 0 (update should have replaced it, not inserted a duplicate)", len(count))
	}
}

// --- SuggestActors ---

func TestSuggestActors_PrefixMatchRankedBeforeSubstringMatch(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	// "Anderson" contains "and", but "Andy Serkis" starts with "And" — the
	// prefix match should rank first regardless of insertion order.
	substring := newActor("Wes Anderson", "nm0000001")
	substring.Popularity = strp("99.9")
	prefix := newActor("Andy Serkis", "nm0000002")
	prefix.Popularity = strp("1.0")

	if err := repo.Save(ctx, substring); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if err := repo.Save(ctx, prefix); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	got, err := repo.SuggestActors(ctx, "and", 10)
	if err != nil {
		t.Fatalf("SuggestActors() error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("SuggestActors() len = %d, want 2", len(got))
	}
	if got[0].NameInRealLife != "Andy Serkis" {
		t.Errorf("first result = %q, want %q (prefix match beats substring match despite lower popularity)", got[0].NameInRealLife, "Andy Serkis")
	}
}

func TestSuggestActors_TiedRankOrdersByPopularityDesc(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	low := newActor("Chris Low", "nm0000003")
	low.Popularity = strp("10")
	high := newActor("Chris High", "nm0000004")
	high.Popularity = strp("90")

	if err := repo.Save(ctx, low); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if err := repo.Save(ctx, high); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	got, err := repo.SuggestActors(ctx, "Chris", 10)
	if err != nil {
		t.Fatalf("SuggestActors() error = %v", err)
	}
	if len(got) != 2 || got[0].NameInRealLife != "Chris High" {
		t.Fatalf("SuggestActors() = %+v, want [Chris High, Chris Low] (higher popularity first)", got)
	}
}

// TestSuggestActors_NonNumericPopularityTreatedAsZero documents the SQL's
// own `CASE WHEN popularity ~ '^[0-9]+(\.[0-9]+)?$' THEN ... ELSE 0 END`
// guard — a malformed/non-numeric popularity value must not crash the CAST.
func TestSuggestActors_NonNumericPopularityTreatedAsZero(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	garbage := newActor("Weird Popularity", "nm0000005")
	garbage.Popularity = strp("not-a-number")
	normal := newActor("Weird Normal", "nm0000006")
	normal.Popularity = strp("5")

	if err := repo.Save(ctx, garbage); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if err := repo.Save(ctx, normal); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	got, err := repo.SuggestActors(ctx, "Weird", 10)
	if err != nil {
		t.Fatalf("SuggestActors() error = %v (a non-numeric popularity must not break the CAST)", err)
	}
	if len(got) != 2 || got[0].NameInRealLife != "Weird Normal" {
		t.Fatalf("SuggestActors() = %+v, want [Weird Normal, Weird Popularity] (non-numeric popularity sorts as 0)", got)
	}
}

func TestSuggestActors_RespectsLimit(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		if err := repo.Save(ctx, newActor("Limitcase Actor", uuid.NewString())); err != nil {
			t.Fatalf("Save() error = %v", err)
		}
	}

	got, err := repo.SuggestActors(ctx, "Limitcase", 3)
	if err != nil {
		t.Fatalf("SuggestActors() error = %v", err)
	}
	if len(got) != 3 {
		t.Errorf("SuggestActors() len = %d, want 3 (respecting the limit)", len(got))
	}
}

func TestSuggestActors_NoMatch_ReturnsEmpty(t *testing.T) {
	repo := newTestRepo(t)

	got, err := repo.SuggestActors(context.Background(), "NobodyWithThisNameExists", 10)
	if err != nil {
		t.Fatalf("SuggestActors() error = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("SuggestActors() len = %d, want 0", len(got))
	}
}

func TestSave_RefusesActorWithoutImage(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	a := newActor("No Picture", "nm9999999")
	a.ImageURL = nil
	if err := repo.Save(ctx, a); err != ErrNoImage {
		t.Fatalf("Save() error = %v, want ErrNoImage", err)
	}
	if got, _ := repo.FindByIMDBID(ctx, "nm9999999"); got != nil {
		t.Fatal("an actor without a picture was saved")
	}
}

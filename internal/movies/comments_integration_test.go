package movies

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"lumo-movies-svc/internal/models"
)

func insertTestMovie(t *testing.T, repo *Repository, title string) *models.Movie {
	t.Helper()
	m := newTestMovie(title, "https://vidsrc.icu/embed/movie/"+uuid.NewString())
	if err := repo.InsertMovie(context.Background(), m, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	return m
}

func newTestComment(text string) *models.MovieComment {
	return &models.MovieComment{
		CommentText:    text,
		AuthorUsername: "jdoe",
		AuthorFullName: "John Doe",
		AuthorID:       "user_123",
		CreatedAt:      time.Now().UTC().Format(time.RFC3339Nano),
	}
}

// --- InsertComment / GetNext10Comments / LoadMovieComments ---

func TestInsertComment_ThenGetNext10Comments(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")

	c := newTestComment("Great movie!")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}
	if c.ID == uuid.Nil {
		t.Fatal("InsertComment() did not assign an id")
	}

	got, err := repo.GetNext10Comments(ctx, 0, m.ID)
	if err != nil {
		t.Fatalf("GetNext10Comments() error = %v", err)
	}
	if len(got) != 1 || got[0].CommentText != "Great movie!" {
		t.Errorf("GetNext10Comments() = %+v, want [Great movie!]", got)
	}
}

func TestGetNext10Comments_OrderedNewestFirstWithOffset(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")

	for i := 0; i < 15; i++ {
		c := newTestComment("comment")
		c.CreatedAt = time.Now().UTC().Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano)
		if err := repo.InsertComment(ctx, m.ID, c); err != nil {
			t.Fatalf("InsertComment() error = %v", err)
		}
	}

	page1, err := repo.GetNext10Comments(ctx, 0, m.ID)
	if err != nil {
		t.Fatalf("GetNext10Comments(offset=0) error = %v", err)
	}
	if len(page1) != 10 {
		t.Fatalf("GetNext10Comments(offset=0) len = %d, want 10", len(page1))
	}

	page2, err := repo.GetNext10Comments(ctx, 10, m.ID)
	if err != nil {
		t.Fatalf("GetNext10Comments(offset=10) error = %v", err)
	}
	if len(page2) != 5 {
		t.Errorf("GetNext10Comments(offset=10) len = %d, want 5 (remaining comments)", len(page2))
	}
}

func TestLoadMovieComments_ScopedToMovie(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m1 := insertTestMovie(t, repo, "Movie One")
	m2 := insertTestMovie(t, repo, "Movie Two")

	if err := repo.InsertComment(ctx, m1.ID, newTestComment("on movie 1")); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}
	if err := repo.InsertComment(ctx, m2.ID, newTestComment("on movie 2")); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	got, err := repo.LoadMovieComments(ctx, m1.ID)
	if err != nil {
		t.Fatalf("LoadMovieComments() error = %v", err)
	}
	if len(got) != 1 || got[0].CommentText != "on movie 1" {
		t.Errorf("LoadMovieComments(m1) = %+v, want only [on movie 1]", got)
	}
}

// --- DeleteComment (reactions-first FK ordering) ---

func TestDeleteComment_AlsoDeletesItsReactions(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")

	c := newTestComment("delete me")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	reaction := &models.CommentReaction{
		CommentID: c.ID, UserID: "user_456", Username: "reactor", FullName: "Reactor Name",
		ReactionType: models.ReactionLike, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := repo.InsertReaction(ctx, reaction); err != nil {
		t.Fatalf("InsertReaction() error = %v", err)
	}

	if err := repo.DeleteComment(ctx, c.ID); err != nil {
		t.Fatalf("DeleteComment() error = %v (should cascade-delete reactions first, not fail on FK)", err)
	}

	comments, err := repo.GetNext10Comments(ctx, 0, m.ID)
	if err != nil {
		t.Fatalf("GetNext10Comments() error = %v", err)
	}
	if len(comments) != 0 {
		t.Errorf("GetNext10Comments() after delete = %+v, want empty", comments)
	}

	reactions, err := repo.FindReactionsByCommentIDs(ctx, []uuid.UUID{c.ID})
	if err != nil {
		t.Fatalf("FindReactionsByCommentIDs() error = %v", err)
	}
	if len(reactions) != 0 {
		t.Errorf("reactions after DeleteComment = %+v, want empty (cascade-deleted)", reactions)
	}
}

// --- UpdateCommentText ---

func TestUpdateCommentText(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")

	c := newTestComment("original text")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	if err := repo.UpdateCommentText(ctx, c.ID, "edited text"); err != nil {
		t.Fatalf("UpdateCommentText() error = %v", err)
	}

	got, err := repo.GetNext10Comments(ctx, 0, m.ID)
	if err != nil {
		t.Fatalf("GetNext10Comments() error = %v", err)
	}
	if len(got) != 1 || got[0].CommentText != "edited text" {
		t.Errorf("GetNext10Comments() after update = %+v, want [edited text]", got)
	}
}

// --- Reactions ---

func TestInsertReaction_ThenFindReactionByCommentAndUser(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("x")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	r := &models.CommentReaction{
		CommentID: c.ID, UserID: "user_789", Username: "u", FullName: "U Name",
		ReactionType: models.ReactionLike, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := repo.InsertReaction(ctx, r); err != nil {
		t.Fatalf("InsertReaction() error = %v", err)
	}

	got, err := repo.FindReactionByCommentAndUser(ctx, c.ID, "user_789")
	if err != nil {
		t.Fatalf("FindReactionByCommentAndUser() error = %v", err)
	}
	if got == nil || got.ReactionType != models.ReactionLike {
		t.Errorf("FindReactionByCommentAndUser() = %+v, want a LIKE reaction", got)
	}
}

func TestFindReactionByCommentAndUser_NoMatch_ReturnsNilNotError(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("x")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	got, err := repo.FindReactionByCommentAndUser(ctx, c.ID, "no_such_user")
	if err != nil {
		t.Fatalf("FindReactionByCommentAndUser() error = %v", err)
	}
	if got != nil {
		t.Errorf("FindReactionByCommentAndUser() = %+v, want nil", got)
	}
}

func TestUpdateReactionType(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("x")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}
	r := &models.CommentReaction{
		CommentID: c.ID, UserID: "user_1", Username: "u", FullName: "U",
		ReactionType: models.ReactionLike, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := repo.InsertReaction(ctx, r); err != nil {
		t.Fatalf("InsertReaction() error = %v", err)
	}

	if err := repo.UpdateReactionType(ctx, r.ID, models.ReactionDislike); err != nil {
		t.Fatalf("UpdateReactionType() error = %v", err)
	}

	got, err := repo.FindReactionByCommentAndUser(ctx, c.ID, "user_1")
	if err != nil {
		t.Fatalf("FindReactionByCommentAndUser() error = %v", err)
	}
	if got == nil || got.ReactionType != models.ReactionDislike {
		t.Errorf("reaction after update = %+v, want DISLIKE", got)
	}
}

func TestDeleteReaction(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("x")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}
	r := &models.CommentReaction{
		CommentID: c.ID, UserID: "user_1", Username: "u", FullName: "U",
		ReactionType: models.ReactionLike, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := repo.InsertReaction(ctx, r); err != nil {
		t.Fatalf("InsertReaction() error = %v", err)
	}

	if err := repo.DeleteReaction(ctx, r.ID); err != nil {
		t.Fatalf("DeleteReaction() error = %v", err)
	}

	got, err := repo.FindReactionByCommentAndUser(ctx, c.ID, "user_1")
	if err != nil {
		t.Fatalf("FindReactionByCommentAndUser() error = %v", err)
	}
	if got != nil {
		t.Errorf("reaction after delete = %+v, want nil", got)
	}
}

func TestFindReactionsByCommentIDs_MultipleComments(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c1 := newTestComment("c1")
	c2 := newTestComment("c2")
	if err := repo.InsertComment(ctx, m.ID, c1); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}
	if err := repo.InsertComment(ctx, m.ID, c2); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	r1 := &models.CommentReaction{CommentID: c1.ID, UserID: "u1", Username: "u1", FullName: "U1", ReactionType: models.ReactionLike, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	r2 := &models.CommentReaction{CommentID: c2.ID, UserID: "u2", Username: "u2", FullName: "U2", ReactionType: models.ReactionDislike, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if err := repo.InsertReaction(ctx, r1); err != nil {
		t.Fatalf("InsertReaction() error = %v", err)
	}
	if err := repo.InsertReaction(ctx, r2); err != nil {
		t.Fatalf("InsertReaction() error = %v", err)
	}

	got, err := repo.FindReactionsByCommentIDs(ctx, []uuid.UUID{c1.ID, c2.ID})
	if err != nil {
		t.Fatalf("FindReactionsByCommentIDs() error = %v", err)
	}
	if len(got) != 2 {
		t.Errorf("FindReactionsByCommentIDs() len = %d, want 2", len(got))
	}
}

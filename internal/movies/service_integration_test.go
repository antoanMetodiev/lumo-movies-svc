package movies

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"lumo-movies-svc/internal/models"
)

func newTestService(t *testing.T) *Service {
	repo := newTestRepo(t)
	return NewService(repo, nil)
}

// --- GetConcreteMovieDetails ---

func TestGetConcreteMovieDetails_ReturnsFullAggregate(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()

	m := newTestMovie("Inception", "https://vidsrc.icu/embed/movie/27205")
	m.ImagesList = []models.MovieImage{{ImageType: models.ImageTypePoster, ImageURL: "/p.jpg"}}
	if err := repo.InsertMovie(ctx, m, nil); err != nil {
		t.Fatalf("InsertMovie() error = %v", err)
	}
	if err := repo.InsertComment(ctx, m.ID, newTestComment("nice")); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	got, err := s.GetConcreteMovieDetails(ctx, "27205")
	if err != nil {
		t.Fatalf("GetConcreteMovieDetails() error = %v", err)
	}
	if got.Title != "Inception" {
		t.Errorf("Title = %q, want Inception", got.Title)
	}
	if len(got.ImagesList) != 1 {
		t.Errorf("ImagesList len = %d, want 1", len(got.ImagesList))
	}
	if len(got.MovieComments) != 1 {
		t.Errorf("MovieComments len = %d, want 1", len(got.MovieComments))
	}
}

func TestGetConcreteMovieDetails_NotFound(t *testing.T) {
	s := newTestService(t)

	_, err := s.GetConcreteMovieDetails(context.Background(), "doesnotexist")
	if err != ErrMovieNotFound {
		t.Errorf("GetConcreteMovieDetails() error = %v, want ErrMovieNotFound", err)
	}
}

// --- PostComment ---

func TestPostComment_Success(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")

	err := s.PostComment(ctx, "jdoe", "John Doe", "https://img", "Nice film", time.Now().UTC().Format(time.RFC3339Nano), "user_1", m.ID.String())
	if err != nil {
		t.Fatalf("PostComment() error = %v", err)
	}

	comments, err := repo.GetNext10Comments(ctx, 0, m.ID)
	if err != nil {
		t.Fatalf("GetNext10Comments() error = %v", err)
	}
	if len(comments) != 1 || comments[0].CommentText != "Nice film" {
		t.Errorf("comments after PostComment = %+v, want [Nice film]", comments)
	}
}

func TestPostComment_MovieNotFound(t *testing.T) {
	s := newTestService(t)

	err := s.PostComment(context.Background(), "jdoe", "John Doe", "", "text", time.Now().UTC().Format(time.RFC3339Nano), "user_1", uuid.New().String())
	if err != ErrMovieNotFound {
		t.Errorf("PostComment() error = %v, want ErrMovieNotFound", err)
	}
}

func TestPostComment_InvalidMovieIDFormat(t *testing.T) {
	s := newTestService(t)

	err := s.PostComment(context.Background(), "jdoe", "John Doe", "", "text", time.Now().UTC().Format(time.RFC3339Nano), "user_1", "not-a-uuid")
	if err != ErrMovieNotFound {
		t.Errorf("PostComment() error = %v, want ErrMovieNotFound for a malformed movie id", err)
	}
}

// --- DeleteMovieComment ---

func TestDeleteMovieComment_OwnerCanDelete(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("mine")
	c.AuthorID = "owner_user"
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	if err := s.DeleteMovieComment(ctx, c.ID.String(), m.ID.String(), "owner_user"); err != nil {
		t.Fatalf("DeleteMovieComment() error = %v", err)
	}

	comments, err := repo.GetNext10Comments(ctx, 0, m.ID)
	if err != nil {
		t.Fatalf("GetNext10Comments() error = %v", err)
	}
	if len(comments) != 0 {
		t.Errorf("comments after delete = %+v, want empty", comments)
	}
}

func TestDeleteMovieComment_NonOwnerForbidden(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("mine")
	c.AuthorID = "owner_user"
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	err := s.DeleteMovieComment(ctx, c.ID.String(), m.ID.String(), "someone_else")
	if err != ErrCommentNotOwned {
		t.Errorf("DeleteMovieComment() error = %v, want ErrCommentNotOwned", err)
	}

	comments, err := repo.GetNext10Comments(ctx, 0, m.ID)
	if err != nil {
		t.Fatalf("GetNext10Comments() error = %v", err)
	}
	if len(comments) != 1 {
		t.Errorf("comment was deleted despite non-owner request; comments = %+v", comments)
	}
}

func TestDeleteMovieComment_CommentBelongsToDifferentMovie_NotFound(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m1 := insertTestMovie(t, repo, "Movie One")
	m2 := insertTestMovie(t, repo, "Movie Two")
	c := newTestComment("on movie one")
	c.AuthorID = "owner_user"
	if err := repo.InsertComment(ctx, m1.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	// Deleting via the wrong movie id must behave like the comment doesn't
	// exist at all, mirroring the Java stream().filter().findFirst() check.
	err := s.DeleteMovieComment(ctx, c.ID.String(), m2.ID.String(), "owner_user")
	if err != ErrCommentNotFound {
		t.Errorf("DeleteMovieComment() error = %v, want ErrCommentNotFound for a comment on a different movie", err)
	}
}

func TestDeleteMovieComment_CommentDoesNotExist(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")

	err := s.DeleteMovieComment(ctx, uuid.New().String(), m.ID.String(), "owner_user")
	if err != ErrCommentNotFound {
		t.Errorf("DeleteMovieComment() error = %v, want ErrCommentNotFound", err)
	}
}

// --- UpdateMovieComment ---

func TestUpdateMovieComment_OwnerCanEdit(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("original")
	c.AuthorID = "owner_user"
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	if err := s.UpdateMovieComment(ctx, c.ID.String(), m.ID.String(), "edited", "owner_user"); err != nil {
		t.Fatalf("UpdateMovieComment() error = %v", err)
	}

	comments, err := repo.GetNext10Comments(ctx, 0, m.ID)
	if err != nil {
		t.Fatalf("GetNext10Comments() error = %v", err)
	}
	if len(comments) != 1 || comments[0].CommentText != "edited" {
		t.Errorf("comments after edit = %+v, want [edited]", comments)
	}
}

func TestUpdateMovieComment_NonOwnerForbidden(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("original")
	c.AuthorID = "owner_user"
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	err := s.UpdateMovieComment(ctx, c.ID.String(), m.ID.String(), "hijacked", "someone_else")
	if err != ErrCommentNotOwned {
		t.Errorf("UpdateMovieComment() error = %v, want ErrCommentNotOwned", err)
	}
}

// --- ReactToComment (toggle logic) ---

func TestReactToComment_NewReaction(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("x")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	if err := s.ReactToComment(ctx, c.ID.String(), "like", "user_1", "u", "U Name", ""); err != nil {
		t.Fatalf("ReactToComment() error = %v", err)
	}

	got, err := repo.FindReactionByCommentAndUser(ctx, c.ID, "user_1")
	if err != nil {
		t.Fatalf("FindReactionByCommentAndUser() error = %v", err)
	}
	if got == nil || got.ReactionType != models.ReactionLike {
		t.Errorf("reaction = %+v, want a new LIKE", got)
	}
}

func TestReactToComment_SameReactionAgain_Untoggles(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("x")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	if err := s.ReactToComment(ctx, c.ID.String(), "like", "user_1", "u", "U Name", ""); err != nil {
		t.Fatalf("ReactToComment() (1st) error = %v", err)
	}
	if err := s.ReactToComment(ctx, c.ID.String(), "like", "user_1", "u", "U Name", ""); err != nil {
		t.Fatalf("ReactToComment() (2nd, same) error = %v", err)
	}

	got, err := repo.FindReactionByCommentAndUser(ctx, c.ID, "user_1")
	if err != nil {
		t.Fatalf("FindReactionByCommentAndUser() error = %v", err)
	}
	if got != nil {
		t.Errorf("reaction after re-clicking the same button = %+v, want nil (un-reacted)", got)
	}
}

func TestReactToComment_DifferentReaction_Switches(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("x")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	if err := s.ReactToComment(ctx, c.ID.String(), "like", "user_1", "u", "U Name", ""); err != nil {
		t.Fatalf("ReactToComment() (like) error = %v", err)
	}
	if err := s.ReactToComment(ctx, c.ID.String(), "dislike", "user_1", "u", "U Name", ""); err != nil {
		t.Fatalf("ReactToComment() (dislike) error = %v", err)
	}

	got, err := repo.FindReactionByCommentAndUser(ctx, c.ID, "user_1")
	if err != nil {
		t.Fatalf("FindReactionByCommentAndUser() error = %v", err)
	}
	if got == nil || got.ReactionType != models.ReactionDislike {
		t.Errorf("reaction after switching = %+v, want DISLIKE", got)
	}

	// The switch should update the existing row, not add a second one.
	all, err := repo.FindReactionsByCommentIDs(ctx, []uuid.UUID{c.ID})
	if err != nil {
		t.Fatalf("FindReactionsByCommentIDs() error = %v", err)
	}
	if len(all) != 1 {
		t.Errorf("reactions on comment after switching = %+v, want exactly 1 row", all)
	}
}

func TestReactToComment_InvalidReactionType(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
	ctx := context.Background()
	m := insertTestMovie(t, repo, "Inception")
	c := newTestComment("x")
	if err := repo.InsertComment(ctx, m.ID, c); err != nil {
		t.Fatalf("InsertComment() error = %v", err)
	}

	err := s.ReactToComment(ctx, c.ID.String(), "shrug", "user_1", "u", "U Name", "")
	if err == nil {
		t.Fatal("ReactToComment() error = nil, want an error for an invalid reaction type")
	}
}

func TestReactToComment_CommentDoesNotExist(t *testing.T) {
	s := newTestService(t)

	err := s.ReactToComment(context.Background(), uuid.New().String(), "like", "user_1", "u", "U", "")
	if err != ErrCommentNotFound {
		t.Errorf("ReactToComment() error = %v, want ErrCommentNotFound", err)
	}
}

// --- GetReactionsForComments ---

func TestGetReactionsForComments_GroupsLikesAndDislikes(t *testing.T) {
	repo := newTestRepo(t)
	s := NewService(repo, nil)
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

	if err := s.ReactToComment(ctx, c1.ID.String(), "like", "user_1", "u1", "U1", ""); err != nil {
		t.Fatalf("ReactToComment() error = %v", err)
	}
	if err := s.ReactToComment(ctx, c1.ID.String(), "dislike", "user_2", "u2", "U2", ""); err != nil {
		t.Fatalf("ReactToComment() error = %v", err)
	}

	got, err := s.GetReactionsForComments(ctx, []uuid.UUID{c1.ID, c2.ID})
	if err != nil {
		t.Fatalf("GetReactionsForComments() error = %v", err)
	}

	c1Bucket, ok := got[c1.ID.String()]
	if !ok {
		t.Fatalf("no bucket for c1 in %+v", got)
	}
	if len(c1Bucket.Likes) != 1 || len(c1Bucket.Dislikes) != 1 {
		t.Errorf("c1 bucket = %+v, want 1 like + 1 dislike", c1Bucket)
	}

	c2Bucket, ok := got[c2.ID.String()]
	if !ok {
		t.Fatalf("no bucket for c2 in %+v", got)
	}
	if len(c2Bucket.Likes) != 0 || len(c2Bucket.Dislikes) != 0 {
		t.Errorf("c2 bucket = %+v, want empty (no reactions)", c2Bucket)
	}
}

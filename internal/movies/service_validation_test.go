package movies

import "testing"

// These cover Service's input-validation short-circuits -- the branches
// that return before ever touching s.repo -- so they're safe to exercise
// against a zero-value *Service (nil repo) without a real database. Anything
// past validation is covered by service_integration_test.go instead.

// --- PostComment ---

func TestPostComment_InvalidMovieID_ReturnsMovieNotFound(t *testing.T) {
	s := &Service{}
	err := s.PostComment(t.Context(), "user", "User Name", "img", "text", "2024-01-01", "author-1", "not-a-uuid")
	if err != ErrMovieNotFound {
		t.Errorf("PostComment() error = %v, want ErrMovieNotFound", err)
	}
}

// --- DeleteMovieComment ---

func TestDeleteMovieComment_InvalidCommentID_ReturnsCommentNotFound(t *testing.T) {
	s := &Service{}
	err := s.DeleteMovieComment(t.Context(), "not-a-uuid", "550e8400-e29b-41d4-a716-446655440000", "requester")
	if err != ErrCommentNotFound {
		t.Errorf("DeleteMovieComment() error = %v, want ErrCommentNotFound", err)
	}
}

func TestDeleteMovieComment_InvalidMovieID_ReturnsMovieNotFound(t *testing.T) {
	s := &Service{}
	err := s.DeleteMovieComment(t.Context(), "550e8400-e29b-41d4-a716-446655440000", "not-a-uuid", "requester")
	if err != ErrMovieNotFound {
		t.Errorf("DeleteMovieComment() error = %v, want ErrMovieNotFound", err)
	}
}

// --- UpdateMovieComment ---

func TestUpdateMovieComment_InvalidCommentID_ReturnsCommentNotFound(t *testing.T) {
	s := &Service{}
	err := s.UpdateMovieComment(t.Context(), "not-a-uuid", "550e8400-e29b-41d4-a716-446655440000", "new text", "requester")
	if err != ErrCommentNotFound {
		t.Errorf("UpdateMovieComment() error = %v, want ErrCommentNotFound", err)
	}
}

func TestUpdateMovieComment_InvalidMovieID_ReturnsMovieNotFound(t *testing.T) {
	s := &Service{}
	err := s.UpdateMovieComment(t.Context(), "550e8400-e29b-41d4-a716-446655440000", "not-a-uuid", "new text", "requester")
	if err != ErrMovieNotFound {
		t.Errorf("UpdateMovieComment() error = %v, want ErrMovieNotFound", err)
	}
}

// --- ReactToComment ---

func TestReactToComment_InvalidCommentID_ReturnsCommentNotFound(t *testing.T) {
	s := &Service{}
	err := s.ReactToComment(t.Context(), "not-a-uuid", "LIKE", "user", "uname", "fname", "img")
	if err != ErrCommentNotFound {
		t.Errorf("ReactToComment() error = %v, want ErrCommentNotFound", err)
	}
}

// TestReactToComment_InvalidReactionType_ReturnsErrorBeforeTouchingRepo
// checks the reaction-type validation runs (and rejects) before the
// comment-existence lookup, since a valid comment id here would otherwise
// panic against the nil repo.
func TestReactToComment_InvalidReactionType_ReturnsErrorBeforeTouchingRepo(t *testing.T) {
	s := &Service{}
	err := s.ReactToComment(t.Context(), "550e8400-e29b-41d4-a716-446655440000", "MAYBE", "user", "uname", "fname", "img")
	if err == nil {
		t.Fatal("ReactToComment() error = nil, want an error for an invalid reaction type")
	}
	want := "invalid reaction type: MAYBE"
	if err.Error() != want {
		t.Errorf("ReactToComment() error = %q, want %q", err.Error(), want)
	}
}

// TestReactToComment_InvalidReactionType_LowercaseUnknownValue exercises the
// same short-circuit with a lowercase input, guarding against a hypothetical
// implementation that only uppercases (and thus only validates) known
// keywords instead of the whole input string.
func TestReactToComment_InvalidReactionType_LowercaseUnknownValue(t *testing.T) {
	s := &Service{}
	err := s.ReactToComment(t.Context(), "550e8400-e29b-41d4-a716-446655440000", "loved-it", "user", "uname", "fname", "img")
	if err == nil {
		t.Fatal("ReactToComment() error = nil, want an error for an invalid reaction type")
	}
	want := "invalid reaction type: loved-it"
	if err.Error() != want {
		t.Errorf("ReactToComment() error = %q, want %q", err.Error(), want)
	}
}

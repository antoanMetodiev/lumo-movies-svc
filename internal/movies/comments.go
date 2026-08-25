package movies

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"lumo-movies-svc/internal/models"
)

func scanComments(rows pgx.Rows) ([]models.MovieComment, error) {
	var out []models.MovieComment
	for rows.Next() {
		var c models.MovieComment
		if err := rows.Scan(&c.ID, &c.Version, &c.CommentText, &c.AuthorUsername, &c.AuthorFullName,
			&c.AuthorImgURL, &c.AuthorID, &c.Rating, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if out == nil {
		out = []models.MovieComment{}
	}
	return out, rows.Err()
}

// GetNext10Comments mirrors MovieRepository.getNext10Comments.
func (r *Repository) GetNext10Comments(ctx context.Context, offset int, movieID uuid.UUID) ([]models.MovieComment, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, COALESCE(version, 0), comment_text, author_username, author_full_name, author_img_url,
			author_id, rating, created_at
		FROM movies_comments
		WHERE movie_id = $1
		ORDER BY created_at DESC
		LIMIT 10 OFFSET $2`, movieID, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanComments(rows)
}

// InsertComment mirrors MovieService.postComment (append to the movie's
// comments + save the aggregate, which Hibernate turns into one INSERT).
func (r *Repository) InsertComment(ctx context.Context, movieID uuid.UUID, c *models.MovieComment) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO movies_comments (id, version, comment_text, author_username, author_full_name,
			author_img_url, author_id, rating, created_at, movie_id)
		VALUES ($1,0,$2,$3,$4,$5,$6,$7,$8,$9)`,
		c.ID, c.CommentText, c.AuthorUsername, c.AuthorFullName, c.AuthorImgURL,
		c.AuthorID, c.Rating, c.CreatedAt, movieID)
	return err
}

// commentOwner is the minimal projection deleteMovieComment/updateMovieComment
// need to replicate the Java service's "does this comment belong to the
// caller, and is it really on this movie" checks.
type commentOwner struct {
	MovieID  uuid.UUID
	AuthorID string
}

func (r *Repository) getCommentOwner(ctx context.Context, commentID uuid.UUID) (*commentOwner, error) {
	var out commentOwner
	err := r.pool.QueryRow(ctx, "SELECT movie_id, author_id FROM movies_comments WHERE id = $1", commentID).
		Scan(&out.MovieID, &out.AuthorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &out, nil
}

// DeleteComment mirrors MovieService.deleteMovieComment's two deletes
// (reactions first — FK — then the comment itself), run in a transaction.
func (r *Repository) DeleteComment(ctx context.Context, commentID uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, "DELETE FROM movie_comment_reactions WHERE comment_id = $1", commentID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM movies_comments WHERE id = $1", commentID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) UpdateCommentText(ctx context.Context, commentID uuid.UUID, text string) error {
	_, err := r.pool.Exec(ctx, "UPDATE movies_comments SET comment_text = $2 WHERE id = $1", commentID, text)
	return err
}

// --- Reactions ---

func scanReaction(row interface {
	Scan(dest ...any) error
}) (models.CommentReaction, error) {
	var c models.CommentReaction
	err := row.Scan(&c.ID, &c.CommentID, &c.UserID, &c.Username, &c.FullName, &c.ImgURL, &c.ReactionType, &c.CreatedAt)
	return c, err
}

func (r *Repository) FindReactionByCommentAndUser(ctx context.Context, commentID uuid.UUID, userID string) (*models.CommentReaction, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, comment_id, user_id, username, full_name, img_url, reaction_type, created_at
		FROM movie_comment_reactions WHERE comment_id = $1 AND user_id = $2`, commentID, userID)
	c, err := scanReaction(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &c, nil
}

func (r *Repository) FindReactionsByCommentIDs(ctx context.Context, commentIDs []uuid.UUID) ([]models.CommentReaction, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, comment_id, user_id, username, full_name, img_url, reaction_type, created_at
		FROM movie_comment_reactions WHERE comment_id = ANY($1)`, commentIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.CommentReaction
	for rows.Next() {
		c, err := scanReaction(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *Repository) DeleteReaction(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, "DELETE FROM movie_comment_reactions WHERE id = $1", id)
	return err
}

func (r *Repository) UpdateReactionType(ctx context.Context, id uuid.UUID, reactionType models.ReactionType) error {
	_, err := r.pool.Exec(ctx, "UPDATE movie_comment_reactions SET reaction_type = $2 WHERE id = $1", id, reactionType)
	return err
}

func (r *Repository) InsertReaction(ctx context.Context, c *models.CommentReaction) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO movie_comment_reactions (id, comment_id, user_id, username, full_name, img_url, reaction_type, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		c.ID, c.CommentID, c.UserID, c.Username, c.FullName, c.ImgURL, c.ReactionType, c.CreatedAt)
	return err
}

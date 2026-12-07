package movies

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"lumo-movies-svc/internal/models"
	"lumo-movies-svc/internal/semantic"
)

var (
	ErrCommentNotFound = errors.New("comment not found")
	ErrCommentNotOwned = errors.New("comment does not belong to requester")
	ErrMovieNotFound   = errors.New("movie not found")
)

type Service struct {
	repo *Repository
	gen  *GenerateService
	sem  *semantic.Service // search by description; nil = off
}

// WithSemantic turns on the "about" filter (internal/semantic).
func (s *Service) WithSemantic(sem *semantic.Service) *Service {
	s.sem = sem
	return s
}

// aboutCandidates: SemanticLimit closest titles to a description, best first;
// nil when there's no description (no filter).
func (s *Service) aboutCandidates(ctx context.Context, about string) ([]string, error) {
	if about == "" {
		return nil, nil
	}
	ids, err := s.sem.Search(ctx, about, SemanticLimit)
	if ids == nil && err == nil {
		ids = []string{}
	}
	return ids, err
}

// SemanticLimit: how many of the closest titles a description search keeps
// (then genre/year/... filter those, in that order).
const SemanticLimit = 300

// aboutRatingBucket: a description search shows its closest titles in groups
// of this many, each group best rated first (owner, 2026-12-07: people most
// likely want the well-known titles). A group is about one page, so page 1
// is the 30 closest, best rated on top; relevance still decides the groups.
const aboutRatingBucket = "30"

func NewService(repo *Repository, gen *GenerateService) *Service {
	return &Service{repo: repo, gen: gen}
}

// GetConcreteMovieDetails mirrors MovieService.getConcreteMovieDetails's
// response shape (cast/images/comments included) for /get-movie-details.
// Tries an exact tmdb_id match first (the frontend now sends the real
// tmdbId when a record has one), then falls back to matching the trailing
// tmdb id off video_url for rows that haven't been backfilled with tmdb_id
// yet — see FindByTmdbID / FindByVideoURLSuffix.
func (s *Service) GetConcreteMovieDetails(ctx context.Context, movieIDSuffix string) (*models.Movie, error) {
	m, err := s.repo.FindByTmdbID(ctx, movieIDSuffix)
	if err != nil {
		return nil, err
	}
	if m == nil {
		m, err = s.repo.FindByVideoURLSuffix(ctx, movieIDSuffix)
		if err != nil {
			return nil, err
		}
	}
	if m == nil {
		return nil, ErrMovieNotFound
	}

	cast, err := s.repo.LoadCastList(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	images, err := s.repo.LoadImagesList(ctx, m.ID)
	if err != nil {
		return nil, err
	}
	comments, err := s.repo.LoadMovieComments(ctx, m.ID)
	if err != nil {
		return nil, err
	}

	m.CastList = cast
	m.ImagesList = images
	m.MovieComments = comments
	return m, nil
}

func (s *Service) GetEveryThirtyMovies(ctx context.Context, page, size int) ([]models.CinemaRecordResponse, error) {
	return s.repo.GetThirtyMoviesRawData(ctx, size, page*size)
}

func (s *Service) GetAllMoviesCount(ctx context.Context) (int64, error) {
	return s.repo.Count(ctx)
}

func (s *Service) GetMoviesByTitle(ctx context.Context, title string) ([]models.CinemaRecordResponse, error) {
	return s.repo.FindByTitleOrSearchTag(ctx, title)
}

func (s *Service) GetSearchedMoviesCount(ctx context.Context, title string) (int64, error) {
	return s.repo.FindMoviesCountByTitle(ctx, title)
}

func (s *Service) FindMoviesCountByGenre(ctx context.Context, genre string) (int64, error) {
	return s.repo.FindMoviesCountByGenre(ctx, genre)
}

func (s *Service) GetNextTwentyMoviesByGenre(ctx context.Context, genre string, page, size int) ([]models.CinemaRecordResponse, error) {
	return s.repo.FindByGenreNextTwentyMovies(ctx, genre, size, page*size)
}

func (s *Service) GetDiscoverMovies(ctx context.Context, genre, year, actorName, sort *string, bgAudio bool, page, size int, about string) ([]models.CinemaRecordResponse, error) {
	ids, err := s.aboutCandidates(ctx, about)
	if err != nil {
		return nil, err
	}
	return s.repo.DiscoverMovies(ctx, genre, year, actorName, sort, bgAudio, size, page*size, ids)
}

// GetMovieYears backs GET /get-movie-years.
func (s *Service) GetMovieYears(ctx context.Context) ([]string, error) {
	return s.repo.MovieYears(ctx)
}

func (s *Service) GetDiscoverMoviesCount(ctx context.Context, genre, year, actorName *string, bgAudio bool, about string) (int64, error) {
	ids, err := s.aboutCandidates(ctx, about)
	if err != nil {
		return 0, err
	}
	return s.repo.DiscoverMoviesCount(ctx, genre, year, actorName, bgAudio, ids)
}

// SetBgAudioMovies backs POST /set-bg-audio-movies.
func (s *Service) SetBgAudioMovies(ctx context.Context, tmdbIDs []string) (int64, error) {
	return s.repo.SetBgAudioMovies(ctx, tmdbIDs)
}

func (s *Service) SearchMoviesMatchingResults(ctx context.Context, title string, limit, offset int) ([]models.CinemaRecordResponse, error) {
	return s.repo.SearchMoviesMatchingResults(ctx, title, limit, offset)
}

func (s *Service) GetActorLatestMovies(ctx context.Context, imdbID string) ([]models.ActorLatestMovies, error) {
	return s.repo.FindActorLatestMovies(ctx, imdbID)
}

// GetMoviesWithoutSubtitles backs GET /get50moviesWithoutSubtitles.
func (s *Service) GetMoviesWithoutSubtitles(ctx context.Context) ([]models.SubtitleCandidate, error) {
	return s.repo.FindMoviesWithoutSubtitles(ctx)
}

// GetRecentMoviesForSubtitleRecheck backs GET /get-recent-movies-for-subtitle-recheck:
// movies released in the last `months` months, up to and including today.
func (s *Service) GetRecentMoviesForSubtitleRecheck(ctx context.Context, months int, now time.Time) ([]models.SubtitleCandidate, error) {
	until := now.UTC().Format("2006-01-02")
	since := now.UTC().AddDate(0, -months, 0).Format("2006-01-02")
	return s.repo.FindRecentMoviesForSubtitleRecheck(ctx, since, until)
}

// GetMoviesForSubtitleBackfill backs GET /get-movies-for-subtitle-backfill.
func (s *Service) GetMoviesForSubtitleBackfill(ctx context.Context, after string, limit int, provider string, checkedBy []string) ([]models.SubtitleCandidate, error) {
	return s.repo.FindMoviesForSubtitleBackfill(ctx, after, limit, provider, checkedBy)
}

// GetNewestMoviesForSubtitleFallback backs GET /get-newest-movies-for-subtitle-fallback.
func (s *Service) GetNewestMoviesForSubtitleFallback(ctx context.Context, provider string, checkedBy []string, recheckSince, beforeDate, beforeID string, limit int) ([]models.SubtitleCandidate, error) {
	return s.repo.FindNewestMoviesForSubtitleFallback(ctx, provider, checkedBy, recheckSince, beforeDate, beforeID, limit)
}

// SubtitleProviders are the names POST /mark-subtitle-checked accepts.
var SubtitleProviders = map[string]bool{
	"ZenoPlay":     true,
	"FilmiZip":     true,
	"VsichkiFilmi": true,
	// cloud-subtitles-generators: native Bulgarian subtitles from
	// OpenSubtitles/Subdl, for titles all of the above came back empty on.
	"BgFallback": true,
	// cloud-movies-subtitles-generators: Claude translation of English
	// subtitles, for movies none of the above had Bulgarian for.
	"HaikuMT": true,
}

// MarkSubtitleChecked backs POST /mark-subtitle-checked.
func (s *Service) MarkSubtitleChecked(ctx context.Context, tmdbID, provider string) error {
	found, err := s.repo.MarkSubtitleChecked(ctx, tmdbID, provider)
	if err != nil {
		return err
	}
	if !found {
		return ErrMovieNotFound
	}
	return nil
}

// AddSubtitles backs POST /add-subtitles: saves the players-checked flag onto
// the movie matching tmdbID. (The VIDM player URL the scraper used to send
// isn't stored any more — nothing read it.)
func (s *Service) AddSubtitles(ctx context.Context, tmdbID string, playersChecked bool) error {
	found, err := s.repo.UpdateSubtitlesByTmdbID(ctx, tmdbID, playersChecked)
	if err != nil {
		return err
	}
	if !found {
		return ErrMovieNotFound
	}
	return nil
}

// GetNext10Comments mirrors MovieService.getNext10Comments: `order` is
// 1-based, converted to an offset the same way the Java code did.
func (s *Service) GetNext10Comments(ctx context.Context, order int, movieID uuid.UUID) ([]models.MovieComment, error) {
	offset := (order - 1) * 10
	return s.repo.GetNext10Comments(ctx, offset, movieID)
}

// PostComment mirrors MovieService.postComment — no transaction needed since
// it's a single INSERT here (Java's version only looked transactional
// because it re-saved the whole Movie aggregate to cascade one child row).
func (s *Service) PostComment(ctx context.Context, authorUsername, authorFullName, authorImgURL,
	commentText, createdAt, authorID, movieID string) error {

	id, err := uuid.Parse(movieID)
	if err != nil {
		return ErrMovieNotFound
	}

	movie, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if movie == nil {
		return ErrMovieNotFound
	}

	imgURL := &authorImgURL
	comment := &models.MovieComment{
		CommentText:    commentText,
		AuthorUsername: authorUsername,
		AuthorFullName: authorFullName,
		AuthorImgURL:   imgURL,
		AuthorID:       authorID,
		CreatedAt:      createdAt,
	}
	return s.repo.InsertComment(ctx, id, comment)
}

// DeleteMovieComment mirrors MovieService.deleteMovieComment, including its
// ownership check and its "reactions first, FK" ordering.
func (s *Service) DeleteMovieComment(ctx context.Context, commentID, movieID, requesterID string) error {
	cID, err := uuid.Parse(commentID)
	if err != nil {
		return ErrCommentNotFound
	}
	mID, err := uuid.Parse(movieID)
	if err != nil {
		return ErrMovieNotFound
	}

	owner, err := s.repo.getCommentOwner(ctx, cID)
	if err != nil {
		return err
	}
	// Mirrors Java's movie.getMovieComments().stream().filter(...).findFirst()
	// — a comment id that doesn't belong to this particular movie is treated
	// as "not found", same as one that doesn't exist at all.
	if owner == nil || owner.MovieID != mID {
		return ErrCommentNotFound
	}
	if owner.AuthorID != requesterID {
		return ErrCommentNotOwned
	}

	return s.repo.DeleteComment(ctx, cID)
}

// UpdateMovieComment mirrors MovieService.updateMovieComment.
func (s *Service) UpdateMovieComment(ctx context.Context, commentID, movieID, commentText, requesterID string) error {
	cID, err := uuid.Parse(commentID)
	if err != nil {
		return ErrCommentNotFound
	}
	mID, err := uuid.Parse(movieID)
	if err != nil {
		return ErrMovieNotFound
	}

	owner, err := s.repo.getCommentOwner(ctx, cID)
	if err != nil {
		return err
	}
	if owner == nil || owner.MovieID != mID {
		return ErrCommentNotFound
	}
	if owner.AuthorID != requesterID {
		return ErrCommentNotOwned
	}

	return s.repo.UpdateCommentText(ctx, cID, commentText)
}

// ReactToComment mirrors MovieService.reactToComment's toggle logic: same
// button again -> un-react, the other button -> switch, neither yet -> new row.
func (s *Service) ReactToComment(ctx context.Context, commentID, reactionType, userID, username, fullName, imgURL string) error {
	cID, err := uuid.Parse(commentID)
	if err != nil {
		return ErrCommentNotFound
	}

	requested := models.ReactionType(strings.ToUpper(reactionType))
	if requested != models.ReactionLike && requested != models.ReactionDislike {
		return errors.New("invalid reaction type: " + reactionType)
	}

	// The comment must exist — mirrors movieCommentRepository.findById(...).orElseThrow.
	owner, err := s.repo.getCommentOwner(ctx, cID)
	if err != nil {
		return err
	}
	if owner == nil {
		return ErrCommentNotFound
	}

	existing, err := s.repo.FindReactionByCommentAndUser(ctx, cID, userID)
	if err != nil {
		return err
	}

	if existing != nil {
		if existing.ReactionType == requested {
			return s.repo.DeleteReaction(ctx, existing.ID)
		}
		return s.repo.UpdateReactionType(ctx, existing.ID, requested)
	}

	imgURLPtr := &imgURL
	reaction := &models.CommentReaction{
		CommentID:    cID,
		UserID:       userID,
		Username:     username,
		FullName:     fullName,
		ImgURL:       imgURLPtr,
		ReactionType: requested,
		CreatedAt:    time.Now().UTC().Format(time.RFC3339Nano),
	}
	return s.repo.InsertReaction(ctx, reaction)
}

// GetReactionsForComments mirrors MovieService.getReactionsForComments.
func (s *Service) GetReactionsForComments(ctx context.Context, commentIDs []uuid.UUID) (map[string]models.CommentReactionsResponse, error) {
	result := make(map[string]models.CommentReactionsResponse, len(commentIDs))
	for _, id := range commentIDs {
		result[id.String()] = models.NewCommentReactionsResponse()
	}

	reactions, err := s.repo.FindReactionsByCommentIDs(ctx, commentIDs)
	if err != nil {
		return nil, err
	}

	for _, reaction := range reactions {
		key := reaction.CommentID.String()
		bucket, ok := result[key]
		if !ok {
			continue
		}
		reactor := models.ReactorDto{
			UserID:    reaction.UserID,
			Username:  reaction.Username,
			FullName:  reaction.FullName,
			ImgURL:    reaction.ImgURL,
			CreatedAt: reaction.CreatedAt,
		}
		if reaction.ReactionType == models.ReactionLike {
			bucket.Likes = append(bucket.Likes, reactor)
		} else {
			bucket.Dislikes = append(bucket.Dislikes, reactor)
		}
		result[key] = bucket
	}

	return result, nil
}

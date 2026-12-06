// Package models mirrors the Java entities/DTOs field-for-field, including
// their exact Jackson JSON property names (which don't always match the
// idiomatic Go name — e.g. Java's all-caps "TYPE" field), so every existing
// consumer (lumo-api-gateway, the Next.js frontend) keeps working unchanged
// against this Go rewrite.
package models

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// ImageType mirrors com.example.streammatemoviesvc.app.commonData.models.enums.ImageType.
type ImageType string

const (
	ImageTypeBackdrop ImageType = "BACKDROP"
	ImageTypePoster   ImageType = "POSTER"
)

// ReactionType mirrors .../feather/models/enums/ReactionType.
type ReactionType string

const (
	ReactionLike    ReactionType = "LIKE"
	ReactionDislike ReactionType = "DISLIKE"
)

// Actor mirrors commonData.models.entities.Actor. moviesParticipations is
// omitted entirely — the Java field carries @JsonBackReference, so Jackson
// never serializes it either (breaks the Actor<->Movie JSON cycle).
type Actor struct {
	ID                uuid.UUID `json:"id"`
	ImageURL          *string   `json:"imageURL"`
	Biography         *string   `json:"biography"`
	FacebookUsername  *string   `json:"facebookUsername"`
	InstagramUsername *string   `json:"instagramUsername"`
	TwitterUsername   *string   `json:"twitterUsername"`
	YoutubeChannel    *string   `json:"youtubeChannel"`
	ImdbID            *string   `json:"imdbId"`
	Birthday          *string   `json:"birthday"`
	KnownFor          *string   `json:"knownFor"`
	PlaceOfBirth      *string   `json:"placeOfBirth"`
	Gender            *string   `json:"gender"`
	Popularity        *string   `json:"popularity"`
	NameInRealLife    string    `json:"nameInRealLife"`
}

// HasImage: the actor has a profile picture. The owner doesn't want actors
// without one in the catalog at all (2026-12-06): they are never saved or
// linked, and movies-svc / series-svc delete leftovers at start
// (internal/actors PurgeWithoutImage).
func (a *Actor) HasImage() bool {
	return a != nil && a.ImageURL != nil && strings.TrimSpace(*a.ImageURL) != ""
}

// MovieImage mirrors feather.models.entities.MovieImage. The `movie` back
// reference (@JsonBackReference) is likewise omitted.
type MovieImage struct {
	ID        uuid.UUID `json:"id"`
	Version   int64     `json:"version"`
	ImageType ImageType `json:"imageType"`
	ImageURL  string    `json:"imageURL"`
}

// MovieComment mirrors feather.models.entities.MovieComment. `movie` (back
// reference) is omitted; `rating` is legacy/unused by every current caller
// but kept for wire compatibility with anything else reading this JSON.
type MovieComment struct {
	ID             uuid.UUID `json:"id"`
	Version        int64     `json:"version"`
	CommentText    string    `json:"commentText"`
	AuthorUsername string    `json:"authorUsername"`
	AuthorFullName string    `json:"authorFullName"`
	AuthorImgURL   *string   `json:"authorImgURL"`
	AuthorID       string    `json:"authorId"`
	Rating         *float64  `json:"rating"`
	CreatedAt      string    `json:"createdAt"`
}

// CommentReaction mirrors feather.models.entities.CommentReaction.
type CommentReaction struct {
	ID           uuid.UUID    `json:"id"`
	CommentID    uuid.UUID    `json:"-"`
	UserID       string       `json:"userId"`
	Username     string       `json:"username"`
	FullName     string       `json:"fullName"`
	ImgURL       *string      `json:"imgURL"`
	ReactionType ReactionType `json:"reactionType"`
	CreatedAt    string       `json:"createdAt"`
}

// Movie mirrors feather.models.entities.Movie plus its CinemaRecord base
// class fields, flattened — Jackson serializes inherited getters the same
// way as the subclass's own, so the JSON is flat too.
type Movie struct {
	ID      uuid.UUID `json:"id"`
	Version int64     `json:"version"`

	// CinemaRecord (base class) fields:
	Title            string    `json:"title"`
	PosterImgURL     string    `json:"posterImgURL"`
	SpecialText      *string   `json:"specialText"`
	TrailerURL       *string   `json:"trailerURL"`
	SearchTag        string    `json:"searchTag"`
	Genres           string    `json:"genres"`
	Description      *string   `json:"description"`
	ReleaseDate      *string   `json:"releaseDate"`
	TmdbRating       *string   `json:"tmdbRating"`
	BackgroundImgURL *string   `json:"backgroundImg_URL"`
	CreatedAt        time.Time `json:"createdAt"`

	CastList       []Actor        `json:"castList"`
	VideoURL       string         `json:"videoURL"`
	TmdbID         *string        `json:"tmdbId"`
	PlayersChecked bool           `json:"playersChecked"`
	ImagesList     []MovieImage   `json:"imagesList"`
	MovieComments  []MovieComment `json:"movieComments"`
	TrailerURLs    []string       `json:"trailerURLs"`
	// HasBgAudio: a Bulgarian dub plays somewhere (the details page's <title> says so).
	HasBgAudio bool `json:"hasBgAudio"`
}

// TrendingMovie mirrors feather.models.entities.TrendingMovie.
type TrendingMovie struct {
	ID      uuid.UUID `json:"id"`
	Version int64     `json:"version"`

	Title            string    `json:"title"`
	PosterImgURL     string    `json:"posterImgURL"`
	SpecialText      *string   `json:"specialText"`
	TrailerURL       *string   `json:"trailerURL"`
	SearchTag        string    `json:"searchTag"`
	Genres           string    `json:"genres"`
	Description      *string   `json:"description"`
	ReleaseDate      *string   `json:"releaseDate"`
	TmdbRating       *string   `json:"tmdbRating"`
	BackgroundImgURL *string   `json:"backgroundImg_URL"`
	CreatedAt        time.Time `json:"createdAt"`

	MovieID         string  `json:"movieId"`
	TrailerVideoURL string  `json:"trailerVideoURL"`
	LogoURL         *string `json:"logoURL"`
}

// CinemaRecordResponse mirrors feather.models.dtos.CinemaRecordResponse —
// the slim shape used by every list/search/discover endpoint. TmdbID is a
// deliberate addition over the Java DTO: the frontend used to derive a
// movie's id by parsing the trailing number off VideoURL, which breaks for
// any row where video_url is missing/blank. Records are being backfilled
// with a real tmdb_id column, so it's exposed here to let the frontend use
// it directly instead.
type CinemaRecordResponse struct {
	ID           uuid.UUID `json:"id"`
	Title        string    `json:"title"`
	PosterImgURL string    `json:"posterImgURL"`
	ReleaseDate  *string   `json:"releaseDate"`
	VideoURL     string    `json:"videoURL"`
	TmdbID       *string   `json:"tmdbId"`
	TmdbRating   *string   `json:"tmdbRating"`
	// Genres and SpecialText (the tagline) are shown on the website's list cards.
	Genres      *string `json:"genres"`
	SpecialText *string `json:"specialText"`
	// HasBgAudio drives the small "БГ аудио" badge on the list cards.
	HasBgAudio bool `json:"hasBgAudio"`
}

// SubtitleCandidate is the slim shape returned by
// GET /get50moviesWithoutSubtitles (and the recheck/backfill lists) — just
// enough for the subtitle-checking pipeline to look a movie up (by TmdbID,
// via POST /add-subtitles) without pulling the whole Movie row.
// OriginalTitle/OriginalLanguage come from title_facts (null until the
// translations sync has reached the title): for a non-English film the
// subtitle sites often only find it by its original title.
type SubtitleCandidate struct {
	TmdbID           string  `json:"tmdbId"`
	Title            string  `json:"title"`
	Year             string  `json:"year"`
	OriginalTitle    *string `json:"originalTitle"`
	OriginalLanguage *string `json:"originalLanguage"`
	// ReleaseDate is the full release_date ("" when missing) — the cursor
	// of GET /get-newest-movies-for-subtitle-fallback.
	ReleaseDate string `json:"releaseDate"`
}

// ActorLatestMovies mirrors feather.models.dtos.ActorLatestMovies — note the
// literal all-caps "TYPE" JSON key: Java's field is `private String TYPE`,
// and java.beans.Introspector.decapitalize() leaves an all-caps property
// name untouched, so Jackson emits "TYPE", not "type".
type ActorLatestMovies struct {
	TmdbID      string `json:"tmdbId"`
	VideoURL    string `json:"videoURL"`
	PosterURL   string `json:"posterURL"`
	Title       string `json:"title"`
	TmdbRating  string `json:"tmdbRating"`
	ReleaseDate string `json:"releaseDate"`
	Type        string `json:"TYPE"`
}

// ReactorDto mirrors feather.models.dtos.ReactorDto.
type ReactorDto struct {
	UserID    string  `json:"userId"`
	Username  string  `json:"username"`
	FullName  string  `json:"fullName"`
	ImgURL    *string `json:"imgURL"`
	CreatedAt string  `json:"createdAt"`
}

// CommentReactionsResponse mirrors feather.models.dtos.CommentReactionsResponse.
type CommentReactionsResponse struct {
	Likes    []ReactorDto `json:"likes"`
	Dislikes []ReactorDto `json:"dislikes"`
}

func NewCommentReactionsResponse() CommentReactionsResponse {
	return CommentReactionsResponse{Likes: []ReactorDto{}, Dislikes: []ReactorDto{}}
}

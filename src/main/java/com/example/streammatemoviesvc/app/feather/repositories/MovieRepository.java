package com.example.streammatemoviesvc.app.feather.repositories;

import com.example.streammatemoviesvc.app.feather.models.dtos.CustomMovie;
import com.example.streammatemoviesvc.app.feather.models.entities.Movie;
import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.data.jpa.repository.Query;
import org.springframework.data.repository.query.Param;
import org.springframework.stereotype.Repository;

import java.util.List;
import java.util.Optional;
import java.util.UUID;

@Repository
public interface MovieRepository extends JpaRepository<Movie, UUID> {

    @Query(value = "SELECT count(*) FROM movies WHERE title ILIKE CONCAT('%', :movieName, '%')", nativeQuery = true)
    long findMoviesCountByTitleOrSearchTagContainingIgnoreCase(@Param("movieName") String movieName);

    @Query(value = "SELECT id, title, poster_img_url, release_date, video_url, tmdb_rating FROM movies WHERE title ILIKE CONCAT('%', :movieName, '%')", nativeQuery = true)
    List<Object[]> findByTitleOrSearchTagContainingIgnoreCase(@Param("movieName") String movieName);

    @Query(value = "SELECT id, title, poster_img_url, release_date, video_url, tmdb_rating FROM movies ORDER BY created_at DESC LIMIT :size OFFSET :offset", nativeQuery = true)
    List<Object[]> getThirthyMoviesRawData(@Param("size") int size, @Param("offset") int offset);

    @Query(value = "SELECT id, title, poster_img_url, release_date, video_url, tmdb_rating FROM movies WHERE LOWER(genres) LIKE LOWER(CONCAT('%', :genre, '%')) ORDER BY created_at DESC LIMIT :size OFFSET :offset", nativeQuery = true)
    List<Object[]> findByGenreNextTwentyMovies(@Param("genre") String genre, @Param("size") int size, @Param("offset") int offset);

    @Query(value = "SELECT COUNT(*) FROM movies WHERE LOWER(genres) LIKE LOWER(CONCAT('%', :genre, '%'))", nativeQuery = true)
    long findMoviesCountByGenre(@Param("genre") String genre);

    // Combinable discovery filters (genre/year/actor) + selectable sort, all optional —
    // see DiscoverFilters on the frontend. tmdb_rating is stored as a String, hence the
    // NULLIF+CAST when sorting by it, or a plain string sort would order "10" before "9.1".
    @Query(value = "SELECT m.id, m.title, m.poster_img_url, m.release_date, m.video_url, m.tmdb_rating " +
            "FROM movies m " +
            "WHERE (:genre IS NULL OR LOWER(m.genres) LIKE LOWER(CONCAT('%', :genre, '%'))) " +
            "AND (:year IS NULL OR m.release_date LIKE CONCAT(:year, '%')) " +
            "AND (:actorName IS NULL OR EXISTS (" +
            "  SELECT 1 FROM movies_actors ma JOIN actors a ON a.id = ma.actor_id " +
            "  WHERE ma.movie_id = m.id AND LOWER(a.name_in_real_life) LIKE LOWER(CONCAT('%', :actorName, '%'))" +
            ")) " +
            "ORDER BY " +
            "  CASE WHEN :sort = 'top_rated' THEN CAST(NULLIF(m.tmdb_rating, '') AS DOUBLE PRECISION) END DESC NULLS LAST, " +
            "  CASE WHEN :sort = 'oldest' THEN m.release_date END ASC, " +
            "  CASE WHEN :sort = 'newest' OR :sort IS NULL THEN m.release_date END DESC, " +
            "  m.created_at DESC " +
            "LIMIT :size OFFSET :offset", nativeQuery = true)
    List<Object[]> discoverMovies(@Param("genre") String genre, @Param("year") String year,
                                   @Param("actorName") String actorName, @Param("sort") String sort,
                                   @Param("size") int size, @Param("offset") int offset);

    @Query(value = "SELECT COUNT(*) FROM movies m " +
            "WHERE (:genre IS NULL OR LOWER(m.genres) LIKE LOWER(CONCAT('%', :genre, '%'))) " +
            "AND (:year IS NULL OR m.release_date LIKE CONCAT(:year, '%')) " +
            "AND (:actorName IS NULL OR EXISTS (" +
            "  SELECT 1 FROM movies_actors ma JOIN actors a ON a.id = ma.actor_id " +
            "  WHERE ma.movie_id = m.id AND LOWER(a.name_in_real_life) LIKE LOWER(CONCAT('%', :actorName, '%'))" +
            "))", nativeQuery = true)
    long discoverMoviesCount(@Param("genre") String genre, @Param("year") String year, @Param("actorName") String actorName);

    @Query(value =
            "SELECT id, comment_text, author_username, author_full_name, author_img_url, " +
                    "author_id, rating, created_at " +
                    "FROM movies_comments " +
                    "WHERE movie_id = :currentCinemaRecordId " +
                    "ORDER BY created_at DESC " +
                    "LIMIT 10 OFFSET :offset",
            nativeQuery = true)
    List<Object[]> getNext10Comments(@Param("offset") int offset,
                                     @Param("currentCinemaRecordId") UUID currentCinemaRecordId);

    @Query(value = "SELECT * FROM movies WHERE video_url = :videoURL", nativeQuery = true)
    Optional<Movie> findByVideoURL(@Param("videoURL") String videoURL);

    @Query(value = "SELECT \n" +
            "m.video_url AS videoURL,\n" +
            "m.poster_img_url AS posterURL,\n" +
            "m.title AS title,\n" +
            "m.tmdb_rating AS tmdbRating,\n" +
            "m.release_date AS releaseDate\n" +
            "FROM movies m\n" +
            "JOIN movies_actors ma ON ma.movie_id = m.id\n" +
            "JOIN actors a ON ma.actor_id = a.id\n" +
            "WHERE a.imdb_id = :imdb_id;", nativeQuery = true)
    List<Object[]> findActorLatestMovies(@Param("imdb_id") String imdb_id);

    @Query(value = "SELECT id, title, poster_img_url, release_date, video_url, tmdb_rating FROM movies WHERE title ILIKE CONCAT('%', :searchTitle, '%') LIMIT 5", nativeQuery = true)
    List<Object[]> searchMoviesMatchingResults(@Param("searchTitle") String searchTitle);

    // Temp CODE: ---->>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>

    @Query(value = "SELECT id, title, video_url, trailer_url FROM movies\n" +
            "WHERE title = 'Trap House';", nativeQuery = true)
    List<CustomMovie> getAllMoviesWithVideoURLs();

    @Query(value = "SELECT * FROM movies\n" +
            "WHERE title LIKE '%Randy Orton%';", nativeQuery = true)
    List<Movie> getAllWWEMovies();


    @Query(value = "SELECT * FROM movies;", nativeQuery = true)
    List<Movie> getAllMovies();


    //---->>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>
}
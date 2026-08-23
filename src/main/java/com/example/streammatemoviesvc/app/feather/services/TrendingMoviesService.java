package com.example.streammatemoviesvc.app.feather.services;

import com.example.streammatemoviesvc.app.commonData.utils.UtilMethods;
import com.example.streammatemoviesvc.app.feather.models.entities.TrendingMovie;
import com.example.streammatemoviesvc.app.feather.repositories.MovieRepository;
import com.example.streammatemoviesvc.app.feather.repositories.TrendingMoviesRepository;
import com.google.gson.Gson;
import com.google.gson.JsonArray;
import com.google.gson.JsonElement;
import com.google.gson.JsonObject;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.stereotype.Service;

import java.io.IOException;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.time.Instant;
import java.time.LocalDate;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

@Service
public class TrendingMoviesService {

    private final HttpClient httpClient;
    private final String TMDB_BASE_URL = System.getenv("TMDB_BASE_URL");
    private final String TMDB_API_KEY = System.getenv("TMDB_API_KEY");

    private final TrendingMoviesRepository trendingMoviesRepository;
    private final MovieService movieService;
    private final GenerateMoviesService generateMoviesService;
    private final MovieRepository movieRepository;

    @Autowired
    public TrendingMoviesService(HttpClient httpClient,
                                 TrendingMoviesRepository trendingMoviesRepository,
                                 MovieService movieService, GenerateMoviesService generateMoviesService,
                                 MovieRepository movieRepository) {

        this.httpClient = httpClient;
        this.trendingMoviesRepository = trendingMoviesRepository;
        this.movieService = movieService;
        this.generateMoviesService = generateMoviesService;
        this.movieRepository = movieRepository;
    }

    // Deliberately NOT @Transactional: this method makes ~10+ sequential external
    // TMDB calls (and, per movie, a further synchronous catalog population call) that
    // can take well over a minute in total. Holding one DB transaction/connection
    // open for that whole span is what was starving the connection pool and causing
    // requests to fail partway through. Each write below (removeTrendingMovies(),
    // saveTrendingMovie()) commits on its own via Spring Data's repository methods.
    public void generateTrendingMovies() throws IOException, InterruptedException {
        removeTrendingMovies(); // this is first — commits immediately, see below.

        final String URL = TMDB_BASE_URL + "/3/trending/movie/day?api_key=" + TMDB_API_KEY;
        HttpRequest request = HttpRequest.newBuilder().uri(URI.create(URL)).build();
        HttpResponse<String> response = this.httpClient.send(request, HttpResponse.BodyHandlers.ofString());

        if (response.statusCode() == 200) {
            JsonObject jsonObject = new Gson().fromJson(response.body(), JsonObject.class);
            JsonArray results = jsonObject.get("results").getAsJsonArray();

            int count = 0;
            for (JsonElement currentMovie : results) {
                if (count >= 10) break; // само топ 10

                jsonObject = currentMovie.getAsJsonObject();

                String movieId = UtilMethods.getJsonValue(jsonObject, "id");
                String title = UtilMethods.getJsonValue(jsonObject, "title");
                String description = UtilMethods.getJsonValue(jsonObject, "overview");
                String releaseDate = UtilMethods.getJsonValue(jsonObject, "release_date");
                String backgroundIMG = UtilMethods.getJsonValue(jsonObject, "backdrop_path");
                String posterIMG = UtilMethods.getJsonValue(jsonObject, "poster_path");
                String movieRating = UtilMethods.getJsonValue(jsonObject, "vote_average");

                // Checks:
                if (posterIMG.trim().isEmpty()) continue;
                if (releaseDate.trim().isEmpty()) continue;
                if (LocalDate.parse(releaseDate).isAfter(LocalDate.now())) continue;
                if (LocalDate.parse(releaseDate).getYear() < 2000) continue;
                if (movieRating.equals("0.0")) continue;

                // A trending entry with no trailer has nothing to autoplay in the
                // homepage hero, so skip it before spending more TMDB calls on it —
                // this candidate doesn't count toward the top-10 cap either, so the
                // loop keeps looking further down the trending list for one that does.
                String trailerURL = getTrailerURL(movieId, title);
                if (trailerURL.trim().isEmpty()) continue;

                Map<String, String> genresAndTagline = getGenresAndTagline(movieId);
                String logoURL = getLogo(movieId, title);
                String genres = genresAndTagline.get("genres");
                String tagline = genresAndTagline.get("tagline");

                // Create Trending Movie:
                TrendingMovie movie = new TrendingMovie();
                movie.setMovieId(movieId);
                movie.setTitle(title);
                movie.setDescription(description);
                movie.setReleaseDate(releaseDate);
                movie.setBackgroundImg_URL(backgroundIMG);
                movie.setPosterImgURL(posterIMG);
                movie.setTmdbRating(movieRating);
                movie.setTrailerVideoURL(trailerURL);
                movie.setTrailerURL(trailerURL);
                movie.setCreatedAt(Instant.now());
                movie.setLogoURL(logoURL);
                movie.setGenres(genres);
                movie.setSpecialText(tagline);
                movie.setSearchTag(title);

                // Save Trending Movie:
                saveTrendingMovie(movie);

                count++;
            }
        }
    }

    public void saveTrendingMovie(TrendingMovie movie) {
        if (trendingMoviesRepository.findByMovieId(movie.getMovieId()).isPresent()) return;

        String videoURL = "https://vidsrc.icu/embed/movie/" + movie.getMovieId();

        // Populate the main catalog synchronously, by exact TMDB id, so we know
        // right after this call returns whether it actually succeeded — no more
        // firing a background thread and guessing with a fixed sleep, which is
        // what was silently dropping trending movies whenever the population
        // hadn't finished in time.
        if (movieRepository.findByVideoURL(videoURL).isEmpty()) {
            generateMoviesService.searchForMovieById(movie.getMovieId());
        }

        // Only list it as trending once it's confirmed present in the catalog —
        // otherwise clicking it from the homepage would 404. A movie can
        // legitimately fail to qualify here (missing cast/images/genres on TMDB),
        // in which case it's correctly skipped rather than force-saved.
        if (movieRepository.findByVideoURL(videoURL).isPresent()) {
            trendingMoviesRepository.save(movie);
        }
    }

    public Map<String, String> getGenresAndTagline(final String movieId) throws IOException, InterruptedException {
        final Map<String, String> genresAndTagline = new HashMap<>();
        genresAndTagline.put("genres", "");
        genresAndTagline.put("tagline", "");

        final String detailsUrl = TMDB_BASE_URL + "/3/movie/" + movieId + "?api_key=" + TMDB_API_KEY + "&language=en-US";
        HttpRequest request = HttpRequest.newBuilder().uri(URI.create(detailsUrl)).build();
        HttpResponse<String> response = this.httpClient.send(request, HttpResponse.BodyHandlers.ofString());

        if (response.statusCode() == 200) {
            JsonObject json = new Gson().fromJson(response.body(), JsonObject.class);

            // Tagline
            String tagline = UtilMethods.getJsonValue(json, "tagline");

            // Genres
            JsonArray genresArray = json.getAsJsonArray("genres");
            StringBuilder genres = new StringBuilder();
            for (JsonElement g : genresArray) {
                JsonObject genreObj = g.getAsJsonObject();
                if (genres.length() > 0) genres.append(", ");
                genres.append(UtilMethods.getJsonValue(genreObj, "name"));
            }

            genresAndTagline.put("genres", genres.toString());
            genresAndTagline.put("tagline", tagline);

            return genresAndTagline;
        }

        return genresAndTagline;
    }

    public String getLogo(final String movieId, final String title) throws IOException, InterruptedException {
        // --- Вземаме Логото: ---
        String imagesUrl = TMDB_BASE_URL + "/3/movie/" + movieId + "/images?api_key=" + TMDB_API_KEY;
        HttpRequest imagesRequest = HttpRequest.newBuilder().uri(URI.create(imagesUrl)).build();
        HttpResponse<String> imagesResponse = this.httpClient.send(imagesRequest, HttpResponse.BodyHandlers.ofString());

        String titleLogo = "";
        if (imagesResponse.statusCode() == 200) {
            JsonObject imagesJson = new Gson().fromJson(imagesResponse.body(), JsonObject.class);
            JsonArray logos = imagesJson.getAsJsonArray("logos");

            for (JsonElement logoElem : logos) {
                JsonObject logoObj = logoElem.getAsJsonObject();
                String iso = UtilMethods.getJsonValue(logoObj, "iso_639_1");
                String filePath = UtilMethods.getJsonValue(logoObj, "file_path");

                if ("en".equalsIgnoreCase(iso) && filePath != null && !filePath.isEmpty()) {
                    titleLogo = "https://image.tmdb.org/t/p/original" + filePath;
                    break; // взимаме първото английско лого
                }
            }
        }

        System.out.println(title + " - Title Logo: " + titleLogo);
        return titleLogo;
    }

    public String getTrailerURL(final String movieId, final String title) throws IOException, InterruptedException {
        // --- Вземаме трейлъра: ---
        String trailerUrl = TMDB_BASE_URL + "/3/movie/" + movieId + "/videos?api_key=" + TMDB_API_KEY + "&language=en-US";
        HttpRequest trailerRequest = HttpRequest.newBuilder().uri(URI.create(trailerUrl)).build();
        HttpResponse<String> trailerResponse = this.httpClient.send(trailerRequest, HttpResponse.BodyHandlers.ofString());

        String youtubeLink = "";
        if (trailerResponse.statusCode() == 200) {
            JsonObject trailerJson = new Gson().fromJson(trailerResponse.body(), JsonObject.class);
            JsonArray videos = trailerJson.get("results").getAsJsonArray();

            for (JsonElement videoElem : videos) {
                JsonObject videoObj = videoElem.getAsJsonObject();
                String type = UtilMethods.getJsonValue(videoObj, "type");
                String site = UtilMethods.getJsonValue(videoObj, "site");
                String key = UtilMethods.getJsonValue(videoObj, "key");

                if ("Trailer".equalsIgnoreCase(type) && "YouTube".equalsIgnoreCase(site)) {
                    youtubeLink = "https://www.youtube.com/watch?v=" + key;
                    break;
                }
            }
        }

        System.out.println(title + " - Trailer: " + youtubeLink);
        return youtubeLink;
    }

    public List<TrendingMovie> getTrendingMovies() {
        return trendingMoviesRepository.get10TrendingMovies();
    }

    public void removeTrendingMovies() {
        // JpaRepository.deleteAll() runs (and commits) in its own transaction, so
        // this is already visible to the very next query — no artificial sleep needed.
        trendingMoviesRepository.deleteAll();
    }
}

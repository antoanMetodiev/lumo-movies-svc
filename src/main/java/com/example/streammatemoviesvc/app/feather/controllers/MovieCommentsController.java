package com.example.streammatemoviesvc.app.feather.controllers;

import com.example.streammatemoviesvc.app.feather.models.dtos.CommentReactionsResponse;
import com.example.streammatemoviesvc.app.feather.models.entities.MovieComment;
import com.example.streammatemoviesvc.app.feather.services.MovieService;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.web.bind.annotation.*;

import java.util.Arrays;
import java.util.List;
import java.util.Map;
import java.util.UUID;

/**
 * Reading comments is public; posting/updating/deleting requires a verified
 * Clerk session — see SecurityConfig.PROTECTED_PATHS and
 * GatewayAuthenticationFilter. X-Clerk-User-Id is the gateway's already-verified
 * caller identity, never anything the client body could spoof.
 */
@RestController
public class MovieCommentsController {

    private final MovieService movieService;

    @Autowired
    public MovieCommentsController(MovieService movieService) {
        this.movieService = movieService;
    }

    @DeleteMapping("/delete-movie-comment")
    public void deleteMovieComment(@RequestParam String commentId,
                                   @RequestParam String movieId,
                                   @RequestHeader("X-Clerk-User-Id") String requesterId) {

        this.movieService.deleteMovieComment(commentId, movieId, requesterId);
    }

    @PutMapping("/update-movie-comment")
    public void updateMovieComment(@RequestParam String commentId,
                                   @RequestParam String movieId,
                                   @RequestParam String commentText,
                                   @RequestHeader("X-Clerk-User-Id") String requesterId) {

        this.movieService.updateMovieComment(commentId, movieId, commentText, requesterId);
    }

    @GetMapping("/get-next-10-movie-comments")
    public List<MovieComment> getNext10Comments(@RequestParam int order,
                                                @RequestParam String currentCinemaRecordId) {

        return this.movieService.getNext10Comments(order, UUID.fromString(currentCinemaRecordId));
    }

    @PostMapping("/post-movie-comment")
    public void postComment(@RequestParam String authorUsername,
                            @RequestParam String authorFullName,
                            @RequestParam String authorImgURL,
                            @RequestParam String commentText,
                            @RequestParam String createdAt,
                            @RequestParam String movieId,
                            @RequestHeader("X-Clerk-User-Id") String authorId) {

        this.movieService.postComment(authorUsername, authorFullName, authorImgURL, commentText, createdAt, authorId, movieId);
    }

    @PutMapping("/react-movie-comment")
    public void reactToMovieComment(@RequestParam String commentId,
                                    @RequestParam String reactionType,
                                    @RequestParam String authorUsername,
                                    @RequestParam String authorFullName,
                                    @RequestParam String authorImgURL,
                                    @RequestHeader("X-Clerk-User-Id") String requesterId) {

        this.movieService.reactToComment(commentId, reactionType, requesterId, authorUsername, authorFullName, authorImgURL);
    }

    @GetMapping("/get-movie-comments-reactions")
    public Map<String, CommentReactionsResponse> getMovieCommentsReactions(@RequestParam String commentIds) {
        List<UUID> ids = Arrays.stream(commentIds.split(","))
                .map(String::trim)
                .filter(id -> !id.isEmpty())
                .map(UUID::fromString)
                .toList();

        return this.movieService.getReactionsForComments(ids);
    }
}

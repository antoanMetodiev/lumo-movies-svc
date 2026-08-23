package com.example.streammatemoviesvc.app.feather.repositories;

import com.example.streammatemoviesvc.app.feather.models.entities.CommentReaction;
import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.stereotype.Repository;

import java.util.List;
import java.util.Optional;
import java.util.UUID;

@Repository
public interface MovieCommentReactionRepository extends JpaRepository<CommentReaction, UUID> {

    Optional<CommentReaction> findByComment_IdAndUserId(UUID commentId, String userId);

    List<CommentReaction> findByComment_IdIn(List<UUID> commentIds);

    void deleteByComment_Id(UUID commentId);
}

package com.agentplatform.admin.repository;

import com.agentplatform.admin.entity.KbDocumentEntity;
import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.data.jpa.repository.Query;
import org.springframework.data.repository.query.Param;
import org.springframework.transaction.annotation.Transactional;

import java.util.List;
import java.util.Optional;

public interface KbDocumentRepository extends JpaRepository<KbDocumentEntity, Long> {
    List<KbDocumentEntity> findByKbIdOrderByIdAsc(Long kbId);

    Optional<KbDocumentEntity> findByKbIdAndExternalId(Long kbId, String externalId);

    Optional<KbDocumentEntity> findByIdAndKbId(Long id, Long kbId);

    @Transactional
    @Query(value = """
            INSERT INTO kb_documents(kb_id, title, source, external_id, status)
            VALUES (:kbId, :title, :source, :externalId, 'pending')
            ON CONFLICT (kb_id, external_id) WHERE external_id IS NOT NULL AND external_id <> ''
            DO UPDATE SET title = EXCLUDED.title, source = EXCLUDED.source, status = 'pending'
            RETURNING *
            """, nativeQuery = true)
    KbDocumentEntity upsertPending(@Param("kbId") Long kbId, @Param("title") String title,
                                   @Param("source") String source, @Param("externalId") String externalId);
}

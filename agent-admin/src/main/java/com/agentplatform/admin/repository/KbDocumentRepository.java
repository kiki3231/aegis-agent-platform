package com.agentplatform.admin.repository;

import com.agentplatform.admin.entity.KbDocumentEntity;
import org.springframework.data.jpa.repository.JpaRepository;

import java.util.List;
import java.util.Optional;

public interface KbDocumentRepository extends JpaRepository<KbDocumentEntity, Long> {
    List<KbDocumentEntity> findByKbIdOrderByIdAsc(Long kbId);

    Optional<KbDocumentEntity> findByKbIdAndExternalId(Long kbId, String externalId);

    Optional<KbDocumentEntity> findByIdAndKbId(Long id, Long kbId);
}

package com.agentplatform.admin.repository;

import com.agentplatform.admin.entity.ToolEntity;
import org.springframework.data.jpa.repository.JpaRepository;

import java.util.Optional;

public interface ToolRepository extends JpaRepository<ToolEntity, Long> {
    Optional<ToolEntity> findByName(String name);
}

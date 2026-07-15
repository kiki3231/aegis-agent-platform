package com.agentplatform.admin.repository;

import com.agentplatform.admin.entity.AgentVersionEntity;
import org.springframework.data.jpa.repository.JpaRepository;

import java.util.List;
import java.util.Optional;

public interface AgentVersionRepository extends JpaRepository<AgentVersionEntity, Long> {
    List<AgentVersionEntity> findByAgentIdOrderByVersionDesc(Long agentId);
    Optional<AgentVersionEntity> findByAgentIdAndVersion(Long agentId, Integer version);
    Optional<AgentVersionEntity> findByAgentIdAndStatus(Long agentId, String status);
    Optional<AgentVersionEntity> findTopByAgentIdOrderByVersionDesc(Long agentId);
}

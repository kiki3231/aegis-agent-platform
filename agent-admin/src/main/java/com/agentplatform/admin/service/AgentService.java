package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.CreateAgentRequest;
import com.agentplatform.admin.dto.UpdateAgentRequest;
import com.agentplatform.admin.entity.AgentEntity;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.repository.AgentRepository;
import com.agentplatform.admin.repository.AgentVersionRepository;
import org.springframework.http.HttpStatus;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.web.server.ResponseStatusException;

import java.util.List;

@Service
public class AgentService {

    private final AgentRepository agentRepo;
    private final AgentVersionRepository versionRepo;

    public AgentService(AgentRepository agentRepo, AgentVersionRepository versionRepo) {
        this.agentRepo = agentRepo;
        this.versionRepo = versionRepo;
    }

    public List<AgentEntity> listAgents() {
        return agentRepo.findAll();
    }

    public AgentEntity getAgent(Long id) {
        return agentRepo.findById(id)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "Agent 不存在"));
    }

    @Transactional
    public AgentEntity createAgent(CreateAgentRequest req) {
        if (agentRepo.findByName(req.getName()).isPresent()) {
            throw new ResponseStatusException(HttpStatus.CONFLICT, "Agent 名称已存在");
        }
        AgentEntity agent = new AgentEntity();
        agent.setName(req.getName());
        agentRepo.save(agent);

        AgentVersionEntity v = newVersionFromCreate(agent.getId(), 1, req);
        versionRepo.save(v);
        return agent;
    }

    @Transactional
    public AgentVersionEntity createVersion(Long agentId, UpdateAgentRequest req) {
        getAgent(agentId);
        AgentVersionEntity latest = versionRepo.findTopByAgentIdOrderByVersionDesc(agentId)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "无版本记录"));
        AgentVersionEntity v = copyFromLatest(latest, latest.getVersion() + 1, req);
        return versionRepo.save(v);
    }

    @Transactional
    public AgentVersionEntity publish(Long agentId, Integer version) {
        getAgent(agentId);
        AgentVersionEntity target = versionRepo.findByAgentIdAndVersion(agentId, version)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "版本不存在"));

        versionRepo.findByAgentIdAndStatus(agentId, "published").ifPresent(p -> {
            p.setStatus("archived");
            versionRepo.save(p);
        });
        target.setStatus("published");
        return versionRepo.save(target);
    }

    public AgentVersionEntity getPublishedVersion(Long agentId) {
        return versionRepo.findByAgentIdAndStatus(agentId, "published")
                .or(() -> versionRepo.findTopByAgentIdOrderByVersionDesc(agentId))
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "无可用版本"));
    }

    public List<AgentVersionEntity> listVersions(Long agentId) {
        getAgent(agentId);
        return versionRepo.findByAgentIdOrderByVersionDesc(agentId);
    }

    private AgentVersionEntity newVersionFromCreate(Long agentId, int version, CreateAgentRequest req) {
        AgentVersionEntity v = new AgentVersionEntity();
        v.setAgentId(agentId);
        v.setVersion(version);
        v.setSystemPrompt(req.getSystemPrompt() != null ? req.getSystemPrompt() : "");
        v.setModel(req.getModel() != null ? req.getModel() : "deepseek-chat");
        v.setTemperature(req.getTemperature() != null ? req.getTemperature() : 0.7);
        v.setToolIds(req.getToolIds() != null ? req.getToolIds() : new Long[]{1L, 2L});
        v.setKbIds(req.getKbIds() != null ? req.getKbIds() : new Long[0]);
        v.setMcpServers(req.getMcpServers() != null ? req.getMcpServers() : new String[0]);
        v.setMode(req.getMode() != null ? req.getMode() : "single");
        v.setMaxIterations(req.getMaxIterations() != null ? req.getMaxIterations() : 10);
        v.setStatus("draft");
        return v;
    }

    private AgentVersionEntity copyFromLatest(AgentVersionEntity latest, int version, UpdateAgentRequest req) {
        AgentVersionEntity v = new AgentVersionEntity();
        v.setAgentId(latest.getAgentId());
        v.setVersion(version);
        v.setSystemPrompt(req.getSystemPrompt() != null ? req.getSystemPrompt() : latest.getSystemPrompt());
        v.setModel(req.getModel() != null ? req.getModel() : latest.getModel());
        v.setTemperature(req.getTemperature() != null ? req.getTemperature() : latest.getTemperature());
        v.setToolIds(req.getToolIds() != null ? req.getToolIds() : latest.getToolIds());
        v.setKbIds(req.getKbIds() != null ? req.getKbIds() : latest.getKbIds());
        v.setMcpServers(req.getMcpServers() != null ? req.getMcpServers() : latest.getMcpServers());
        v.setMode(req.getMode() != null ? req.getMode() : latest.getMode());
        v.setMaxIterations(req.getMaxIterations() != null ? req.getMaxIterations() : latest.getMaxIterations());
        v.setWorkers(latest.getWorkers());
        v.setStatus("draft");
        return v;
    }
}

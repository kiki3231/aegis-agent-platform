package com.agentplatform.admin.controller;

import com.agentplatform.admin.dto.CreateAgentRequest;
import com.agentplatform.admin.dto.UpdateAgentRequest;
import com.agentplatform.admin.entity.AgentEntity;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.service.AgentService;
import org.springframework.web.bind.annotation.*;
import org.springframework.http.HttpStatus;
import org.springframework.web.server.ResponseStatusException;

import java.util.List;
import java.util.Map;

@RestController
@RequestMapping("/api/v1/agents")
public class AgentController {

    private final AgentService agentService;

    public AgentController(AgentService agentService) {
        this.agentService = agentService;
    }

    @GetMapping
    public List<AgentEntity> list() {
        return agentService.listAgents();
    }

    @GetMapping("/{id}")
    public AgentEntity get(@PathVariable Long id) {
        return agentService.getAgent(id);
    }

    @PostMapping
    public AgentEntity create(@RequestBody CreateAgentRequest req) {
        return agentService.createAgent(req);
    }

    @PutMapping("/{id}")
    public AgentVersionEntity update(@PathVariable Long id, @RequestBody UpdateAgentRequest req) {
        return agentService.createVersion(id, req);
    }

    @GetMapping("/{id}/versions")
    public List<AgentVersionEntity> versions(@PathVariable Long id) {
        return agentService.listVersions(id);
    }

    @PostMapping("/{id}/publish")
    public AgentVersionEntity publish(@PathVariable Long id, @RequestBody Map<String, Integer> body) {
        Integer version = body.get("version");
        if (version == null || version <= 0) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "version 必须为正整数");
        }
        return agentService.publish(id, version);
    }
}

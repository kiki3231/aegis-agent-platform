package com.agentplatform.admin.controller;

import com.agentplatform.admin.dto.UpsertMcpServerRequest;
import com.agentplatform.admin.entity.McpServerEntity;
import com.agentplatform.admin.service.McpServerService;
import org.springframework.web.bind.annotation.*;

import java.util.List;

@RestController
@RequestMapping("/api/v1/mcp-servers")
public class McpServerController {

    private final McpServerService mcpServerService;

    public McpServerController(McpServerService mcpServerService) {
        this.mcpServerService = mcpServerService;
    }

    @GetMapping
    public List<McpServerEntity> list() {
        return mcpServerService.list();
    }

    @PostMapping
    public McpServerEntity upsert(@RequestBody UpsertMcpServerRequest req) {
        return mcpServerService.upsert(req);
    }

    @DeleteMapping("/{name}")
    public void delete(@PathVariable String name) {
        mcpServerService.delete(name);
    }
}

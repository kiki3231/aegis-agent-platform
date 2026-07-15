package com.agentplatform.admin.controller;

import com.agentplatform.admin.dto.RegisterToolRequest;
import com.agentplatform.admin.entity.ToolEntity;
import com.agentplatform.admin.service.ToolRegistryService;
import org.springframework.web.bind.annotation.*;

import java.util.List;

@RestController
@RequestMapping("/api/v1/tools")
public class ToolController {

    private final ToolRegistryService toolRegistryService;

    public ToolController(ToolRegistryService toolRegistryService) {
        this.toolRegistryService = toolRegistryService;
    }

    @GetMapping
    public List<ToolEntity> list() {
        return toolRegistryService.list();
    }

    @PostMapping
    public ToolEntity register(@RequestBody RegisterToolRequest req) {
        return toolRegistryService.register(req);
    }
}

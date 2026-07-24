package com.agentplatform.admin.service;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.springframework.web.server.ResponseStatusException;

import static org.junit.jupiter.api.Assertions.*;

class WorkerSnapshotSupportTest {

    private final ObjectMapper mapper = new ObjectMapper();

    @Test
    void freezeRequiresNameAndDefinition() {
        assertThrows(ResponseStatusException.class,
                () -> WorkerSnapshotSupport.freeze(mapper, "[{\"description\":\"x\"}]"));
        assertThrows(ResponseStatusException.class,
                () -> WorkerSnapshotSupport.freeze(mapper, "[{\"name\":\"w\"}]"));
    }

    @Test
    void freezeStripsNestedWorkersAndForcesSingle() throws Exception {
        String raw = """
                [{
                  "name": "math",
                  "description": "calc",
                  "agent_id": "9",
                  "agent_version": 2,
                  "definition": {
                    "system_prompt": "you are math",
                    "model": "m",
                    "mode": "supervisor",
                    "max_iterations": 4,
                    "tool_ids": [1],
                    "workers": [{"name":"nested","definition":{"system_prompt":"no"}}]
                  }
                }]
                """;
        String frozen = WorkerSnapshotSupport.freeze(mapper, raw);
        JsonNode arr = mapper.readTree(frozen);
        assertEquals(1, arr.size());
        JsonNode w = arr.get(0);
        assertEquals("math", w.get("name").asText());
        assertEquals("9", w.get("agent_id").asText());
        assertEquals(2, w.get("agent_version").asInt());
        JsonNode def = w.get("definition");
        assertEquals("single", def.get("mode").asText());
        assertEquals(0, def.get("workers").size());
        assertEquals("you are math", def.get("system_prompt").asText());
        assertEquals(4, def.get("max_iterations").asInt());
    }

    @Test
    void toJsonEmptyWorkers() {
        assertEquals("[]", WorkerSnapshotSupport.toJson(mapper, null));
    }
}

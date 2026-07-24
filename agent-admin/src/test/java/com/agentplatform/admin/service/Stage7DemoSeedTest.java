package com.agentplatform.admin.service;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.*;

/**
 * 与 data/seed-stage7-supervisor.sql 中 Supervisor workers 快照同构的冻结校验。
 */
class Stage7DemoSeedTest {

    private final ObjectMapper mapper = new ObjectMapper();

    @Test
    void freezeOpsAssistantWorkers() throws Exception {
        String raw = """
                [
                  {
                    "agent_id": "10",
                    "agent_version": 1,
                    "name": "log_analyst",
                    "description": "分析日志与指标",
                    "definition": {
                      "system_prompt": "日志分析",
                      "model": "deepseek-chat",
                      "temperature": 0.3,
                      "tool_ids": [1, 2],
                      "mode": "supervisor",
                      "max_iterations": 6,
                      "workers": [{"name":"nested","definition":{"system_prompt":"no"}}]
                    }
                  },
                  {
                    "agent_id": "11",
                    "agent_version": 1,
                    "name": "incident_suggester",
                    "description": "处置建议",
                    "definition": {
                      "system_prompt": "处置",
                      "model": "deepseek-chat",
                      "tool_ids": [],
                      "mode": "single",
                      "max_iterations": 4,
                      "workers": []
                    }
                  }
                ]
                """;
        String frozen = WorkerSnapshotSupport.freeze(mapper, raw);
        JsonNode arr = mapper.readTree(frozen);
        assertEquals(2, arr.size());
        assertEquals("log_analyst", arr.get(0).get("name").asText());
        assertEquals("single", arr.get(0).get("definition").get("mode").asText());
        assertEquals(0, arr.get(0).get("definition").get("workers").size());
        assertEquals("incident_suggester", arr.get(1).get("name").asText());
    }

    @Test
    void freezeCompetitorResearchWorkers() throws Exception {
        String raw = """
                [
                  {
                    "agent_id": "13",
                    "agent_version": 1,
                    "name": "fetcher",
                    "description": "抓取",
                    "definition": {
                      "system_prompt": "抓取",
                      "tool_ids": [2],
                      "mode": "single",
                      "max_iterations": 5,
                      "workers": []
                    }
                  },
                  {
                    "agent_id": "15",
                    "agent_version": 1,
                    "name": "writer",
                    "description": "撰写",
                    "definition": {
                      "system_prompt": "撰写",
                      "tool_ids": [],
                      "mode": "single",
                      "max_iterations": 4,
                      "workers": []
                    }
                  }
                ]
                """;
        String frozen = WorkerSnapshotSupport.freeze(mapper, raw);
        JsonNode arr = mapper.readTree(frozen);
        assertEquals(2, arr.size());
        assertEquals("fetcher", arr.get(0).get("name").asText());
        assertEquals("writer", arr.get(1).get("name").asText());
        assertEquals("single", arr.get(0).get("definition").get("mode").asText());
    }
}

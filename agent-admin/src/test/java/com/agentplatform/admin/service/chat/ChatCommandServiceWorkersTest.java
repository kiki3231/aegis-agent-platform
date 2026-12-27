package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.grpc.WorkerRef;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.AgentService;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.mock;

class ChatCommandServiceWorkersTest {

    private ChatCommandService newSvc() {
        return new ChatCommandService(
                mock(SessionRepository.class),
                mock(MessageRepository.class),
                mock(AgentService.class),
                null,
                new ObjectMapper(),
                120,
                mock(java.util.concurrent.ScheduledExecutorService.class)
        );
    }

    @Test
    void parseWorkersEmbedsDefinitionAndForcesSingle() {
        ChatCommandService svc = newSvc();
        String json = """
                [{
                  "name": "researcher",
                  "description": "竞品调研",
                  "agent_id": "3",
                  "agent_version": 1,
                  "definition": {
                    "system_prompt": "research",
                    "model": "deepseek-chat",
                    "temperature": 0.2,
                    "tool_ids": [1, 2],
                    "kb_ids": [7],
                    "mode": "supervisor",
                    "max_iterations": 6,
                    "workers": [{"name":"should-ignore"}]
                  }
                }]
                """;
        List<WorkerRef> workers = svc.parseWorkers(json);
        assertEquals(1, workers.size());
        WorkerRef w = workers.get(0);
        assertEquals("researcher", w.getName());
        assertEquals("竞品调研", w.getDescription());
        assertEquals("3", w.getAgentId());
        assertEquals(1, w.getAgentVersion());
        assertTrue(w.hasDefinition());
        assertEquals("research", w.getDefinition().getSystemPrompt());
        assertEquals("single", w.getDefinition().getMode());
        assertEquals(6, w.getDefinition().getMaxIterations());
        assertEquals(2, w.getDefinition().getToolIdsCount());
        assertEquals(1, w.getDefinition().getKbIdsCount());
        assertEquals(0, w.getDefinition().getWorkersCount());
    }

    @Test
    void parseWorkersBlankOrInvalid() {
        ChatCommandService svc = newSvc();
        assertTrue(svc.parseWorkers(null).isEmpty());
        assertTrue(svc.parseWorkers("").isEmpty());
        assertTrue(svc.parseWorkers("{}").isEmpty());
        assertTrue(svc.parseWorkers("not-json").isEmpty());
    }
}

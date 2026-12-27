package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.grpc.HistoryMessage;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.AgentService;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.util.ArrayList;
import java.util.List;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.when;

@ExtendWith(MockitoExtension.class)
class ChatCommandServiceHistoryTest {

    @Mock
    SessionRepository sessionRepo;
    @Mock
    MessageRepository messageRepo;
    @Mock
    AgentService agentService;

    private ChatCommandService svc;
    private final List<MessageEntity> stored = new ArrayList<>();

    @BeforeEach
    void setUp() {
        svc = new ChatCommandService(sessionRepo, messageRepo, agentService, null, new ObjectMapper(), 120, org.mockito.Mockito.mock(java.util.concurrent.ScheduledExecutorService.class));
        when(messageRepo.save(any(MessageEntity.class))).thenAnswer(inv -> {
            MessageEntity m = inv.getArgument(0);
            m.setId((long) stored.size() + 1);
            stored.add(copy(m));
            return m;
        });
        when(messageRepo.findBySessionIdOrderByIdAsc("sess-tools")).thenAnswer(inv -> List.copyOf(stored));
    }

    @Test
    void twoToolRoundsReplayFullToolSequence() {
        persistUser("请检索后计算");
        persistToolCall("c1", "rag_search", "{\"query\":\"lease\"}");
        persistToolResult("c1", "rag_search", "{\"hits\":[{\"title\":\"lease\"}]}");
        persistToolCall("c2", "calculator", "{\"expr\":\"2+2\"}");
        persistToolResult("c2", "calculator", "4");
        svc.saveAssistant("sess-tools", "结论：4", "trace-1");
        persistUser("再问一轮"); // 当前轮 user，buildHistory 应剥掉

        List<HistoryMessage> history = svc.buildHistory("sess-tools");
        assertEquals(6, history.size(), history.toString());

        HistoryMessage a1 = history.get(1);
        assertEquals("assistant", a1.getRole());
        assertTrue(a1.getToolCallsJson().contains("c1"));
        assertTrue(a1.getToolCallsJson().contains("rag_search"));

        HistoryMessage t1 = history.get(2);
        assertEquals("tool", t1.getRole());
        assertEquals("c1", t1.getToolCallId());
        assertTrue(t1.getContent().contains("lease"));

        HistoryMessage a2 = history.get(3);
        assertEquals("assistant", a2.getRole());
        assertTrue(a2.getToolCallsJson().contains("c2"));
        assertTrue(a2.getToolCallsJson().contains("calculator"));

        HistoryMessage t2 = history.get(4);
        assertEquals("tool", t2.getRole());
        assertEquals("c2", t2.getToolCallId());
        assertEquals("4", t2.getContent());

        HistoryMessage finalAns = history.get(5);
        assertEquals("assistant", finalAns.getRole());
        assertEquals("结论：4", finalAns.getContent());
        assertTrue(finalAns.getToolCallsJson().isEmpty());
    }

    @Test
    void concurrentToolCallsMergeIntoOneAssistantMessage() {
        persistUser("并行两工具");
        persistToolCall("c1", "calculator", "{\"expr\":\"1\"}");
        persistToolCall("c2", "calculator", "{\"expr\":\"2\"}");
        persistToolResult("c1", "calculator", "1");
        persistToolResult("c2", "calculator", "2");

        List<HistoryMessage> history = svc.buildHistory("sess-tools");
        assertEquals(4, history.size());
        HistoryMessage assistant = history.get(1);
        assertEquals("assistant", assistant.getRole());
        assertTrue(assistant.getToolCallsJson().contains("c1"));
        assertTrue(assistant.getToolCallsJson().contains("c2"));
        assertEquals("c1", history.get(2).getToolCallId());
        assertEquals("c2", history.get(3).getToolCallId());
    }

    private void persistUser(String text) {
        MessageEntity m = new MessageEntity();
        m.setSessionId("sess-tools");
        m.setRole("user");
        m.setContent(text);
        messageRepo.save(m);
    }

    private void persistToolCall(String callId, String tool, String argsJson) {
        AgentEvent event = AgentEvent.newBuilder()
                .setType(AgentEvent.EventType.TOOL_CALL)
                .setData("{\"call_id\":\"" + callId + "\",\"tool\":\"" + tool + "\",\"arguments\":" + argsJson + "}")
                .build();
        svc.persistReactEvent("sess-tools", event, "trace-1");
    }

    private void persistToolResult(String callId, String tool, String result) {
        String escaped = result.replace("\"", "\\\"");
        AgentEvent event = AgentEvent.newBuilder()
                .setType(AgentEvent.EventType.TOOL_RESULT)
                .setData("{\"call_id\":\"" + callId + "\",\"tool\":\"" + tool + "\",\"result\":\"" + escaped + "\",\"error\":\"\",\"duration_ms\":1}")
                .build();
        svc.persistReactEvent("sess-tools", event, "trace-1");
    }

    private static MessageEntity copy(MessageEntity src) {
        MessageEntity m = new MessageEntity();
        m.setId(src.getId());
        m.setSessionId(src.getSessionId());
        m.setRole(src.getRole());
        m.setContent(src.getContent());
        m.setToolCalls(src.getToolCalls());
        m.setToolResults(src.getToolResults());
        m.setTraceId(src.getTraceId());
        return m;
    }
}

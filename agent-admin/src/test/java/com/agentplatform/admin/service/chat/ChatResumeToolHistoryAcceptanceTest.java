package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.grpc.HistoryMessage;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.service.ChatBridgeService;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import java.util.*;
import java.util.concurrent.*;
import java.util.function.Consumer;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

class ChatResumeToolHistoryAcceptanceTest {
    @Test
    void replayedResultMustClosePreviouslyPersistedToolCallBeforeNextTurn() throws Exception {
        MessageRepository messages = mock(MessageRepository.class);
        List<MessageEntity> transcript = new ArrayList<>();
        Set<String> materialized = new HashSet<>();
        MessageEntity question = new MessageEntity();
        question.setSessionId("resume-tools"); question.setRole("user"); question.setContent("look up the price");
        transcript.add(question);
        when(messages.save(any(MessageEntity.class))).thenAnswer(inv -> {
            MessageEntity m = inv.getArgument(0); transcript.add(m); return m;
        });
        when(messages.findBySessionIdOrderByIdAsc("resume-tools")).thenAnswer(inv -> new ArrayList<>(transcript));
        when(messages.insertAssistantIfAbsent(anyString(), anyString(), anyString(), anyString())).thenAnswer(inv -> {
            if (!materialized.add(inv.getArgument(3))) return 0;
            MessageEntity m = new MessageEntity(); m.setSessionId(inv.getArgument(0));
            m.setRole("assistant"); m.setContent(inv.getArgument(1)); m.setCompletionKey(inv.getArgument(3));
            transcript.add(m); return 1;
        });
        when(messages.insertEventIfAbsent(anyString(), anyString(), anyString(), nullable(String.class),
                nullable(String.class), anyString(), anyString())).thenAnswer(inv -> {
            if (!materialized.add(inv.getArgument(6))) return 0;
            MessageEntity m = new MessageEntity(); m.setSessionId(inv.getArgument(0)); m.setRole(inv.getArgument(1));
            m.setContent(inv.getArgument(2)); m.setToolCalls(inv.getArgument(3)); m.setToolResults(inv.getArgument(4));
            m.setTraceId(inv.getArgument(5)); m.setCompletionKey(inv.getArgument(6)); transcript.add(m); return 1;
        });
        ChatCommandService commands = spy(new ChatCommandService(null, messages, null, null,
                new ObjectMapper(), 120, mock(ScheduledExecutorService.class)));
        ChatCommandService.SessionLease lease = mock(ChatCommandService.SessionLease.class);
        doReturn(lease).when(commands).acquireSession(any(), any(), anyBoolean(), any());
        AgentRequest grpcRequest = AgentRequest.newBuilder().setAgentId("1").setRequestId("request-tools")
                .setSessionId("resume-tools").setResumeFromSeq(1).build();
        doReturn(new ChatCommandService.PreparedChat("resume-tools", "key", "token", "resume-trace", true,
                grpcRequest)).when(commands).prepare(any(), any(), any());
        // The first Admin durably materialized seq 1, then disconnected before receiving seq 2.
        commands.persistReactEvent("resume-tools", AgentEvent.newBuilder().setType(AgentEvent.EventType.TOOL_CALL)
                .setEventSeq(1).setData("{\"call_id\":\"price-call\",\"tool\":\"lookup\",\"arguments\":{}}").build(), "first-trace");
        ChatGrpcClient grpc = mock(ChatGrpcClient.class);
        doAnswer(inv -> {
            Consumer<AgentEvent> event = inv.getArgument(4);
            if (event != null) event.accept(AgentEvent.newBuilder().setType(AgentEvent.EventType.TOOL_RESULT)
                    .setEventSeq(2).setData("{\"call_id\":\"price-call\",\"result\":\"price=42\"}").build());
            Consumer<String> done = inv.getArgument(5); done.accept("the price is 42"); return null;
        }).when(grpc).streamChatAsync(any(), any(), any(), any(), any(), any(), any());
        ExecutorService executor = mock(ExecutorService.class);
        doAnswer(inv -> { ((Runnable)inv.getArgument(0)).run(); return null; }).when(executor).execute(any());
        ChatBridgeService bridge = new ChatBridgeService(commands, grpc, mock(ChatSseRelay.class), executor, 1);
        ChatRequest request = new ChatRequest(); request.setAgentId(1L); request.setSessionId("resume-tools"); request.setResumeFromSeq(1L);
        bridge.chat(request);
        bridge.chat(request);
        MessageEntity nextQuestion = new MessageEntity(); nextQuestion.setRole("user"); nextQuestion.setContent("what was the observation?");
        transcript.add(nextQuestion);
        List<HistoryMessage> history = commands.buildHistory("resume-tools");
        System.out.println("ACTUAL_NEXT_TURN_HISTORY=" + history);
        Set<String> outstanding = new LinkedHashSet<>();
        ObjectMapper mapper = new ObjectMapper();
        for (HistoryMessage message : history) {
            if (!"tool".equals(message.getRole())) {
                assertTrue(outstanding.isEmpty(), "next-turn history advances to " + message.getRole()
                        + " with missing tool results " + outstanding + "; history=" + history);
            }
            if (!message.getToolCallsJson().isBlank()) {
                for (var call : mapper.readTree(message.getToolCallsJson())) outstanding.add(call.path("id").asText());
            }
            if ("tool".equals(message.getRole())) assertTrue(outstanding.remove(message.getToolCallId()));
        }
        assertTrue(outstanding.isEmpty(), "unclosed calls=" + outstanding);
        assertEquals(1, history.stream().filter(m -> "tool".equals(m.getRole()) && m.getContent().contains("price=42")).count());
        assertEquals(1, history.stream().filter(m -> "assistant".equals(m.getRole()) && m.getContent().equals("the price is 42")).count());
    }
}

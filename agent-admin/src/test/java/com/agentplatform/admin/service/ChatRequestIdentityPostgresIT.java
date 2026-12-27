package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.entity.SessionEntity;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.fasterxml.jackson.databind.ObjectMapper;
import jakarta.persistence.EntityManagerFactory;
import org.junit.jupiter.api.*;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;
import org.springframework.context.annotation.*;
import org.springframework.data.jpa.repository.support.JpaRepositoryFactoryBean;
import org.springframework.data.redis.core.StringRedisTemplate;
import org.springframework.data.redis.core.ValueOperations;
import org.springframework.jdbc.datasource.DriverManagerDataSource;
import org.springframework.orm.jpa.*;
import org.springframework.orm.jpa.persistenceunit.PersistenceManagedTypes;
import org.springframework.orm.jpa.vendor.HibernateJpaVendorAdapter;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.annotation.EnableTransactionManagement;

import javax.sql.DataSource;
import java.lang.reflect.InvocationTargetException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.*;
import java.util.concurrent.*;
import java.util.concurrent.ScheduledExecutorService;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

@TestInstance(TestInstance.Lifecycle.PER_CLASS)
@Timeout(45)
class ChatRequestIdentityPostgresIT {
    private final String schema = "request_identity_it_" + UUID.randomUUID().toString().replace("-", "");
    private AnnotationConfigApplicationContext context;
    private DataSource dataSource;
    private MessageRepository messages;
    private String url;
    private String user;
    private String password;

    @BeforeAll
    void initializeIsolatedSchema() throws Exception {
        url = System.getProperty("aegis.test.jdbc-url");
        if (url == null || url.isBlank()) throw new IllegalStateException("explicit isolated PostgreSQL URL required");
        user = System.getProperty("aegis.test.db-user", "verify");
        password = System.getProperty("aegis.test.db-password", "aegis-local-verification");
        try (var connection = java.sql.DriverManager.getConnection(url, user, password); var statement = connection.createStatement()) {
            statement.execute("CREATE SCHEMA " + schema);
        }
        dataSource = new DriverManagerDataSource(url + (url.contains("?") ? "&" : "?") + "currentSchema=" + schema, user, password);
        context = new AnnotationConfigApplicationContext();
        context.registerBean(DataSource.class, () -> dataSource);
        context.register(JpaConfig.class);
        context.refresh();
        messages = context.getBean(MessageRepository.class);
        execute("ALTER TABLE messages ADD COLUMN IF NOT EXISTS completion_key VARCHAR(192)");
        execute("ALTER TABLE messages ALTER COLUMN created_at SET DEFAULT now()");
        execute("CREATE UNIQUE INDEX IF NOT EXISTS uq_request_message_key ON messages(session_id,completion_key) WHERE completion_key IS NOT NULL");
        execute("CREATE TABLE agent_runs(id VARCHAR(64) PRIMARY KEY,request_id VARCHAR(128) UNIQUE,session_id VARCHAR(64),agent_id VARCHAR(64),status VARCHAR(32),trace_id VARCHAR(64),user_message TEXT)");
        execute(migration());
    }

    @AfterAll
    void removeIsolatedSchema() throws Exception {
        if (context != null) context.close();
        if (url != null) try (var connection = java.sql.DriverManager.getConnection(url, user, password); var statement = connection.createStatement()) {
            statement.execute("DROP SCHEMA IF EXISTS " + schema + " CASCADE");
        }
    }

    @ParameterizedTest
    @ValueSource(strings = {"NO_RUN", "RUNNING", "SUCCEEDED", "FAILED"})
    void retryWithZeroCutoffKeepsOneOriginalUserTurn(String status) throws Exception {
        String session = id();
        String requestId = id();
        var commands = commands();
        var request = request(session, requestId);
        var first = prepare(commands, request);
        if (!status.equals("NO_RUN")) seedRun(session, requestId, first.traceId(), status);

        var second = prepare(commands, request);

        var transcript = messages.findBySessionIdOrderByIdAsc(session);
        assertEquals(1, transcript.size(), "same request must not append another user turn for " + status);
        assertEquals("user", transcript.get(0).getRole());
        assertEquals("original question", transcript.get(0).getContent());
        assertEquals(first.traceId(), second.traceId(), "retry must keep the original trace anchor");
    }

    @Test
    void requestBoundToAnotherSessionIsRejectedBeforeAppendingUser() throws Exception {
        String originalSession = id();
        String targetSession = id();
        String requestId = id();
        seedRun(originalSession, requestId, id(), "SUCCEEDED");

        var failure = assertThrows(ChatCommandService.ChatCommandException.class,
                () -> prepare(commands(), request(targetSession, requestId)),
                () -> "user rows after conflicting request=" + messages.findBySessionIdOrderByIdAsc(targetSession).size());

        assertEquals("REQUEST_CONFLICT", failure.getCode());
        assertTrue(messages.findBySessionIdOrderByIdAsc(targetSession).isEmpty());
    }

    @Test
    void requestBoundToAnotherAgentIsRejectedBeforeAppendingUser() throws Exception {
        String session = id();
        String requestId = id();
        seedRun(session, requestId, id(), "FAILED");
        execute("UPDATE agent_runs SET agent_id='2' WHERE request_id='" + requestId + "'");
        var failure = assertThrows(ChatCommandService.ChatCommandException.class,
                () -> prepare(commands(), request(session, requestId)));
        assertEquals("REQUEST_CONFLICT", failure.getCode());
        assertTrue(messages.findBySessionIdOrderByIdAsc(session).isEmpty());
    }

    @Test
    void existingRunIdCannotCreateAUserForAnotherRequest() throws Exception {
        String session = id();
        String runId = seedRun(session, id(), id(), "FAILED");
        var request = request(session, id()); request.setRunId(runId);
        var failure = assertThrows(ChatCommandService.ChatCommandException.class,
                () -> prepare(commands(), request),
                () -> "user rows after conflicting run=" + messages.findBySessionIdOrderByIdAsc(session).size());
        assertEquals("REQUEST_CONFLICT", failure.getCode());
        assertTrue(messages.findBySessionIdOrderByIdAsc(session).isEmpty());
    }

    @Test
    void existingRequestKeepsFirstWinsWhenTheExplicitRunIdDiffers() throws Exception {
        String session = id();
        String requestId = id();
        String originalTrace = id();
        String authoritativeRun = seedRun(session, requestId, originalTrace, "SUCCEEDED");
        String suppliedRun = seedRun(id(), id(), id(), "FAILED");
        var request = request(session, requestId); request.setRunId(suppliedRun); request.setMessage("changed retry");
        var prepared = prepare(commands(), request);
        assertNotEquals(authoritativeRun, suppliedRun);
        assertEquals(suppliedRun, prepared.request().getRunId(), "preserve the field forwarded to Engine");
        assertEquals(requestId, prepared.request().getRequestId());
        assertEquals("original question", prepared.request().getUserMessage());
        assertEquals(originalTrace, prepared.traceId());
        assertTrue(messages.findBySessionIdOrderByIdAsc(session).isEmpty());
    }

    @Test
    void retryKeepsTheFirstTextAndTraceIncludingPositiveCutoff() throws Exception {
        String session = id();
        var request = request(session, id());
        var commands = commands();
        var first = prepare(commands, request);
        request.setMessage("changed retry text");
        var retry = prepare(commands, request);
        request.setResumeFromSeq(3L);
        var resume = prepare(commands, request);
        assertEquals("original question", retry.request().getUserMessage());
        assertEquals("original question", resume.request().getUserMessage());
        assertEquals(first.traceId(), retry.traceId());
        assertEquals(first.traceId(), resume.traceId());
        assertEquals(1, messages.findBySessionIdOrderByIdAsc(session).size());
    }

    @Test
    void concurrentFirstEntryKeepsOneTextAndTraceBeforeEngineCreatesRun() throws Exception {
        String session = id();
        String requestId = id();
        var commands = commands();
        var executor = Executors.newFixedThreadPool(6);
        try {
            var start = new CountDownLatch(1);
            List<Future<ChatCommandService.PreparedChat>> results = new ArrayList<>();
            for (int i = 0; i < 6; i++) {
                int attempt = i;
                results.add(executor.submit(() -> {
                    start.await();
                    var request = request(session, requestId); request.setMessage("first writer " + attempt);
                    return prepare(commands, request);
                }));
            }
            start.countDown();
            Set<String> texts = new HashSet<>();
            Set<String> traces = new HashSet<>();
            for (var result : results) { var prepared = result.get(10, TimeUnit.SECONDS); texts.add(prepared.request().getUserMessage()); traces.add(prepared.traceId()); }
            assertEquals(1, texts.size());
            assertEquals(1, traces.size());
            assertEquals(1, messages.findBySessionIdOrderByIdAsc(session).size());
        } finally { executor.shutdownNow(); }
    }

    @Test
    void concurrentDifferentSessionsCanReserveOnlyOneGlobalRequest() throws Exception {
        String requestId = id();
        var commands = commands();
        var executor = Executors.newFixedThreadPool(6);
        try {
            var start = new CountDownLatch(1);
            List<Future<Boolean>> results = new ArrayList<>();
            List<String> sessions = new ArrayList<>();
            for (int i = 0; i < 6; i++) {
                String session = id(); sessions.add(session);
                results.add(executor.submit(() -> {
                    start.await();
                    try { prepare(commands, request(session, requestId)); return true; }
                    catch (ChatCommandService.ChatCommandException conflict) { assertEquals("REQUEST_CONFLICT", conflict.getCode()); return false; }
                }));
            }
            start.countDown();
            int accepted = 0;
            for (var result : results) if (result.get(10, TimeUnit.SECONDS)) accepted++;
            assertEquals(1, accepted);
            assertEquals(1, sessions.stream().mapToInt(session -> messages.findBySessionIdOrderByIdAsc(session).size()).sum());
        } finally { executor.shutdownNow(); }
    }

    @Test
    void maximumLengthRequestKeyAndPositiveFirstCutoffKeepTheirIdentity() throws Exception {
        String session = id();
        String requestId = "r".repeat(128);
        var request = request(session, requestId); request.setResumeFromSeq(4L);
        var commands = commands();
        var first = prepare(commands, request);
        request.setResumeFromSeq(0L);
        var retry = prepare(commands, request);
        var transcript = messages.findBySessionIdOrderByIdAsc(session);
        assertEquals(1, transcript.size());
        assertEquals(requestId, transcript.get(0).getRequestKey());
        assertEquals(first.traceId(), retry.traceId());
    }

    @Test
    void nextTurnHistoryContainsOneOriginalQuestionAfterZeroCutoffReplay() throws Exception {
        String session = id();
        String requestId = id();
        var commands = commands();
        var request = request(session, requestId);
        var first = prepare(commands, request);
        String runId = seedRun(session, requestId, first.traceId(), "SUCCEEDED");
        messages.insertAssistantIfAbsent(session, "answer", first.traceId(), "run:" + runId);
        prepare(commands, request);
        var nextRequest = request(session, id()); nextRequest.setMessage("follow-up");
        var next = prepare(commands, nextRequest);
        assertEquals(List.of("user", "assistant"), next.request().getHistoryList().stream().map(com.agentplatform.admin.grpc.HistoryMessage::getRole).toList());
        assertEquals("original question", next.request().getHistory(0).getContent());
        assertEquals("answer", next.request().getHistory(1).getContent());
        assertEquals(3, messages.findBySessionIdOrderByIdAsc(session).size());
    }

    @Test
    void globalRequestReservationCannotMoveToAnotherSessionBeforeRunExists() throws Exception {
        String firstSession = id();
        String secondSession = id();
        String requestId = id();
        var commands = commands();
        prepare(commands, request(firstSession, requestId));
        var failure = assertThrows(ChatCommandService.ChatCommandException.class,
                () -> prepare(commands, request(secondSession, requestId)));
        assertEquals("REQUEST_CONFLICT", failure.getCode());
        assertEquals(1, messages.findBySessionIdOrderByIdAsc(firstSession).size());
        assertTrue(messages.findBySessionIdOrderByIdAsc(secondSession).isEmpty());
    }

    @Test
    void identicalTextFromDifferentRequestsKeepsBothUserTurns() throws Exception {
        String session = id();
        var commands = commands();
        prepare(commands, request(session, id()));
        prepare(commands, request(session, id()));
        var transcript = messages.findBySessionIdOrderByIdAsc(session);
        assertEquals(2, transcript.size());
        assertEquals(2, transcript.stream().map(MessageEntity::getRequestKey).distinct().count());
    }

    @Test
    void legacyRunRetryDoesNotAppendOrRewriteUnknownOldUser() throws Exception {
        String session = id();
        String requestId = id();
        var legacy = new MessageEntity(); legacy.setSessionId(session); legacy.setRole("user"); legacy.setContent("original question");
        long legacyId = messages.save(legacy).getId();
        String originalTrace = id();
        seedRun(session, requestId, originalTrace, "FAILED");
        var request = request(session, requestId); request.setMessage("changed retry");
        var retry = prepare(commands(), request);
        assertEquals(1, messages.findBySessionIdOrderByIdAsc(session).size());
        assertEquals(legacyId, messages.findBySessionIdOrderByIdAsc(session).get(0).getId());
        assertNull(messages.findById(legacyId).orElseThrow().getCompletionKey());
        assertNull(messages.findById(legacyId).orElseThrow().getRequestKey());
        assertNull(messages.findById(legacyId).orElseThrow().getTraceId());
        assertEquals("original question", retry.request().getUserMessage());
        assertEquals(originalTrace, retry.traceId());
    }

    @Test
    void legacyRunWithoutTraceKeepsItsAuthoritativeEmptyTrace() throws Exception {
        String session = id();
        String requestId = id();
        seedRun(session, requestId, "", "FAILED");
        var commands = commands();
        assertEquals("", prepare(commands, request(session, requestId)).traceId());
        assertEquals("", prepare(commands, request(session, requestId)).traceId());
        assertTrue(messages.findBySessionIdOrderByIdAsc(session).isEmpty());
    }

    @Test
    void retryWithoutReturnedSessionDoesNotInferOrMoveTheOriginalSession() throws Exception {
        String requestId = id();
        var request = request(null, requestId);
        var commands = commands();
        var first = prepare(commands, request);
        var failure = assertThrows(ChatCommandService.ChatCommandException.class, () -> prepare(commands, request));
        assertEquals("REQUEST_CONFLICT", failure.getCode());
        assertNull(request.getSessionId());
        assertEquals(1, messages.findBySessionIdOrderByIdAsc(first.sessionId()).size());
        assertEquals(1, messages.findAll().stream().filter(m -> requestId.equals(m.getRequestKey())).count());
    }

    @Test
    void migrationCanRepeatAndPreservesAmbiguousAndUnmappedOldUsers() throws Exception {
        String session = id();
        String uniqueRequest = id();
        String uniqueTrace = id();
        seedRun(session, uniqueRequest, uniqueTrace, "FAILED");
        var unique = legacyUser(session, uniqueTrace);
        String duplicateRequest = id();
        String duplicateTrace = id();
        seedRun(session, duplicateRequest, duplicateTrace, "SUCCEEDED");
        var duplicate1 = legacyUser(session, duplicateTrace);
        var duplicate2 = legacyUser(session, duplicateTrace);
        var unknown = legacyUser(session, null);
        execute(migration());
        execute(migration());
        assertEquals(4, messages.findBySessionIdOrderByIdAsc(session).size());
        assertEquals(uniqueRequest, messages.findById(unique.getId()).orElseThrow().getRequestKey());
        for (var old : List.of(duplicate1, duplicate2, unknown)) assertNull(messages.findById(old.getId()).orElseThrow().getRequestKey());
    }

    @Test
    void migrations007Through009UpgradeOldColumnsAndCanAllRepeat() throws Exception {
        String legacySchema = schema + "_legacy";
        execute("CREATE SCHEMA " + legacySchema);
        try (var connection = dataSource.getConnection(); var statement = connection.createStatement()) {
            statement.execute("SET search_path TO " + legacySchema);
            statement.execute("CREATE TABLE messages(id BIGSERIAL PRIMARY KEY,session_id VARCHAR(64),role VARCHAR(16),content TEXT,trace_id VARCHAR(64),tool_calls JSONB,tool_results JSONB)");
            statement.execute("CREATE TABLE agent_runs(id VARCHAR(64),request_id VARCHAR(128),session_id VARCHAR(64),trace_id VARCHAR(64),status VARCHAR(32))");
            statement.execute("CREATE TABLE run_events(run_id VARCHAR(64),event_seq BIGINT,event_type VARCHAR(32),data JSONB,agent_name VARCHAR(128))");
            statement.execute("INSERT INTO agent_runs VALUES('old-run','old-request','old-session','old-trace','SUCCEEDED')");
            statement.execute("INSERT INTO messages(session_id,role,content,trace_id) VALUES('old-session','user','question','old-trace'),('old-session','assistant','answer','old-trace'),('old-session','user','unmapped',NULL)");
            statement.execute("INSERT INTO messages(session_id,role,content,trace_id,tool_calls) VALUES('old-session','assistant','','old-trace','[{\"id\":\"old-call\"}]')");
            statement.execute("INSERT INTO run_events VALUES('old-run',1,'tool_call','{\"call_id\":\"old-call\"}','')");
            for (int repeat = 0; repeat < 2; repeat++) for (String name : List.of("007_message_completions.sql", "008_tool_event_materialization.sql", "009_user_request_identity.sql")) {
                statement.execute(Files.readString(Path.of(System.getProperty("basedir"), "..", "data", "migrations", name)));
            }
            try (var rows = statement.executeQuery("SELECT COUNT(*),COUNT(request_key),COUNT(completion_key),MIN(request_key) FROM messages")) {
                assertTrue(rows.next()); assertEquals(4, rows.getInt(1)); assertEquals(1, rows.getInt(2)); assertEquals(2, rows.getInt(3)); assertEquals("old-request", rows.getString(4));
            }
            try (var rows = statement.executeQuery("INSERT INTO messages(session_id,role,content,trace_id,request_key) VALUES('other-session','user','changed','changed','old-request') ON CONFLICT(request_key) WHERE role='user' AND request_key IS NOT NULL DO UPDATE SET request_key=EXCLUDED.request_key WHERE messages.session_id=EXCLUDED.session_id RETURNING id")) {
                assertFalse(rows.next());
            }
        } finally { execute("DROP SCHEMA IF EXISTS " + legacySchema + " CASCADE"); }
    }

    @Test
    void allFreshInitializationScriptsCreateIndependentGlobalUserIdentity() throws Exception {
        int index = 0;
        for (String script : List.of("data/init-core.sql", "data/init.sql", "deploy/init.sql")) {
            String freshSchema = schema + "_fresh_" + index++;
            execute("CREATE SCHEMA " + freshSchema);
            try (var connection = dataSource.getConnection(); var statement = connection.createStatement()) {
                statement.execute("SET search_path TO " + freshSchema);
                statement.execute("CREATE TABLE sessions(id VARCHAR(64) PRIMARY KEY)");
                String sql = Files.readString(Path.of(System.getProperty("basedir"), "..", script));
                statement.execute(sql.substring(sql.indexOf("CREATE TABLE IF NOT EXISTS messages ("), sql.indexOf("-- ============ 知识库")));
                statement.execute("INSERT INTO sessions VALUES('first-session'),('second-session')");
                statement.execute("INSERT INTO messages(session_id,role,content,trace_id,request_key) VALUES('first-session','user','original','original-trace','same-request')");
                try (var rows = statement.executeQuery("INSERT INTO messages(session_id,role,content,trace_id,request_key) VALUES('second-session','user','changed','changed-trace','same-request') ON CONFLICT(request_key) WHERE role='user' AND request_key IS NOT NULL DO UPDATE SET request_key=EXCLUDED.request_key WHERE messages.session_id=EXCLUDED.session_id RETURNING id")) {
                    assertFalse(rows.next(), script);
                }
                try (var rows = statement.executeQuery("SELECT COUNT(*),MIN(content),MIN(trace_id) FROM messages")) {
                    assertTrue(rows.next()); assertEquals(1, rows.getInt(1), script);
                    assertEquals("original", rows.getString(2)); assertEquals("original-trace", rows.getString(3));
                }
            } finally { execute("DROP SCHEMA IF EXISTS " + freshSchema + " CASCADE"); }
        }
    }

    private MessageEntity legacyUser(String session, String trace) {
        var user = new MessageEntity(); user.setSessionId(session); user.setRole("user"); user.setContent("original question"); user.setTraceId(trace);
        return messages.save(user);
    }

    private static String migration() throws Exception {
        Path path = Path.of(System.getProperty("basedir"), "..", "data", "migrations", "009_user_request_identity.sql");
        return Files.readString(path);
    }

    @SuppressWarnings("unchecked")
    private ChatCommandService commands() throws Exception {
        SessionRepository sessions = mock(SessionRepository.class);
        when(sessions.existsById(anyString())).thenReturn(true);
        when(sessions.findById(anyString())).thenAnswer(invocation -> {
            var session = new SessionEntity();
            session.setId(invocation.getArgument(0)); session.setAgentId(1L); session.setAgentVersion(1); session.setUserId("alice");
            return Optional.of(session);
        });
        AgentService agents = mock(AgentService.class);
        var version = new AgentVersionEntity(); version.setVersion(1);
        when(agents.getPublishedVersion(1L)).thenReturn(version);
        StringRedisTemplate redis = mock(StringRedisTemplate.class);
        ValueOperations<String, String> values = mock(ValueOperations.class);
        when(redis.opsForValue()).thenReturn(values);
        when(values.setIfAbsent(anyString(), anyString(), any(Duration.class))).thenReturn(true);
        var constructor = ChatCommandService.class.getConstructors()[0];
        if (constructor.getParameterCount() == 6) {
            return (ChatCommandService) constructor.newInstance(sessions, messages, agents, redis, new ObjectMapper(), 120L);
        }
        return (ChatCommandService) constructor.newInstance(sessions, messages, agents, redis, new ObjectMapper(), 120L,
                mock(ScheduledExecutorService.class));
    }

    private static ChatCommandService.PreparedChat prepare(ChatCommandService commands, ChatRequest request) throws Exception {
        Object lease = null;
        try {
            var method = Arrays.stream(ChatCommandService.class.getMethods()).filter(m -> m.getName().equals("prepare")).findFirst().orElseThrow();
            if (method.getParameterCount() == 1) return (ChatCommandService.PreparedChat) method.invoke(commands, request);
            lease = ChatCommandService.class.getMethod("acquireSession", ChatRequest.class, String.class, boolean.class, Runnable.class)
                    .invoke(commands, request, "alice", false, (Runnable) () -> {});
            return (ChatCommandService.PreparedChat) method.invoke(commands, request, "alice", lease);
        } catch (InvocationTargetException failure) {
            if (failure.getCause() instanceof RuntimeException cause) throw cause;
            throw failure;
        } finally {
            if (lease instanceof AutoCloseable closeable) closeable.close();
        }
    }

    private static ChatRequest request(String session, String requestId) {
        var request = new ChatRequest(); request.setAgentId(1L); request.setSessionId(session);
        request.setRequestId(requestId); request.setMessage("original question"); request.setResumeFromSeq(0L);
        return request;
    }

    private String seedRun(String session, String requestId, String trace, String status) throws Exception {
        String runId = id();
        try (var connection = dataSource.getConnection(); var statement = connection.prepareStatement("INSERT INTO agent_runs VALUES(?,?,?,?,?,?,?)")) {
            statement.setString(1, runId); statement.setString(2, requestId); statement.setString(3, session); statement.setString(4, "1");
            statement.setString(5, status); statement.setString(6, trace); statement.setString(7, "original question"); statement.executeUpdate();
        }
        return runId;
    }

    private void execute(String sql) throws Exception {
        try (var connection = dataSource.getConnection(); var statement = connection.createStatement()) { statement.execute(sql); }
    }

    private static String id() { return UUID.randomUUID().toString().replace("-", ""); }

    @Configuration
    @EnableTransactionManagement
    static class JpaConfig {
        @Bean LocalContainerEntityManagerFactoryBean entityManagerFactory(DataSource dataSource) {
            var factory = new LocalContainerEntityManagerFactoryBean();
            factory.setDataSource(dataSource); factory.setJpaVendorAdapter(new HibernateJpaVendorAdapter());
            factory.setManagedTypes(PersistenceManagedTypes.of(MessageEntity.class.getName()));
            factory.setJpaPropertyMap(Map.of("hibernate.hbm2ddl.auto", "create-drop"));
            return factory;
        }
        @Bean PlatformTransactionManager transactionManager(EntityManagerFactory factory) { return new JpaTransactionManager(factory); }
        @Bean JpaRepositoryFactoryBean<MessageRepository, MessageEntity, Long> messageRepository(EntityManagerFactory factory) {
            var bean = new JpaRepositoryFactoryBean<MessageRepository, MessageEntity, Long>(MessageRepository.class);
            bean.setEntityManager(SharedEntityManagerCreator.createSharedEntityManager(factory)); return bean;
        }
    }
}

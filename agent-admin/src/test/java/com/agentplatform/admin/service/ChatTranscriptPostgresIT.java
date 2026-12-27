package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.grpc.Context;
import jakarta.persistence.EntityManagerFactory;
import org.junit.jupiter.api.*;
import org.springframework.context.annotation.*;
import org.springframework.data.jpa.repository.support.JpaRepositoryFactoryBean;
import org.springframework.jdbc.datasource.DriverManagerDataSource;
import org.springframework.orm.jpa.*;
import org.springframework.orm.jpa.persistenceunit.PersistenceManagedTypes;
import org.springframework.orm.jpa.vendor.HibernateJpaVendorAdapter;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.annotation.EnableTransactionManagement;

import javax.sql.DataSource;
import java.sql.DriverManager;
import java.util.*;
import java.util.concurrent.*;
import java.util.function.Consumer;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

@TestInstance(TestInstance.Lifecycle.PER_CLASS)
@Timeout(45)
class ChatTranscriptPostgresIT {
    private final String schema = "transcript_it_" + UUID.randomUUID().toString().replace("-", "");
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
        try (var connection = DriverManager.getConnection(url, user, password); var statement = connection.createStatement()) {
            statement.execute("CREATE SCHEMA " + schema);
        }
        dataSource = new DriverManagerDataSource(url + (url.contains("?") ? "&" : "?") + "currentSchema=" + schema, user, password);
        context = new AnnotationConfigApplicationContext();
        context.registerBean(DataSource.class, () -> dataSource);
        context.register(JpaConfig.class);
        context.refresh();
        messages = context.getBean(MessageRepository.class);
        execute("CREATE TABLE agent_runs(id VARCHAR(64) PRIMARY KEY,request_id VARCHAR(128),session_id VARCHAR(64),agent_id VARCHAR(64),status VARCHAR(32))");
        execute("CREATE TABLE run_events(run_id VARCHAR(64),event_seq BIGINT,event_type VARCHAR(32),data JSONB,agent_name VARCHAR(128) DEFAULT '')");
    }

    @AfterAll
    void removeIsolatedSchema() throws Exception {
        if (context != null) context.close();
        if (url != null) try (var connection = DriverManager.getConnection(url, user, password); var statement = connection.createStatement()) {
            statement.execute("DROP SCHEMA IF EXISTS " + schema + " CASCADE");
        }
    }

    @Test
    void firstRecoveredDeliveryIsMaterialized() {
        String session = session();
        deliver(session, "recovered-request", true, "recovered answer", false);
        assertEquals(1, transcript(session).size());
        assertEquals("recovered answer", transcript(session).get(0).getContent());
    }

    @Test
    void originalAndRepeatedReplayMaterializeOneAnswer() {
        String session = session();
        deliver(session, "same-request", false, "answer", false);
        deliver(session, "same-request", true, "answer", false);
        deliver(session, "same-request", false, "answer", false);
        assertEquals(1, transcript(session).size());
    }

    @Test
    void identicalAnswersFromDifferentRequestsArePreserved() {
        String session = session();
        deliver(session, "request-a", false, "same text", false);
        deliver(session, "request-b", false, "same text", false);
        assertEquals(2, transcript(session).size());
    }

    @Test
    void concurrentRecoveryMaterializesOneAnswer() throws Exception {
        String session = session();
        var executor = Executors.newFixedThreadPool(6);
        var start = new CountDownLatch(1);
        try {
            List<Future<?>> tasks = new ArrayList<>();
            for (int i = 0; i < 6; i++) tasks.add(executor.submit(() -> {
                try { assertTrue(start.await(5, TimeUnit.SECONDS)); }
                catch (InterruptedException e) { Thread.currentThread().interrupt(); throw new IllegalStateException(e); }
                deliver(session, "concurrent-request", true, "answer", false);
            }));
            start.countDown();
            for (var task : tasks) task.get(10, TimeUnit.SECONDS);
            assertEquals(1, transcript(session).size());
        } finally {
            executor.shutdownNow();
            assertTrue(executor.awaitTermination(5, TimeUnit.SECONDS));
        }
    }

    @Test
    void doneBeforeTransportCancellationStillMaterializesAnswer() {
        String session = session();
        deliver(session, "disconnect-request", false, "completed answer", true);
        assertEquals(1, transcript(session).size());
    }

    @Test
    void resumePastDoneRecoversAuthoritativeStoredAnswer() throws Exception {
        String session = session();
        seedDone(session, "past-done-request", "1", "SUCCEEDED", "stored answer");
        deliver(session, "past-done-request", true, "", false);
        assertEquals(1, transcript(session).size());
        assertEquals("stored answer", transcript(session).get(0).getContent());
    }

    @Test
    void storedAnswerRequiresMatchingSessionAgentAndSuccess() throws Exception {
        String session = session();
        seedDone(session, "wrong-session-request", "1", "SUCCEEDED", "private answer");
        deliver(session(), "wrong-session-request", true, "", false);
        seedDone(session, "wrong-agent-request", "2", "SUCCEEDED", "wrong agent");
        deliver(session, "wrong-agent-request", true, "", false);
        seedDone(session, "failed-request", "1", "FAILED", "failed answer");
        deliver(session, "failed-request", true, "", false);
        assertEquals(0, transcript(session).size());
    }

    private void deliver(String session, String requestId, boolean resume, String answer, boolean cancelAfterDone) {
        ChatCommandService commands = spy(new ChatCommandService(null, messages, null, null,
                new ObjectMapper(), 120, mock(ScheduledExecutorService.class)));
        var lease = mock(ChatCommandService.SessionLease.class);
        doReturn(lease).when(commands).acquireSession(any(), any(), anyBoolean(), any());
        AgentRequest engineRequest = AgentRequest.newBuilder().setSessionId(session).setAgentId("1").setRequestId(requestId).build();
        doReturn(new ChatCommandService.PreparedChat(session, "key", "token", "trace", resume, engineRequest))
                .when(commands).prepare(any(), any(), any());
        ChatGrpcClient grpc = mock(ChatGrpcClient.class);
        QueuedExecutor executor = new QueuedExecutor();
        doAnswer(inv -> {
            Consumer<String> done = inv.getArgument(5);
            done.accept(answer);
            if (cancelAfterDone) ((Context.CancellableContext) inv.getArgument(3)).cancel(null);
            return null;
        }).when(grpc).streamChatAsync(any(), any(), any(), any(), any(), any(), any());
        var relay = mock(ChatSseRelay.class);
        ChatBridgeService bridge = new ChatBridgeService(commands, grpc, relay, executor, 1);
        ChatRequest request = new ChatRequest();
        request.setAgentId(1L);
        request.setSessionId(session);
        bridge.chat(request);
        executor.drain();
        verify(relay, never()).completeWithError(any(), eq("INTERNAL"), any());
        assertEquals(1, bridge.availableInFlightPermits());
    }

    private List<MessageEntity> transcript(String session) { return messages.findBySessionIdOrderByIdAsc(session); }
    private static String session() { return UUID.randomUUID().toString(); }

    private void seedDone(String session, String requestId, String agent, String status, String answer) throws Exception {
        String runId = UUID.randomUUID().toString();
        try (var connection = dataSource.getConnection()) {
            try (var statement = connection.prepareStatement("INSERT INTO agent_runs VALUES(?,?,?,?,?)")) {
                statement.setString(1, runId); statement.setString(2, requestId); statement.setString(3, session);
                statement.setString(4, agent); statement.setString(5, status); statement.executeUpdate();
            }
            try (var statement = connection.prepareStatement("INSERT INTO run_events(run_id,event_seq,event_type,data) VALUES(?,9,'done',CAST(? AS jsonb))")) {
                statement.setString(1, runId); statement.setString(2, new ObjectMapper().writeValueAsString(Map.of("final_answer", answer)));
                statement.executeUpdate();
            }
        }
    }

    private void execute(String sql) throws Exception {
        try (var connection = dataSource.getConnection(); var statement = connection.createStatement()) { statement.execute(sql); }
    }

    static class QueuedExecutor extends AbstractExecutorService {
        private final Queue<Runnable> tasks = new ArrayDeque<>();
        void drain() { while (!tasks.isEmpty()) tasks.remove().run(); }
        @Override public void execute(Runnable task) { tasks.add(task); }
        @Override public void shutdown() {}
        @Override public List<Runnable> shutdownNow() { return List.of(); }
        @Override public boolean isShutdown() { return false; }
        @Override public boolean isTerminated() { return false; }
        @Override public boolean awaitTermination(long timeout, TimeUnit unit) { return true; }
    }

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
            bean.setEntityManager(SharedEntityManagerCreator.createSharedEntityManager(factory));
            return bean;
        }
    }
}

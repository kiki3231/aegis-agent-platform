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
import java.time.Duration;
import java.util.*;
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

    private void seedRun(String session, String requestId, String trace, String status) throws Exception {
        try (var connection = dataSource.getConnection(); var statement = connection.prepareStatement("INSERT INTO agent_runs VALUES(?,?,?,?,?,?,?)")) {
            statement.setString(1, id()); statement.setString(2, requestId); statement.setString(3, session); statement.setString(4, "1");
            statement.setString(5, status); statement.setString(6, trace); statement.setString(7, "original question"); statement.executeUpdate();
        }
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

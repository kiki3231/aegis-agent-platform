package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.CreateAgentRequest;
import com.agentplatform.admin.dto.UpdateAgentRequest;
import com.agentplatform.admin.entity.AgentEntity;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.repository.AgentRepository;
import com.agentplatform.admin.repository.AgentVersionRepository;
import com.fasterxml.jackson.databind.ObjectMapper;
import jakarta.persistence.EntityManagerFactory;
import org.junit.jupiter.api.AfterAll;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.TestInstance;
import org.junit.jupiter.api.Timeout;
import org.springframework.context.annotation.AnnotationConfigApplicationContext;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.data.jpa.repository.support.JpaRepositoryFactory;
import org.springframework.jdbc.datasource.DriverManagerDataSource;
import org.springframework.orm.jpa.JpaTransactionManager;
import org.springframework.orm.jpa.LocalContainerEntityManagerFactoryBean;
import org.springframework.orm.jpa.SharedEntityManagerCreator;
import org.springframework.orm.jpa.persistenceunit.PersistenceManagedTypes;
import org.springframework.orm.jpa.vendor.HibernateJpaVendorAdapter;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.annotation.EnableTransactionManagement;

import javax.sql.DataSource;
import java.sql.DriverManager;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import java.util.function.IntConsumer;

import static org.junit.jupiter.api.Assertions.*;

@TestInstance(TestInstance.Lifecycle.PER_CLASS)
@Timeout(45)
class AgentServicePostgresIT {
    private final String schema = "admin_it_" + UUID.randomUUID().toString().replace("-", "");
    private AnnotationConfigApplicationContext context;
    private DataSource dataSource;
    private AgentService service;
    private String url;
    private String user;
    private String password;

    @BeforeAll
    void initializeIsolatedSchema() throws Exception {
        url = System.getProperty("aegis.test.jdbc-url");
        if (url == null || url.isBlank()) {
            throw new IllegalStateException("postgres-it requires -Daegis.test.jdbc-url for an isolated PostgreSQL instance");
        }
        user = System.getProperty("aegis.test.db-user", "verify");
        password = System.getProperty("aegis.test.db-password", "aegis-local-verification");
        try (var connection = DriverManager.getConnection(url, user, password);
             var statement = connection.createStatement()) {
            statement.execute("CREATE SCHEMA " + schema);
        }
        String isolatedUrl = url + (url.contains("?") ? "&" : "?") + "currentSchema=" + schema;
        dataSource = new DriverManagerDataSource(isolatedUrl, user, password);
        context = new AnnotationConfigApplicationContext();
        context.registerBean(DataSource.class, () -> dataSource);
        context.register(JpaConfig.class);
        context.refresh();
        service = context.getBean(AgentService.class);
        execute("CREATE UNIQUE INDEX agent_version_number_unique ON agent_versions(agent_id, version)");
        execute("""
                CREATE FUNCTION delay_version_write() RETURNS trigger LANGUAGE plpgsql AS $$
                BEGIN
                  IF TG_OP = 'INSERT' AND NEW.version > 1 THEN
                    PERFORM pg_sleep(0.3);
                  ELSIF TG_OP = 'UPDATE' AND NEW.status = 'archived' THEN
                    PERFORM pg_sleep(0.3);
                  END IF;
                  RETURN NEW;
                END $$
                """);
        execute("CREATE TRIGGER delay_version_write BEFORE INSERT OR UPDATE ON agent_versions FOR EACH ROW EXECUTE FUNCTION delay_version_write()");
    }

    @AfterAll
    void removeIsolatedSchema() throws Exception {
        if (context != null) context.close();
        if (url != null) {
            try (var connection = DriverManager.getConnection(url, user, password);
                 var statement = connection.createStatement()) {
                statement.execute("DROP SCHEMA IF EXISTS " + schema + " CASCADE");
            }
        }
    }

    @Test
    void concurrentVersionCreationAllocatesDistinctIncreasingVersions() throws Exception {
        long id = createAgent();

        runTogether(4, ignored -> service.createVersion(id, new UpdateAgentRequest()));

        List<Integer> actual = service.listVersions(id).stream().map(AgentVersionEntity::getVersion).sorted().toList();
        assertEquals(List.of(1, 2, 3, 4, 5), actual);
    }

    @Test
    void concurrentPublishLeavesExactlyOnePublishedVersion() throws Exception {
        long id = createAgent();
        service.publish(id, 1);
        service.createVersion(id, new UpdateAgentRequest());
        service.createVersion(id, new UpdateAgentRequest());

        runTogether(2, worker -> service.publish(id, worker + 2));

        List<AgentVersionEntity> published = service.listVersions(id).stream()
                .filter(version -> "published".equals(version.getStatus())).toList();
        assertEquals(1, published.size());
        assertEquals(published.get(0).getVersion(), service.getPublishedVersion(id).getVersion());
        assertFalse(published.get(0).getDefinitionHash().isBlank());
    }

    private long createAgent() {
        CreateAgentRequest request = new CreateAgentRequest();
        request.setName("concurrency-" + UUID.randomUUID());
        request.setModel("verification-model");
        return service.createAgent(request).getId();
    }

    private static void runTogether(int count, IntConsumer action) throws Exception {
        var executor = Executors.newFixedThreadPool(count);
        CountDownLatch ready = new CountDownLatch(count);
        CountDownLatch start = new CountDownLatch(1);
        try {
            var tasks = new ArrayList<java.util.concurrent.Future<?>>();
            for (int i = 0; i < count; i++) {
                int worker = i;
                tasks.add(executor.submit(() -> {
                    ready.countDown();
                    try {
                        if (!start.await(5, TimeUnit.SECONDS)) throw new IllegalStateException("start timeout");
                    } catch (InterruptedException e) {
                        Thread.currentThread().interrupt();
                        throw new IllegalStateException(e);
                    }
                    action.accept(worker);
                }));
            }
            assertTrue(ready.await(5, TimeUnit.SECONDS));
            start.countDown();
            var failures = new ArrayList<String>();
            for (var task : tasks) {
                try {
                    task.get(15, TimeUnit.SECONDS);
                } catch (java.util.concurrent.ExecutionException e) {
                    failures.add(e.getCause().toString());
                }
            }
            assertEquals(List.of(), failures, "all concurrent operations must succeed");
        } finally {
            start.countDown();
            executor.shutdownNow();
            assertTrue(executor.awaitTermination(5, TimeUnit.SECONDS));
        }
    }

    private void execute(String sql) throws Exception {
        try (var connection = dataSource.getConnection(); var statement = connection.createStatement()) {
            statement.execute(sql);
        }
    }

    @Configuration
    @EnableTransactionManagement
    static class JpaConfig {
        @Bean
        LocalContainerEntityManagerFactoryBean entityManagerFactory(DataSource dataSource) {
            var factory = new LocalContainerEntityManagerFactoryBean();
            factory.setDataSource(dataSource);
            factory.setJpaVendorAdapter(new HibernateJpaVendorAdapter());
            factory.setManagedTypes(PersistenceManagedTypes.of(AgentEntity.class.getName(), AgentVersionEntity.class.getName()));
            factory.setJpaPropertyMap(Map.of("hibernate.hbm2ddl.auto", "create-drop"));
            return factory;
        }

        @Bean
        PlatformTransactionManager transactionManager(EntityManagerFactory factory) {
            return new JpaTransactionManager(factory);
        }

        @Bean
        AgentRepository agentRepository(EntityManagerFactory factory) {
            return new JpaRepositoryFactory(SharedEntityManagerCreator.createSharedEntityManager(factory))
                    .getRepository(AgentRepository.class);
        }

        @Bean
        AgentVersionRepository agentVersionRepository(EntityManagerFactory factory) {
            return new JpaRepositoryFactory(SharedEntityManagerCreator.createSharedEntityManager(factory))
                    .getRepository(AgentVersionRepository.class);
        }

        @Bean
        AgentService agentService(AgentRepository agents, AgentVersionRepository versions) {
            return new AgentService(agents, versions, new ObjectMapper());
        }
    }
}

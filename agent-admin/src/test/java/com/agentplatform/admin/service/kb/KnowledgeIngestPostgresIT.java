package com.agentplatform.admin.service.kb;

import com.agentplatform.admin.dto.UploadKbDocumentRequest;
import com.agentplatform.admin.entity.KbDocumentEntity;
import com.agentplatform.admin.entity.KnowledgeBaseEntity;
import com.agentplatform.admin.repository.KbDocumentRepository;
import com.agentplatform.admin.repository.KnowledgeBaseRepository;
import com.fasterxml.jackson.databind.ObjectMapper;
import jakarta.persistence.EntityManagerFactory;
import org.hibernate.SessionFactory;
import org.junit.jupiter.api.*;
import org.springframework.context.annotation.*;
import org.springframework.data.jpa.repository.support.JpaRepositoryFactoryBean;
import org.springframework.jdbc.datasource.DriverManagerDataSource;
import org.springframework.orm.jpa.*;
import org.springframework.orm.jpa.persistenceunit.PersistenceManagedTypes;
import org.springframework.orm.jpa.vendor.HibernateJpaVendorAdapter;
import org.springframework.transaction.PlatformTransactionManager;
import org.springframework.transaction.annotation.EnableTransactionManagement;
import org.springframework.web.server.ResponseStatusException;

import javax.sql.DataSource;
import java.sql.DriverManager;
import java.util.*;
import java.util.concurrent.*;

import static org.junit.jupiter.api.Assertions.*;

@TestInstance(TestInstance.Lifecycle.PER_CLASS)
@Timeout(45)
class KnowledgeIngestPostgresIT {
    private final String schema = "kb_admin_it_" + UUID.randomUUID().toString().replace("-", "");
    private AnnotationConfigApplicationContext context;
    private DataSource dataSource;
    private KnowledgeBaseRepository knowledgeBases;
    private KbDocumentRepository documents;
    private KnowledgeIngestService service;
    private final List<String> publishedKeys = new CopyOnWriteArrayList<>();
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
        knowledgeBases = context.getBean(KnowledgeBaseRepository.class);
        documents = context.getBean(KbDocumentRepository.class);
        service = new KnowledgeIngestService(knowledgeBases, documents, (key, payload) -> {
            try (var connection = dataSource.getConnection();
                 var statement = connection.prepareStatement("SELECT COUNT(*) FROM kb_documents WHERE kb_id=? AND external_id=?")) {
                var body = new ObjectMapper().readTree(payload);
                statement.setLong(1, body.path("kb_id").asLong());
                statement.setString(2, body.path("external_id").asText());
                try (var rows = statement.executeQuery()) { assertTrue(rows.next()); assertEquals(1, rows.getInt(1)); }
                publishedKeys.add(key);
            } catch (Exception e) { throw new IllegalStateException(e); }
        }, new ObjectMapper());
        execute("ALTER TABLE kb_documents ALTER COLUMN created_at SET DEFAULT now()");
        execute("ALTER TABLE kb_documents ADD FOREIGN KEY(kb_id) REFERENCES knowledge_bases(id)");
        execute("CREATE UNIQUE INDEX idx_kb_documents_kb_external ON kb_documents(kb_id,external_id) WHERE external_id IS NOT NULL AND external_id <> ''");
        execute("CREATE FUNCTION delay_document_insert() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(0.2); RETURN NEW; END $$");
        execute("CREATE TRIGGER delay_document_insert BEFORE INSERT ON kb_documents FOR EACH ROW EXECUTE FUNCTION delay_document_insert()");
    }

    @AfterAll
    void removeIsolatedSchema() throws Exception {
        if (context != null) context.close();
        if (url != null) try (var connection = DriverManager.getConnection(url, user, password); var statement = connection.createStatement()) {
            statement.execute("DROP SCHEMA IF EXISTS " + schema + " CASCADE");
        }
    }

    @Test
    void concurrentFirstUploadsReuseOneDocumentAndAllPublish() throws Exception {
        long kb = createKnowledgeBase();
        var executor = Executors.newFixedThreadPool(6);
        var ready = new CountDownLatch(6);
        var start = new CountDownLatch(1);
        try {
            List<Future<Map<String, Object>>> tasks = new ArrayList<>();
            for (int i = 0; i < 6; i++) tasks.add(executor.submit(() -> {
                ready.countDown();
                assertTrue(start.await(5, TimeUnit.SECONDS));
                return service.uploadMarkdown(kb, upload("same-document"));
            }));
            assertTrue(ready.await(5, TimeUnit.SECONDS));
            start.countDown();
            Set<Object> documentIds = new HashSet<>();
            List<String> failures = new ArrayList<>();
            for (var task : tasks) {
                try { documentIds.add(task.get(15, TimeUnit.SECONDS).get("id")); }
                catch (ExecutionException e) { failures.add(e.getCause().toString()); }
            }
            assertEquals(List.of(), failures, "each same-document upload must succeed");
            assertEquals(1, documentIds.size());
            assertEquals(1, documents.findByKbIdOrderByIdAsc(kb).size());
            assertEquals(6, publishedKeys.stream().filter(key -> key.equals(kb + ":same-document")).count());
        } finally {
            start.countDown(); executor.shutdownNow(); assertTrue(executor.awaitTermination(5, TimeUnit.SECONDS));
        }
    }

    @Test
    void publishFailureKeepsCommittedPendingRowAndRetryReusesIt() {
        long kb = createKnowledgeBase();
        var unavailable = new KnowledgeIngestService(knowledgeBases, documents,
                (key, payload) -> { throw new IllegalStateException("disposable publisher unavailable"); }, new ObjectMapper());

        var error = assertThrows(ResponseStatusException.class, () -> unavailable.uploadMarkdown(kb, upload("retry-document")));
        assertEquals(503, error.getStatusCode().value());
        KbDocumentEntity pending = documents.findByKbIdAndExternalId(kb, "retry-document").orElseThrow();
        assertEquals("pending", pending.getStatus());

        var retry = service.uploadMarkdown(kb, upload("retry-document"));
        assertEquals(pending.getId(), retry.get("id"));
        assertEquals(1, documents.findByKbIdOrderByIdAsc(kb).size());
    }

    @Test
    void repeatUploadPreservesIdentityAndCreationTimeWhileUpdatingMetadata() {
        long kb = createKnowledgeBase();
        var first = service.uploadMarkdown(kb, upload("updated-document"));
        KbDocumentEntity original = documents.findById((Long) first.get("id")).orElseThrow();
        var updated = upload("updated-document");
        updated.setTitle("updated title"); updated.setSource("updated source");

        var second = service.uploadMarkdown(kb, updated);
        KbDocumentEntity current = documents.findById((Long) second.get("id")).orElseThrow();
        assertEquals(original.getId(), current.getId());
        assertEquals(original.getCreatedAt(), current.getCreatedAt());
        assertEquals("updated title", current.getTitle());
        assertEquals("updated source", current.getSource());
        assertEquals("pending", current.getStatus());
    }

    @Test
    void uploadNeedsOneKnowledgeBaseReadAndOneDocumentWrite() {
        long kb = createKnowledgeBase();
        var statistics = context.getBean(EntityManagerFactory.class).unwrap(SessionFactory.class).getStatistics();
        statistics.setStatisticsEnabled(true);
        statistics.clear();
        try {
            service.uploadMarkdown(kb, upload("statement-count-document"));
            long statements = statistics.getPrepareStatementCount();
            System.out.println("knowledge_upload_jpa_statements=" + statements);
            assertEquals(2, statements);
        } finally {
            statistics.setStatisticsEnabled(false);
        }
    }

    private long createKnowledgeBase() {
        var kb = new KnowledgeBaseEntity(); kb.setName(UUID.randomUUID().toString());
        return knowledgeBases.save(kb).getId();
    }

    private static UploadKbDocumentRequest upload(String externalId) {
        var request = new UploadKbDocumentRequest(); request.setTitle("document"); request.setContent("# Markdown");
        request.setExternalId(externalId); return request;
    }

    private void execute(String sql) throws Exception {
        try (var connection = dataSource.getConnection(); var statement = connection.createStatement()) { statement.execute(sql); }
    }

    @Configuration
    @EnableTransactionManagement
    static class JpaConfig {
        @Bean LocalContainerEntityManagerFactoryBean entityManagerFactory(DataSource dataSource) {
            var factory = new LocalContainerEntityManagerFactoryBean(); factory.setDataSource(dataSource);
            factory.setJpaVendorAdapter(new HibernateJpaVendorAdapter());
            factory.setManagedTypes(PersistenceManagedTypes.of(KnowledgeBaseEntity.class.getName(), KbDocumentEntity.class.getName()));
            factory.setJpaPropertyMap(Map.of("hibernate.hbm2ddl.auto", "create-drop")); return factory;
        }
        @Bean PlatformTransactionManager transactionManager(EntityManagerFactory factory) { return new JpaTransactionManager(factory); }
        @Bean JpaRepositoryFactoryBean<KnowledgeBaseRepository, KnowledgeBaseEntity, Long> knowledgeBaseRepository(EntityManagerFactory factory) {
            var bean = new JpaRepositoryFactoryBean<KnowledgeBaseRepository, KnowledgeBaseEntity, Long>(KnowledgeBaseRepository.class);
            bean.setEntityManager(SharedEntityManagerCreator.createSharedEntityManager(factory)); return bean;
        }
        @Bean JpaRepositoryFactoryBean<KbDocumentRepository, KbDocumentEntity, Long> kbDocumentRepository(EntityManagerFactory factory) {
            var bean = new JpaRepositoryFactoryBean<KbDocumentRepository, KbDocumentEntity, Long>(KbDocumentRepository.class);
            bean.setEntityManager(SharedEntityManagerCreator.createSharedEntityManager(factory)); return bean;
        }
    }
}

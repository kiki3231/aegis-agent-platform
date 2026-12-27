package com.agentplatform.admin.repository;

import org.junit.jupiter.api.Test;
import org.springframework.data.jpa.repository.Query;

import java.sql.DriverManager;
import java.util.ArrayList;

import static org.junit.jupiter.api.Assertions.assertEquals;

class OutboxEventRepositoryPostgresIT {

    @Test
    void catalogEventsRemainPublishableBehindDocumentEvents() throws Exception {
        String url = System.getProperty("aegis.test.jdbc-url");
        if (url == null || url.isBlank()) {
            throw new IllegalStateException("postgres-it requires -Daegis.test.jdbc-url for an isolated PostgreSQL instance");
        }
        try (var connection = DriverManager.getConnection(url,
                System.getProperty("aegis.test.db-user", "verify"),
                System.getProperty("aegis.test.db-password", "aegis-local-verification"))) {
            connection.setAutoCommit(false);
            try {
                try (var statement = connection.createStatement()) {
                    statement.execute("""
                            CREATE TEMP TABLE outbox_events (
                                id BIGSERIAL PRIMARY KEY,
                                aggregate_type TEXT NOT NULL,
                                aggregate_id TEXT NOT NULL DEFAULT '',
                                event_type TEXT NOT NULL,
                                payload JSONB NOT NULL DEFAULT '{}',
                                status TEXT NOT NULL DEFAULT 'PENDING',
                                created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
                                published_at TIMESTAMPTZ
                            ) ON COMMIT DROP
                            """);
                    statement.execute("""
                            INSERT INTO outbox_events (aggregate_type, event_type)
                            SELECT 'kb_document', 'DOC_CHUNKED' FROM generate_series(1, 60)
                            """);
                    statement.execute("""
                            INSERT INTO outbox_events (aggregate_type, event_type) VALUES
                              ('tool','TOOL_UPSERT'), ('tool','TOOL_DELETE'),
                              ('mcp_server','MCP_UPSERT'), ('mcp_server','MCP_DELETE'),
                              ('kb_document','TOOL_UPSERT')
                            """);
                }
                String sql = OutboxEventRepository.class.getMethod("lockPending", int.class)
                        .getAnnotation(Query.class).value().replace(":limit", "?");
                var publishedTypes = new ArrayList<String>();
                try (var statement = connection.prepareStatement(sql)) {
                    statement.setInt(1, 50);
                    try (var rows = statement.executeQuery()) {
                        while (rows.next()) {
                            publishedTypes.add(rows.getString("event_type"));
                        }
                    }
                }
                assertEquals(java.util.List.of("TOOL_UPSERT", "TOOL_DELETE", "MCP_UPSERT", "MCP_DELETE"), publishedTypes);
                try (var statement = connection.createStatement();
                     var rows = statement.executeQuery("SELECT count(*) FROM outbox_events WHERE event_type='DOC_CHUNKED' AND status='PENDING'")) {
                    rows.next();
                    assertEquals(60, rows.getInt(1));
                }
            } finally {
                connection.rollback();
            }
        }
    }
}

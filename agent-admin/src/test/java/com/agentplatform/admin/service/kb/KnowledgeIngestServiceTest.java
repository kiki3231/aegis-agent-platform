package com.agentplatform.admin.service.kb;

import com.agentplatform.admin.dto.CreateKnowledgeBaseRequest;
import com.agentplatform.admin.dto.UploadKbDocumentRequest;
import com.agentplatform.admin.entity.KbDocumentEntity;
import com.agentplatform.admin.entity.KnowledgeBaseEntity;
import com.agentplatform.admin.repository.KbDocumentRepository;
import com.agentplatform.admin.repository.KnowledgeBaseRepository;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.ArgumentCaptor;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;
import org.springframework.web.server.ResponseStatusException;

import java.util.Map;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.*;

@ExtendWith(MockitoExtension.class)
class KnowledgeIngestServiceTest {

    @Mock
    KnowledgeBaseRepository kbRepo;
    @Mock
    KbDocumentRepository docRepo;
    @Mock
    DocIngestPublisher publisher;

    private KnowledgeIngestService svc;

    @BeforeEach
    void setUp() {
        svc = new KnowledgeIngestService(kbRepo, docRepo, publisher, new ObjectMapper());
    }

    @Test
    void uploadPersistsPendingAndPublishesKafka() throws Exception {
        KnowledgeBaseEntity kb = new KnowledgeBaseEntity();
        kb.setId(7L);
        kb.setName("demo-kb");
        when(kbRepo.findById(7L)).thenReturn(Optional.of(kb));
        when(docRepo.findByKbIdAndExternalId(7L, "doc-a")).thenReturn(Optional.empty());
        when(docRepo.save(any(KbDocumentEntity.class))).thenAnswer(inv -> {
            KbDocumentEntity d = inv.getArgument(0);
            d.setId(42L);
            return d;
        });

        UploadKbDocumentRequest req = new UploadKbDocumentRequest();
        req.setTitle("Lease 语义");
        req.setSource("demo.md");
        req.setExternalId("doc-a");
        req.setContent("# Lease\n\nRedis lease 失败则 fail-closed。\n");

        Map<String, Object> out = svc.uploadMarkdown(7L, req);
        assertEquals(42L, out.get("id"));
        assertEquals("pending", out.get("status"));
        assertEquals("doc-a", out.get("external_id"));
        assertNotNull(out.get("message_id"));

        ArgumentCaptor<String> payload = ArgumentCaptor.forClass(String.class);
        verify(publisher).publish(eq("7:doc-a"), payload.capture());
        assertTrue(payload.getValue().contains("\"kb_id\":7"));
        assertTrue(payload.getValue().contains("fail-closed"));
        assertTrue(payload.getValue().contains("\"content_type\":\"markdown\""));
    }

    @Test
    void rejectPdf() {
        KnowledgeBaseEntity kb = new KnowledgeBaseEntity();
        kb.setId(1L);
        when(kbRepo.findById(1L)).thenReturn(Optional.of(kb));
        UploadKbDocumentRequest req = new UploadKbDocumentRequest();
        req.setTitle("x");
        req.setContent("hello");
        req.setContentType("pdf");
        ResponseStatusException ex = assertThrows(ResponseStatusException.class, () -> svc.uploadMarkdown(1L, req));
        assertEquals(400, ex.getStatusCode().value());
        verify(publisher, never()).publish(any(), any());
    }

    @Test
    void kafkaFailureKeepsPendingAndSurfaces503() {
        KnowledgeBaseEntity kb = new KnowledgeBaseEntity();
        kb.setId(1L);
        when(kbRepo.findById(1L)).thenReturn(Optional.of(kb));
        when(docRepo.findByKbIdAndExternalId(any(), any())).thenReturn(Optional.empty());
        when(docRepo.save(any(KbDocumentEntity.class))).thenAnswer(inv -> {
            KbDocumentEntity d = inv.getArgument(0);
            d.setId(9L);
            return d;
        });
        doThrow(new IllegalStateException("broker down")).when(publisher).publish(any(), any());

        UploadKbDocumentRequest req = new UploadKbDocumentRequest();
        req.setTitle("x");
        req.setContent("hello markdown");
        ResponseStatusException ex = assertThrows(ResponseStatusException.class, () -> svc.uploadMarkdown(1L, req));
        assertEquals(503, ex.getStatusCode().value());
        verify(docRepo).save(any(KbDocumentEntity.class));
    }

    @Test
    void createKbRejectsBlankName() {
        CreateKnowledgeBaseRequest req = new CreateKnowledgeBaseRequest();
        req.setName("  ");
        assertThrows(ResponseStatusException.class, () -> svc.createKnowledgeBase(req));
    }
    @ParameterizedTest
    @ValueSource(strings = {"name", "embedModel"})
    void createKbRejectsValuesThatExceedStorage(String field) {
        CreateKnowledgeBaseRequest request = new CreateKnowledgeBaseRequest();
        request.setName("valid");
        if (field.equals("name")) request.setName("x".repeat(129));
        else request.setEmbedModel("x".repeat(129));

        ResponseStatusException error = assertThrows(ResponseStatusException.class, () -> svc.createKnowledgeBase(request));

        assertEquals(400, error.getStatusCode().value());
        verifyNoInteractions(kbRepo, docRepo, publisher);
    }

    @ParameterizedTest
    @ValueSource(strings = {"title", "source"})
    void uploadRejectsValuesThatExceedStorage(String field) {
        KnowledgeBaseEntity kb = new KnowledgeBaseEntity();
        kb.setId(1L);
        when(kbRepo.findById(1L)).thenReturn(Optional.of(kb));
        UploadKbDocumentRequest request = new UploadKbDocumentRequest();
        request.setTitle("valid");
        request.setContent("markdown");
        if (field.equals("title")) request.setTitle("x".repeat(513));
        else request.setSource("x".repeat(513));

        ResponseStatusException error = assertThrows(ResponseStatusException.class, () -> svc.uploadMarkdown(1L, request));

        assertEquals(400, error.getStatusCode().value());
        verifyNoInteractions(docRepo, publisher);
    }

}

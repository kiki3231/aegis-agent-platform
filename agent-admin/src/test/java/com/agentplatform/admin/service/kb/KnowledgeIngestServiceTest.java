package com.agentplatform.admin.service.kb;

import com.agentplatform.admin.dto.CreateKnowledgeBaseRequest;
import com.agentplatform.admin.controller.KnowledgeBaseController;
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
import org.springframework.test.web.servlet.setup.MockMvcBuilders;

import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;

import java.util.Map;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.*;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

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
        stubPendingDocument(42L);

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
        verify(docRepo).upsertPending(7L, "Lease 语义", "demo.md", "doc-a");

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
        KbDocumentEntity pending = stubPendingDocument(9L);
        doThrow(new IllegalStateException("broker down")).when(publisher).publish(any(), any());

        UploadKbDocumentRequest req = new UploadKbDocumentRequest();
        req.setTitle("x");
        req.setContent("hello markdown");
        ResponseStatusException ex = assertThrows(ResponseStatusException.class, () -> svc.uploadMarkdown(1L, req));
        assertEquals(503, ex.getStatusCode().value());
        ArgumentCaptor<String> externalId = ArgumentCaptor.forClass(String.class);
        verify(docRepo).upsertPending(eq(1L), eq("x"), eq(""), externalId.capture());
        assertEquals("pending", pending.getStatus());
        assertNotNull(ex.getHeaders().getFirst("X-Document-External-Id"));
        assertEquals(externalId.getValue(), pending.getExternalId());
        assertEquals(pending.getExternalId(), URLDecoder.decode(
                ex.getHeaders().getFirst("X-Document-External-Id"), StandardCharsets.UTF_8));
        assertEquals("9", ex.getHeaders().getFirst("X-Document-Id"));
    }

    @Test
    void failedHttpUploadExposesThePendingDocumentRetryIdentity() throws Exception {
        KnowledgeBaseEntity kb = new KnowledgeBaseEntity();
        kb.setId(1L);
        when(kbRepo.findById(1L)).thenReturn(Optional.of(kb));
        stubPendingDocument(19L);
        doThrow(new IllegalStateException("broker down")).when(publisher).publish(any(), any());
        var mvc = MockMvcBuilders.standaloneSetup(new KnowledgeBaseController(svc)).build();

        var result = mvc.perform(post("/api/v1/knowledge-bases/1/documents")
                .contentType("application/json")
                .content("{\"title\":\"retry\",\"content\":\"markdown\",\"externalId\":\"document + A\\r\\nnext\"}"))
                .andExpect(status().isServiceUnavailable()).andReturn();

        assertNotNull(result.getResponse().getHeader("X-Document-External-Id"));
        assertEquals("document + A\r\nnext", URLDecoder.decode(
                result.getResponse().getHeader("X-Document-External-Id"), StandardCharsets.UTF_8));
        assertEquals("19", result.getResponse().getHeader("X-Document-Id"));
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

    private KbDocumentEntity stubPendingDocument(Long id) {
        KbDocumentEntity document = new KbDocumentEntity();
        document.setId(id);
        when(docRepo.upsertPending(anyLong(), anyString(), anyString(), anyString())).thenAnswer(inv -> {
            document.setKbId(inv.getArgument(0));
            document.setTitle(inv.getArgument(1));
            document.setSource(inv.getArgument(2));
            document.setExternalId(inv.getArgument(3));
            document.setStatus("pending");
            return document;
        });
        return document;
    }
}

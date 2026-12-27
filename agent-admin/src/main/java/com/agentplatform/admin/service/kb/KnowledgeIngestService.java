package com.agentplatform.admin.service.kb;

import com.agentplatform.admin.dto.CreateKnowledgeBaseRequest;
import com.agentplatform.admin.dto.UploadKbDocumentRequest;
import com.agentplatform.admin.dto.RequestValidation;
import com.agentplatform.admin.entity.KbDocumentEntity;
import com.agentplatform.admin.entity.KnowledgeBaseEntity;
import com.agentplatform.admin.repository.KbDocumentRepository;
import com.agentplatform.admin.repository.KnowledgeBaseRepository;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.http.HttpStatus;
import org.springframework.http.HttpHeaders;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.web.server.ResponseStatusException;

import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

@Service
public class KnowledgeIngestService {

    private static final Logger log = LoggerFactory.getLogger(KnowledgeIngestService.class);
    static final int MAX_CONTENT_CHARS = 512 * 1024;

    private final KnowledgeBaseRepository kbRepo;
    private final KbDocumentRepository docRepo;
    private final DocIngestPublisher publisher;
    private final ObjectMapper mapper;

    public KnowledgeIngestService(KnowledgeBaseRepository kbRepo,
                                  KbDocumentRepository docRepo,
                                  DocIngestPublisher publisher,
                                  ObjectMapper mapper) {
        this.kbRepo = kbRepo;
        this.docRepo = docRepo;
        this.publisher = publisher;
        this.mapper = mapper;
    }

    public List<KnowledgeBaseEntity> listKnowledgeBases() {
        return kbRepo.findAll();
    }

    public KnowledgeBaseEntity getKnowledgeBase(Long id) {
        return kbRepo.findById(id)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "知识库不存在"));
    }

    @Transactional
    public KnowledgeBaseEntity createKnowledgeBase(CreateKnowledgeBaseRequest req) {
        if (req.getName() == null || req.getName().isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "name 必填");
        }
        String name = req.getName().trim();
        RequestValidation.maxLength(name, "name", 128);
        RequestValidation.maxLength(req.getEmbedModel() == null ? null : req.getEmbedModel().trim(), "embedModel", 128);
        if (kbRepo.findByName(name).isPresent()) {
            throw new ResponseStatusException(HttpStatus.CONFLICT, "知识库名称已存在");
        }
        KnowledgeBaseEntity kb = new KnowledgeBaseEntity();
        kb.setName(name);
        kb.setEmbedModel(req.getEmbedModel() == null || req.getEmbedModel().isBlank()
                ? "text-embedding-3-small" : req.getEmbedModel().trim());
        return kbRepo.save(kb);
    }

    public List<KbDocumentEntity> listDocuments(Long kbId) {
        getKnowledgeBase(kbId);
        return docRepo.findByKbIdOrderByIdAsc(kbId);
    }

    public KbDocumentEntity getDocument(Long kbId, Long docId) {
        getKnowledgeBase(kbId);
        return docRepo.findByIdAndKbId(docId, kbId)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "文档不存在"));
    }

    /**
     * 落 kb_documents（pending）并投递 Kafka doc.ingest。
     * Kafka 失败时文档保持 pending，调用方可带同一 externalId 重试。
     */
    public Map<String, Object> uploadMarkdown(Long kbId, UploadKbDocumentRequest req) {
        KnowledgeBaseEntity kb = getKnowledgeBase(kbId);
        String title = req.getTitle() == null ? "" : req.getTitle().trim();
        String content = req.getContent() == null ? "" : req.getContent();
        if (title.isEmpty()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "title 必填");
        }
        if (content.isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "content 必填");
        }
        if (content.length() > MAX_CONTENT_CHARS) {
            throw new ResponseStatusException(HttpStatus.PAYLOAD_TOO_LARGE,
                    "content 超过 " + MAX_CONTENT_CHARS + " 字符");
        }
        RequestValidation.maxLength(title, "title", 512);
        RequestValidation.maxLength(req.getSource() == null ? null : req.getSource().trim(), "source", 512);
        String contentType = normalizeContentType(req.getContentType());
        String externalId = req.getExternalId() == null || req.getExternalId().isBlank()
                ? UUID.randomUUID().toString().replace("-", "")
                : req.getExternalId().trim();
        RequestValidation.maxLength(externalId, "externalId", 256);
        String source = req.getSource() == null ? "" : req.getSource().trim();
        String messageId = UUID.randomUUID().toString().replace("-", "");

        KbDocumentEntity doc = upsertPending(kb.getId(), title, source, externalId);
        String payload;
        try {
            payload = mapper.writeValueAsString(ingestPayload(messageId, kb.getId(), externalId, title, source, contentType, content));
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.INTERNAL_SERVER_ERROR, "序列化入库消息失败", e);
        }
        try {
            publisher.publish(kb.getId() + ":" + externalId, payload);
        } catch (Exception e) {
            log.warn("doc_ingest_publish_failed doc_id={} err={}", doc.getId(), e.toString());
            throw new PendingDocumentException(doc, e);
        }
        log.info("doc_ingest_enqueued kb_id={} doc_id={} message_id={}", kb.getId(), doc.getId(), messageId);
        return toUploadView(doc, messageId);
    }

    private KbDocumentEntity upsertPending(Long kbId, String title, String source, String externalId) {
        KbDocumentEntity doc = docRepo.findByKbIdAndExternalId(kbId, externalId).orElseGet(KbDocumentEntity::new);
        doc.setKbId(kbId);
        doc.setTitle(title);
        doc.setSource(source);
        doc.setExternalId(externalId);
        doc.setStatus("pending");
        return docRepo.save(doc);
    }

    static String normalizeContentType(String raw) {
        String t = raw == null ? "" : raw.trim().toLowerCase();
        if (t.isEmpty() || t.equals("markdown") || t.equals("md") || t.equals("text/markdown")) {
            return "markdown";
        }
        throw new ResponseStatusException(HttpStatus.BAD_REQUEST,
                "仅支持 Markdown（contentType=markdown）；PDF/Word 延期");
    }

    private static Map<String, Object> ingestPayload(String messageId, Long kbId, String externalId,
                                                     String title, String source, String contentType, String content) {
        Map<String, Object> body = new LinkedHashMap<>();
        body.put("message_id", messageId);
        body.put("kb_id", kbId);
        body.put("external_id", externalId);
        body.put("title", title);
        body.put("source", source);
        body.put("content_type", contentType);
        body.put("content", content);
        return body;
    }

    private static Map<String, Object> toUploadView(KbDocumentEntity doc, String messageId) {
        Map<String, Object> out = new LinkedHashMap<>();
        out.put("id", doc.getId());
        out.put("kb_id", doc.getKbId());
        out.put("title", doc.getTitle());
        out.put("source", doc.getSource());
        out.put("status", doc.getStatus());
        out.put("external_id", doc.getExternalId());
        out.put("message_id", messageId);
        return out;
    }

    private static final class PendingDocumentException extends ResponseStatusException {
        private final HttpHeaders headers = new HttpHeaders();

        PendingDocumentException(KbDocumentEntity doc, Throwable cause) {
            super(HttpStatus.SERVICE_UNAVAILABLE,
                    "Kafka 不可用，文档已落库为 pending，请稍后用同一 externalId 重试", cause);
            headers.set("X-Document-External-Id", URLEncoder.encode(doc.getExternalId(), StandardCharsets.UTF_8));
            headers.set("X-Document-Id", String.valueOf(doc.getId()));
        }

        @Override
        public HttpHeaders getHeaders() {
            return headers;
        }
    }
}

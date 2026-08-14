package com.agentplatform.admin.controller;

import com.agentplatform.admin.dto.CreateKnowledgeBaseRequest;
import com.agentplatform.admin.dto.UploadKbDocumentRequest;
import com.agentplatform.admin.entity.KbDocumentEntity;
import com.agentplatform.admin.entity.KnowledgeBaseEntity;
import com.agentplatform.admin.service.kb.KnowledgeIngestService;
import org.springframework.web.bind.annotation.*;

import java.util.List;
import java.util.Map;

@RestController
@RequestMapping("/api/v1/knowledge-bases")
public class KnowledgeBaseController {

    private final KnowledgeIngestService ingestService;

    public KnowledgeBaseController(KnowledgeIngestService ingestService) {
        this.ingestService = ingestService;
    }

    @GetMapping
    public List<KnowledgeBaseEntity> list() {
        return ingestService.listKnowledgeBases();
    }

    @PostMapping
    public KnowledgeBaseEntity create(@RequestBody CreateKnowledgeBaseRequest req) {
        return ingestService.createKnowledgeBase(req);
    }

    @GetMapping("/{id}")
    public KnowledgeBaseEntity get(@PathVariable Long id) {
        return ingestService.getKnowledgeBase(id);
    }

    @GetMapping("/{id}/documents")
    public List<KbDocumentEntity> documents(@PathVariable Long id) {
        return ingestService.listDocuments(id);
    }

    @GetMapping("/{id}/documents/{docId}")
    public KbDocumentEntity document(@PathVariable Long id, @PathVariable Long docId) {
        return ingestService.getDocument(id, docId);
    }

    @PostMapping("/{id}/documents")
    public Map<String, Object> upload(@PathVariable Long id, @RequestBody UploadKbDocumentRequest req) {
        return ingestService.uploadMarkdown(id, req);
    }
}

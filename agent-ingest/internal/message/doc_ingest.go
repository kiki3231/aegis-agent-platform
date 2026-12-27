package message

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// DocIngest 是 Kafka topic doc.ingest 的消息体（at-least-once）。
type DocIngest struct {
	MessageID   string `json:"message_id"`
	KBID        int64  `json:"kb_id"`
	ExternalID  string `json:"external_id"`
	Title       string `json:"title"`
	Source      string `json:"source"`
	ContentType string `json:"content_type"` // markdown（本批）；pdf/word 延期
	Content     string `json:"content"`
}

// ParseDocIngest 解析并校验必填字段。
func ParseDocIngest(raw []byte) (*DocIngest, error) {
	var m DocIngest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("doc.ingest json: %w", err)
	}
	m.MessageID = strings.TrimSpace(m.MessageID)
	m.ExternalID = strings.TrimSpace(m.ExternalID)
	m.Title = strings.TrimSpace(m.Title)
	m.Source = strings.TrimSpace(m.Source)
	m.ContentType = strings.ToLower(strings.TrimSpace(m.ContentType))
	if m.ContentType == "" {
		m.ContentType = "markdown"
	}
	if m.MessageID == "" {
		return nil, fmt.Errorf("doc.ingest: message_id required")
	}
	if m.KBID <= 0 {
		return nil, fmt.Errorf("doc.ingest: kb_id required")
	}
	if m.Title == "" {
		return nil, fmt.Errorf("doc.ingest: title required")
	}
	if strings.TrimSpace(m.Content) == "" {
		return nil, fmt.Errorf("doc.ingest: content required")
	}
	switch m.ContentType {
	case "markdown", "md", "text/markdown":
		m.ContentType = "markdown"
	default:
		return nil, fmt.Errorf("doc.ingest: unsupported content_type %q (pdf/word deferred)", m.ContentType)
	}
	if m.ExternalID == "" {
		m.ExternalID = m.MessageID
	}
	for _, field := range []struct {
		name  string
		value string
		limit int
	}{
		{"message_id", m.MessageID, 128},
		{"external_id", m.ExternalID, 256},
		{"title", m.Title, 512},
		{"source", m.Source, 512},
		{"content", m.Content, 0},
	} {
		if strings.IndexByte(field.value, 0) >= 0 {
			return nil, fmt.Errorf("doc.ingest: %s contains NUL", field.name)
		}
		if field.limit > 0 && utf8.RuneCountInString(field.value) > field.limit {
			return nil, fmt.Errorf("doc.ingest: %s exceeds %d characters", field.name, field.limit)
		}
	}
	return &m, nil
}

// Digest 返回 payload 摘要（审计用，不含完整正文）。
func Digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

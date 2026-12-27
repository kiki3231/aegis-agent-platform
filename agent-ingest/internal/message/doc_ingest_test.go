package message

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseDocIngest_OK(t *testing.T) {
	raw := []byte(`{
		"message_id":"m1",
		"kb_id":1,
		"title":"T",
		"content_type":"markdown",
		"content":"# Hi\n"
	}`)
	m, err := ParseDocIngest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if m.ExternalID != "m1" {
		t.Fatalf("external_id default=%q", m.ExternalID)
	}
	if m.ContentType != "markdown" {
		t.Fatalf("content_type=%q", m.ContentType)
	}
}

func TestParseDocIngest_RejectPDF(t *testing.T) {
	raw := []byte(`{"message_id":"m1","kb_id":1,"title":"T","content_type":"pdf","content":"x"}`)
	if _, err := ParseDocIngest(raw); err == nil {
		t.Fatal("expected error for pdf")
	}
}

func TestParseDocIngest_MissingFields(t *testing.T) {
	if _, err := ParseDocIngest([]byte(`{"kb_id":1,"title":"T","content":"x"}`)); err == nil {
		t.Fatal("expected message_id error")
	}
}

func TestParseDocIngestRejectsFieldsLongerThanStorageLimit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit int
	}{
		{"message_id", 128}, {"external_id", 256}, {"title", 512}, {"source", 512},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]any{"message_id": "m", "external_id": "doc", "kb_id": 1, "title": "Title", "source": "source", "content": "content"}
			body[tc.name] = strings.Repeat("界", tc.limit+1)
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseDocIngest(raw); err == nil {
				t.Fatalf("accepted %s beyond %d characters", tc.name, tc.limit)
			}
			body[tc.name] = strings.Repeat("界", tc.limit)
			raw, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseDocIngest(raw); err != nil {
				t.Fatalf("rejected %s at boundary: %v", tc.name, err)
			}
		})
	}
}

func TestParseDocIngestRejectsNULInStorageFields(t *testing.T) {
	for _, name := range []string{"message_id", "external_id", "title", "source", "content"} {
		t.Run(name, func(t *testing.T) {
			body := map[string]any{"message_id": "m", "external_id": "doc", "kb_id": 1, "title": "Title", "source": "source", "content": "content"}
			body[name] = "before\x00after"
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseDocIngest(raw); err == nil {
				t.Fatalf("accepted PostgreSQL-incompatible NUL in %s", name)
			}
		})
	}
}

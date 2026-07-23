package message

import "testing"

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

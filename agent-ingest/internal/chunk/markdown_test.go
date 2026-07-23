package chunk

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplitMarkdown_ByHeadings(t *testing.T) {
	src := `# 安装

简介文字。

## Linux

apt install foo

## Windows

scoop install foo
`
	chunks := SplitMarkdown(src, Options{MaxRunes: 1200})
	if len(chunks) != 3 {
		t.Fatalf("want 3 chunks, got %d: %+v", len(chunks), chunks)
	}
	if chunks[0].Heading != "安装" {
		t.Fatalf("chunk0 heading=%q", chunks[0].Heading)
	}
	if !strings.Contains(chunks[0].Content, "简介文字") {
		t.Fatalf("chunk0 content=%q", chunks[0].Content)
	}
	if chunks[1].Heading != "安装 / Linux" {
		t.Fatalf("chunk1 heading=%q", chunks[1].Heading)
	}
	if chunks[2].Heading != "安装 / Windows" {
		t.Fatalf("chunk2 heading=%q", chunks[2].Heading)
	}
	for i, c := range chunks {
		if c.Index != i {
			t.Fatalf("chunk %d index=%d", i, c.Index)
		}
	}
}

func TestSplitMarkdown_OversizedParagraph(t *testing.T) {
	long := strings.Repeat("字", 500)
	src := "## 段\n\n" + long + "\n\n" + long
	chunks := SplitMarkdown(src, Options{MaxRunes: 600})
	if len(chunks) < 2 {
		t.Fatalf("expected split, got %d", len(chunks))
	}
	for _, c := range chunks {
		// heading + body；允许略超因为标题前缀，但 body 硬切受 MaxRunes 约束
		body := c.Content
		if c.Heading != "" {
			prefix := c.Heading + "\n\n"
			if strings.HasPrefix(body, prefix) {
				body = strings.TrimPrefix(body, prefix)
			}
		}
		if utf8.RuneCountInString(body) > 600 {
			t.Fatalf("body runes=%d content=%q", utf8.RuneCountInString(body), truncate(c.Content, 80))
		}
	}
}

func TestSplitMarkdown_Empty(t *testing.T) {
	if got := SplitMarkdown("  \n\t", Options{}); got != nil {
		t.Fatalf("want nil, got %+v", got)
	}
}

func TestSplitMarkdown_NoHeading(t *testing.T) {
	chunks := SplitMarkdown("hello\n\nworld", Options{MaxRunes: 1200})
	if len(chunks) != 1 {
		t.Fatalf("want 1, got %d", len(chunks))
	}
	if chunks[0].Heading != "" {
		t.Fatalf("heading=%q", chunks[0].Heading)
	}
	if !strings.Contains(chunks[0].Content, "hello") {
		t.Fatalf("content=%q", chunks[0].Content)
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

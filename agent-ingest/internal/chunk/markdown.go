package chunk

import (
	"strings"
	"unicode/utf8"
)

// Chunk 标题感知切片结果。
type Chunk struct {
	ID      int64 // 持久化后的切片行 ID，替换文档时重新分配
	Index   int
	Heading string // 当前标题路径，如 "安装 / Linux"
	Content string
}

// Options 切片参数。
type Options struct {
	MaxRunes int // 单片最大 rune 数；<=0 时用默认 1200
}

const defaultMaxRunes = 1200

// SplitMarkdown 按 ATX 标题（#…######）分段，超长段落再按空行软切。
// 本批仅支持 Markdown；PDF/Word 延期。
func SplitMarkdown(src string, opt Options) []Chunk {
	maxRunes := opt.MaxRunes
	if maxRunes <= 0 {
		maxRunes = defaultMaxRunes
	}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.TrimSpace(src)
	if src == "" {
		return nil
	}

	type section struct {
		heading string
		body    strings.Builder
	}

	var sections []section
	var headingStack []string // index 0 = H1 title text
	cur := section{}

	flush := func() {
		body := strings.TrimSpace(cur.body.String())
		if body == "" && cur.heading == "" {
			return
		}
		if body == "" {
			return
		}
		sections = append(sections, section{heading: cur.heading, body: strings.Builder{}})
		sections[len(sections)-1].body.WriteString(body)
	}

	lines := strings.Split(src, "\n")
	for _, line := range lines {
		if level, title, ok := parseATXHeading(line); ok {
			flush()
			for len(headingStack) >= level {
				headingStack = headingStack[:len(headingStack)-1]
			}
			for len(headingStack) < level-1 {
				headingStack = append(headingStack, "")
			}
			headingStack = append(headingStack, title)
			cur = section{heading: joinHeadings(headingStack)}
			continue
		}
		cur.body.WriteString(line)
		cur.body.WriteByte('\n')
	}
	flush()

	if len(sections) == 0 {
		return splitOversized("", src, maxRunes, 0)
	}

	var out []Chunk
	idx := 0
	for _, sec := range sections {
		parts := splitOversized(sec.heading, sec.body.String(), maxRunes, idx)
		out = append(out, parts...)
		if len(parts) > 0 {
			idx = parts[len(parts)-1].Index + 1
		}
	}
	return out
}

func parseATXHeading(line string) (level int, title string, ok bool) {
	trimmed := strings.TrimRight(line, " \t")
	if !strings.HasPrefix(trimmed, "#") {
		return 0, "", false
	}
	i := 0
	for i < len(trimmed) && trimmed[i] == '#' {
		i++
	}
	if i == 0 || i > 6 {
		return 0, "", false
	}
	if i < len(trimmed) && trimmed[i] != ' ' && trimmed[i] != '\t' {
		// 不是合法 ATX（如 #not-heading）
		return 0, "", false
	}
	title = strings.TrimSpace(trimmed[i:])
	title = strings.TrimRight(title, "#")
	title = strings.TrimSpace(title)
	if title == "" {
		return 0, "", false
	}
	return i, title, true
}

func joinHeadings(stack []string) string {
	parts := make([]string, 0, len(stack))
	for _, h := range stack {
		if h != "" {
			parts = append(parts, h)
		}
	}
	return strings.Join(parts, " / ")
}

func splitOversized(heading, body string, maxRunes, startIndex int) []Chunk {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil
	}
	if utf8.RuneCountInString(body) <= maxRunes {
		return []Chunk{{Index: startIndex, Heading: heading, Content: formatChunk(heading, body)}}
	}

	paras := splitParagraphs(body)
	var out []Chunk
	var buf strings.Builder
	idx := startIndex

	flushBuf := func() {
		text := strings.TrimSpace(buf.String())
		if text == "" {
			return
		}
		out = append(out, Chunk{Index: idx, Heading: heading, Content: formatChunk(heading, text)})
		idx++
		buf.Reset()
	}

	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		candidate := p
		if buf.Len() > 0 {
			candidate = buf.String() + "\n\n" + p
		}
		if utf8.RuneCountInString(candidate) <= maxRunes {
			if buf.Len() > 0 {
				buf.WriteString("\n\n")
			}
			buf.WriteString(p)
			continue
		}
		flushBuf()
		if utf8.RuneCountInString(p) <= maxRunes {
			buf.WriteString(p)
			continue
		}
		// 超长单段：硬切 rune
		for _, piece := range hardSplitRunes(p, maxRunes) {
			out = append(out, Chunk{Index: idx, Heading: heading, Content: formatChunk(heading, piece)})
			idx++
		}
	}
	flushBuf()
	return out
}

func formatChunk(heading, body string) string {
	body = strings.TrimSpace(body)
	if heading == "" {
		return body
	}
	return heading + "\n\n" + body
}

func splitParagraphs(s string) []string {
	raw := strings.Split(s, "\n\n")
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}

func hardSplitRunes(s string, maxRunes int) []string {
	runes := []rune(s)
	if len(runes) == 0 {
		return nil
	}
	var parts []string
	for i := 0; i < len(runes); i += maxRunes {
		end := i + maxRunes
		if end > len(runes) {
			end = len(runes)
		}
		parts = append(parts, string(runes[i:end]))
	}
	return parts
}

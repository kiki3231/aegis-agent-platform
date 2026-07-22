package mcp

import (
	"fmt"
	"strings"
)

// 工具命名约定：mcp__{server}__{tool}
// server / tool 名本身不得包含 "__"，以免解析歧义。
const nameSep = "__"

// QualifiedName 将 MCP server 与远端工具名编码为 Registry 唯一名。
func QualifiedName(server, toolName string) (string, error) {
	if err := validateSegment("server", server); err != nil {
		return "", err
	}
	if err := validateSegment("tool", toolName); err != nil {
		return "", err
	}
	return "mcp" + nameSep + server + nameSep + toolName, nil
}

// ParseQualifiedName 解析 mcp__server__tool；非该格式返回 ok=false。
func ParseQualifiedName(qualified string) (server, toolName string, ok bool) {
	if !strings.HasPrefix(qualified, "mcp"+nameSep) {
		return "", "", false
	}
	rest := strings.TrimPrefix(qualified, "mcp"+nameSep)
	i := strings.Index(rest, nameSep)
	if i <= 0 {
		return "", "", false
	}
	server = rest[:i]
	toolName = rest[i+len(nameSep):]
	if server == "" || toolName == "" || strings.Contains(toolName, nameSep) {
		return "", "", false
	}
	return server, toolName, true
}

func validateSegment(kind, s string) error {
	if strings.TrimSpace(s) == "" {
		return fmt.Errorf("MCP %s 名不能为空", kind)
	}
	if strings.Contains(s, nameSep) {
		return fmt.Errorf("MCP %s 名不能包含 %q: %s", kind, nameSep, s)
	}
	return nil
}

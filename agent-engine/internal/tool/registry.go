package tool

import (
	"encoding/json"
	"fmt"
	"sync"
)

// Registry 工具注册表。
// 内置工具静态注册；etcd watch 动态刷新 http/mcp 工具（阶段 3：revision/compaction 全量同步）。
type Registry struct {
	mu    sync.RWMutex
	tools map[string]*Tool // name -> tool
	byID  map[int64]string // id -> name
}

func NewRegistry() *Registry {
	return &Registry{
		tools: make(map[string]*Tool),
		byID:  make(map[int64]string),
	}
}

// Register 注册/覆盖一个工具
func (r *Registry) Register(t *Tool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[t.Def.Name] = t
	if t.Def.ID != 0 {
		r.byID[t.Def.ID] = t.Def.Name
	}
}

// Unregister 按名称下线工具（etcd 删除事件时调用）
func (r *Registry) Unregister(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.tools[name]; ok {
		delete(r.byID, t.Def.ID)
		delete(r.tools, name)
	}
}

// Get 按名称取工具
func (r *Registry) Get(name string) (*Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

// Resolve 按 Agent 定义的 tool_ids + mcp server 名单解析出本次会话可用的工具集。
// 当 kbIDs 非空时自动附加内置 rag_search（若已注册）。
func (r *Registry) Resolve(toolIDs []int64, mcpServers []string, kbIDs ...[]int64) []*Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*Tool
	seen := map[string]bool{}
	for _, id := range toolIDs {
		if name, ok := r.byID[id]; ok && !seen[name] {
			out = append(out, r.tools[name])
			seen[name] = true
		}
	}
	mcpSet := map[string]bool{}
	for _, s := range mcpServers {
		mcpSet[s] = true
	}
	for name, t := range r.tools {
		if t.Def.Type == "mcp" && mcpSet[t.Def.McpServer] && !seen[name] {
			out = append(out, t)
			seen[name] = true
		}
	}
	var kbs []int64
	if len(kbIDs) > 0 {
		kbs = kbIDs[0]
	}
	if len(kbs) > 0 {
		if t, ok := r.tools["rag_search"]; ok && !seen["rag_search"] {
			out = append(out, t)
			seen["rag_search"] = true
		}
	}
	return out
}

// RegisterBuiltins 注册内置工具集合
func (r *Registry) RegisterBuiltins(handlers map[string]Handler, defs []Definition) error {
	for _, def := range defs {
		h, ok := handlers[def.Name]
		if !ok {
			return fmt.Errorf("内置工具 %s 缺少 handler 实现", def.Name)
		}
		r.Register(&Tool{Def: def, Handler: h})
	}
	return nil
}

// BuiltinDefinitions 内置工具的默认定义（与 init.sql 种子数据对齐；
// 引擎侧自带一份，保证不依赖 DB 也能跑最小闭环）
func BuiltinDefinitions() []Definition {
	calcSchema, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"expression": map[string]any{"type": "string", "description": "数学表达式，如 (2+3)*4"},
		},
		"required": []string{"expression"},
	})
	httpSchema, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url":     map[string]any{"type": "string", "description": "完整 URL"},
			"method":  map[string]any{"type": "string", "enum": []string{"GET", "HEAD"}, "default": "GET"},
			"headers": map[string]any{"type": "object", "description": "可选请求头"},
		},
		"required": []string{"url"},
	})
	ragSchema, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query":  map[string]any{"type": "string", "description": "检索问句"},
			"top_k":  map[string]any{"type": "integer", "description": "返回条数，默认 5", "default": 5},
			"kb_ids": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "可选；默认使用 Agent 定义中的 kb_ids"},
		},
		"required": []string{"query"},
	})
	return []Definition{
		{ID: 1, Name: "calculator", Description: "计算数学表达式，支持 + - * / % ^ 和括号。", Type: "builtin", Schema: calcSchema, TimeoutMs: 5000, ReadOnly: true},
		{ID: 2, Name: "http_request", Description: "发起 HTTP GET/HEAD 请求获取数据，返回状态码与响应体（截断 8KB）。", Type: "builtin", Schema: httpSchema, TimeoutMs: 15000, ReadOnly: true},
		{ID: 3, Name: "rag_search", Description: "知识库混合检索（向量+全文+RRF），返回带来源引用的切片。Agent 配置 kb_ids 后自动可用。", Type: "builtin", Schema: ragSchema, TimeoutMs: 15000, ReadOnly: true},
	}
}

-- 阶段 6 第三批：注册 rag_search 内置工具种子
INSERT INTO tools (name, description, type, schema, timeout_ms, read_only) VALUES
('rag_search', '知识库混合检索（向量+全文+RRF），返回带来源引用的切片。', 'builtin',
 '{"type":"object","properties":{"query":{"type":"string","description":"检索问句"},"top_k":{"type":"integer","description":"返回条数，默认 5","default":5},"kb_ids":{"type":"array","items":{"type":"integer"},"description":"可选；默认使用 Agent 定义中的 kb_ids"}},"required":["query"]}',
 15000, TRUE)
ON CONFLICT (name) DO NOTHING;

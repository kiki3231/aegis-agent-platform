import { useEffect, useState } from 'react';
import { Plus, Rocket, RefreshCw, GitCommitHorizontal } from 'lucide-react';
import { api, hasRole } from '../api';
import type {
  AgentEntity,
  AgentVersionEntity,
  AuthSession,
  KnowledgeBaseEntity,
  McpServerEntity,
  ToolEntity,
} from '../types';
import { Badge, statusTone } from '../components/Badge';

export function AgentsPage({
  auth,
  agents,
  tools,
  kbs,
  mcps,
  onReload,
  onOpenLogin,
  notify,
}: {
  auth: AuthSession | null;
  agents: AgentEntity[];
  tools: ToolEntity[];
  kbs: KnowledgeBaseEntity[];
  mcps: McpServerEntity[];
  onReload: () => Promise<void>;
  onOpenLogin: () => void;
  notify: (tone: 'success' | 'error' | 'info' | 'warning', text: string) => void;
}) {
  const [selectedId, setSelectedId] = useState<number | null>(agents[0]?.id ?? null);
  const [versions, setVersions] = useState<AgentVersionEntity[]>([]);
  const [showCreate, setShowCreate] = useState(false);

  const [name, setName] = useState('');
  const [model, setModel] = useState('deepseek-chat');
  const [systemPrompt, setSystemPrompt] = useState('你是 Aegis 智能助手，请优先利用可用工具核实信息。');
  const [mode, setMode] = useState<'single' | 'supervisor'>('single');
  const [temperature, setTemperature] = useState(0.5);
  const [maxIterations, setMaxIterations] = useState(10);
  const [toolIds, setToolIds] = useState<number[]>([1, 2]);
  const [kbIds, setKbIds] = useState<number[]>([]);
  const [mcpServers, setMcpServers] = useState<string[]>([]);
  const [workersJson, setWorkersJson] = useState('[]');
  const [submitting, setSubmitting] = useState(false);

  const canWrite = hasRole(auth, 'DEVELOPER', 'ADMIN');
  const canPublish = hasRole(auth, 'ADMIN');

  useEffect(() => {
    if (!selectedId && agents[0]) {
      setSelectedId(agents[0].id);
    }
  }, [agents, selectedId]);

  useEffect(() => {
    if (!auth || !selectedId) {
      setVersions([]);
      return;
    }
    void loadVersions(selectedId);
  }, [auth, selectedId]);

  async function loadVersions(id: number) {
    if (!auth) return;
    try {
      const list = await api.listAgentVersions(auth.token, id);
      setVersions(list);
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '加载版本列表失败');
    }
  }

  function toggleNum(list: number[], id: number, setter: (v: number[]) => void) {
    setter(list.includes(id) ? list.filter((x) => x !== id) : [...list, id]);
  }

  function toggleStr(list: string[], val: string, setter: (v: string[]) => void) {
    setter(list.includes(val) ? list.filter((x) => x !== val) : [...list, val]);
  }

  async function handleCreate(e: React.FormEvent) {
    e.preventDefault();
    if (!auth) {
      onOpenLogin();
      return;
    }
    let workers: unknown[] | undefined;
    if (mode === 'supervisor') {
      try {
        const parsed = JSON.parse(workersJson || '[]') as unknown;
        if (!Array.isArray(parsed)) {
          notify('error', 'Supervisor 的 workers 配置必须是 JSON 数组。');
          return;
        }
        workers = parsed;
      } catch {
        notify('error', 'workers JSON 格式不正确。');
        return;
      }
    }
    setSubmitting(true);
    try {
      const created = await api.createAgent(auth.token, {
        name: name.trim(),
        systemPrompt,
        model: model.trim() || 'deepseek-chat',
        temperature,
        toolIds,
        kbIds,
        mcpServers,
        mode,
        maxIterations,
        workers,
      });
      setName('');
      setShowCreate(false);
      await onReload();
      setSelectedId(created.id);
      notify('success', `已创建 Agent「${created.name}」（v1 草稿）。发布后即可在对话调试中调用。`);
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '创建 Agent 失败');
    } finally {
      setSubmitting(false);
    }
  }

  async function handlePublish(agentId: number, version: number) {
    if (!auth) {
      onOpenLogin();
      return;
    }
    if (!canPublish) {
      notify('warning', '发布版本需要 ADMIN 角色，请在左下角切换账号。');
      return;
    }
    try {
      await api.publishAgent(auth.token, agentId, version);
      await loadVersions(agentId);
      notify('success', `版本 v${version} 已发布并冻结快照指纹。`);
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '发布失败');
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[#E4E7EC] bg-white px-4 py-3">
        <div className="text-xs text-[#616B78]">
          共 <span className="font-semibold text-[#14181F]">{agents.length}</span> 个 Agent。发布动作需要{' '}
          <Badge tone="blue">ADMIN</Badge>，发布后的版本不可修改并记录 SHA-256 哈希。
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void onReload()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-[#D0D5DD] bg-white px-3 py-1.5 text-xs font-medium text-[#344054] hover:bg-[#F9FAFB]"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            刷新
          </button>
          <button
            type="button"
            disabled={!canWrite}
            onClick={() => setShowCreate((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-[#1D4ED8] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#1E40AF] disabled:opacity-50"
          >
            <Plus className="h-3.5 w-3.5" />
            新建 Agent
          </button>
        </div>
      </div>

      {showCreate && (
        <form
          onSubmit={handleCreate}
          className="space-y-4 rounded-xl border border-[#C7D7FE] bg-white p-5"
        >
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-semibold text-[#14181F]">创建新 Agent（默认生成 v1 草稿）</h3>
            <button
              type="button"
              onClick={() => setShowCreate(false)}
              className="text-xs text-[#616B78] hover:text-[#14181F]"
            >
              取消
            </button>
          </div>
          <div className="grid gap-3 md:grid-cols-4">
            <div>
              <label className="mb-1 block text-xs font-medium text-[#344054]">名称 *</label>
              <input
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="例如 ops-assistant"
                className="w-full rounded-lg border border-[#D0D5DD] px-3 py-1.5 text-sm outline-none focus:border-[#1D4ED8]"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-[#344054]">模型</label>
              <input
                value={model}
                onChange={(e) => setModel(e.target.value)}
                className="w-full rounded-lg border border-[#D0D5DD] px-3 py-1.5 text-sm outline-none focus:border-[#1D4ED8]"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-[#344054]">运行模式</label>
              <select
                value={mode}
                onChange={(e) => setMode(e.target.value as 'single' | 'supervisor')}
                className="w-full rounded-lg border border-[#D0D5DD] bg-white px-3 py-1.5 text-sm outline-none focus:border-[#1D4ED8]"
              >
                <option value="single">single（单 Agent）</option>
                <option value="supervisor">supervisor（单层委派）</option>
              </select>
            </div>
            <div className="grid grid-cols-2 gap-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-[#344054]">温度</label>
                <input
                  type="number"
                  step={0.1}
                  min={0}
                  max={2}
                  value={temperature}
                  onChange={(e) => setTemperature(Number(e.target.value))}
                  className="w-full rounded-lg border border-[#D0D5DD] px-2.5 py-1.5 text-sm outline-none focus:border-[#1D4ED8]"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#344054]">最大轮次</label>
                <input
                  type="number"
                  min={1}
                  max={30}
                  value={maxIterations}
                  onChange={(e) => setMaxIterations(Number(e.target.value))}
                  className="w-full rounded-lg border border-[#D0D5DD] px-2.5 py-1.5 text-sm outline-none focus:border-[#1D4ED8]"
                />
              </div>
            </div>
          </div>

          <div>
            <label className="mb-1 block text-xs font-medium text-[#344054]">System Prompt</label>
            <textarea
              rows={3}
              value={systemPrompt}
              onChange={(e) => setSystemPrompt(e.target.value)}
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
            />
          </div>

          <div className="grid gap-4 md:grid-cols-3">
            <div>
              <div className="mb-1.5 text-xs font-medium text-[#344054]">绑定工具</div>
              <div className="flex flex-wrap gap-1.5">
                {tools.length === 0 ? (
                  <span className="text-xs text-[#616B78]">暂无工具，默认可填 ID 1/2</span>
                ) : (
                  tools.map((t) => {
                    const checked = toolIds.includes(t.id);
                    return (
                      <button
                        key={t.id}
                        type="button"
                        onClick={() => toggleNum(toolIds, t.id, setToolIds)}
                        className={`rounded-md border px-2.5 py-1 text-xs ${
                          checked
                            ? 'border-[#1D4ED8] bg-[#EFF4FF] text-[#1D4ED8]'
                            : 'border-[#D0D5DD] bg-white text-[#475467]'
                        }`}
                      >
                        #{t.id} {t.name}
                      </button>
                    );
                  })
                )}
              </div>
            </div>
            <div>
              <div className="mb-1.5 text-xs font-medium text-[#344054]">绑定知识库</div>
              <div className="flex flex-wrap gap-1.5">
                {kbs.length === 0 ? (
                  <span className="text-xs text-[#616B78]">暂无知识库</span>
                ) : (
                  kbs.map((k) => {
                    const checked = kbIds.includes(k.id);
                    return (
                      <button
                        key={k.id}
                        type="button"
                        onClick={() => toggleNum(kbIds, k.id, setKbIds)}
                        className={`rounded-md border px-2.5 py-1 text-xs ${
                          checked
                            ? 'border-[#1D4ED8] bg-[#EFF4FF] text-[#1D4ED8]'
                            : 'border-[#D0D5DD] bg-white text-[#475467]'
                        }`}
                      >
                        #{k.id} {k.name}
                      </button>
                    );
                  })
                )}
              </div>
            </div>
            <div>
              <div className="mb-1.5 text-xs font-medium text-[#344054]">绑定 MCP Server</div>
              <div className="flex flex-wrap gap-1.5">
                {mcps.length === 0 ? (
                  <span className="text-xs text-[#616B78]">暂无 MCP Server</span>
                ) : (
                  mcps.map((m) => {
                    const checked = mcpServers.includes(m.name);
                    return (
                      <button
                        key={m.name}
                        type="button"
                        onClick={() => toggleStr(mcpServers, m.name, setMcpServers)}
                        className={`rounded-md border px-2.5 py-1 text-xs ${
                          checked
                            ? 'border-[#1D4ED8] bg-[#EFF4FF] text-[#1D4ED8]'
                            : 'border-[#D0D5DD] bg-white text-[#475467]'
                        }`}
                      >
                        {m.name}
                      </button>
                    );
                  })
                )}
              </div>
            </div>
          </div>

          {mode === 'supervisor' && (
            <div>
              <label className="mb-1 block text-xs font-medium text-[#344054]">
                Workers JSON（单层委派，Worker 不可再委派）
              </label>
              <textarea
                rows={4}
                value={workersJson}
                onChange={(e) => setWorkersJson(e.target.value)}
                className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 font-mono text-xs outline-none focus:border-[#1D4ED8]"
                placeholder='[{"name":"researcher","description":"调研助手","agent_id":"2"}]'
              />
            </div>
          )}

          <div className="flex justify-end">
            <button
              type="submit"
              disabled={submitting}
              className="rounded-lg bg-[#1D4ED8] px-4 py-2 text-xs font-medium text-white hover:bg-[#1E40AF] disabled:opacity-50"
            >
              {submitting ? '正在创建...' : '创建 Agent'}
            </button>
          </div>
        </form>
      )}

      <div className="grid gap-4 lg:grid-cols-12">
        <div className="rounded-xl border border-[#E4E7EC] bg-white lg:col-span-4">
          <div className="border-b border-[#EEF0F4] px-4 py-3 text-sm font-semibold text-[#14181F]">
            Agent 列表
          </div>
          {agents.length === 0 ? (
            <div className="p-6 text-center text-xs text-[#616B78]">
              {auth ? '还没有 Agent，点击右上角“新建 Agent”或前往快速引导一键创建。' : '请先登录后查看。'}
            </div>
          ) : (
            <div className="divide-y divide-[#EEF0F4]">
              {agents.map((a) => {
                const active = selectedId === a.id;
                return (
                  <button
                    key={a.id}
                    type="button"
                    onClick={() => setSelectedId(a.id)}
                    className={`flex w-full items-center justify-between px-4 py-3 text-left transition ${
                      active ? 'bg-[#EFF4FF]' : 'hover:bg-[#F9FAFB]'
                    }`}
                  >
                    <div>
                      <div className={`text-sm font-medium ${active ? 'text-[#1D4ED8]' : 'text-[#14181F]'}`}>
                        {a.name}
                      </div>
                      <div className="font-mono text-[11px] text-[#616B78]">ID: {a.id}</div>
                    </div>
                    <Badge tone={active ? 'blue' : 'neutral'}>查看版本</Badge>
                  </button>
                );
              })}
            </div>
          )}
        </div>

        <div className="rounded-xl border border-[#E4E7EC] bg-white lg:col-span-8">
          <div className="border-b border-[#EEF0F4] px-4 py-3 text-sm font-semibold text-[#14181F]">
            版本快照与发布
          </div>
          {versions.length === 0 ? (
            <div className="p-8 text-center text-xs text-[#616B78]">
              从左侧选择一个 Agent 以查看其不可变版本历史。
            </div>
          ) : (
            <div className="divide-y divide-[#EEF0F4]">
              {versions.map((v) => (
                <div key={v.id} className="p-4">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <GitCommitHorizontal className="h-4 w-4 text-[#616B78]" />
                      <span className="text-sm font-semibold text-[#14181F]">v{v.version}</span>
                      <Badge tone={statusTone(v.status)}>{v.status}</Badge>
                      <Badge tone={v.mode === 'supervisor' ? 'blue' : 'neutral'}>{v.mode}</Badge>
                      <span className="font-mono text-xs text-[#616B78]">{v.model}</span>
                    </div>
                    {v.status !== 'published' && (
                      <button
                        type="button"
                        onClick={() => handlePublish(v.agentId, v.version)}
                        className="inline-flex items-center gap-1 rounded-lg bg-[#0F766E] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#115E59]"
                      >
                        <Rocket className="h-3.5 w-3.5" />
                        发布此版本
                      </button>
                    )}
                  </div>
                  <p className="mt-2 rounded-lg bg-[#F9FAFB] px-3 py-2 text-xs leading-5 text-[#344054]">
                    {v.systemPrompt || '（无系统提示词）'}
                  </p>
                  <div className="mt-2 flex flex-wrap gap-3 text-[11px] text-[#616B78]">
                    <span>工具 IDs: {v.toolIds?.join(', ') || '无'}</span>
                    <span>知识库 IDs: {v.kbIds?.join(', ') || '无'}</span>
                    <span>MCP: {v.mcpServers?.join(', ') || '无'}</span>
                    <span>最大轮次: {v.maxIterations}</span>
                    {v.definitionHash && (
                      <span className="font-mono" title={v.definitionHash}>
                        hash: {v.definitionHash.slice(0, 12)}...
                      </span>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

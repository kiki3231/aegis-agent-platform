import { useState } from 'react';
import { Plus, Trash2, ShieldAlert, Wrench, Plug } from 'lucide-react';
import { api, hasRole } from '../api';
import type { AuthSession, McpServerEntity, ToolEntity } from '../types';
import { Badge, statusTone } from '../components/Badge';

export function ToolsMcpPage({
  auth,
  tools,
  mcps,
  onReload,
  onOpenLogin,
  notify,
}: {
  auth: AuthSession | null;
  tools: ToolEntity[];
  mcps: McpServerEntity[];
  onReload: () => Promise<void>;
  onOpenLogin: () => void;
  notify: (tone: 'success' | 'error' | 'info' | 'warning', text: string) => void;
}) {
  const [tab, setTab] = useState<'tools' | 'mcp'>('tools');
  const canWrite = hasRole(auth, 'DEVELOPER', 'ADMIN');
  const isAdmin = hasRole(auth, 'ADMIN');

  // Tool form
  const [tName, setTName] = useState('');
  const [tDesc, setTDesc] = useState('');
  const [tEndpoint, setTEndpoint] = useState('');
  const [tSchema, setTSchema] = useState('{"type":"object","properties":{}}');
  const [tSecretRef, setTSecretRef] = useState('');
  const [tReadOnly, setTReadOnly] = useState(true);
  const [tConfirm, setTConfirm] = useState(false);

  // MCP form
  const [mName, setMName] = useState('');
  const [mTransport, setMTransport] = useState<'streamable_http' | 'stdio' | 'sse'>('streamable_http');
  const [mEndpoint, setMEndpoint] = useState('');
  const [mArgs, setMArgs] = useState('');
  const [mSupervise, setMSupervise] = useState(true);

  async function submitTool(e: React.FormEvent) {
    e.preventDefault();
    if (!auth) return onOpenLogin();
    try {
      await api.registerTool(auth.token, {
        name: tName.trim(),
        description: tDesc.trim(),
        type: 'http',
        endpoint: tEndpoint.trim(),
        schema: tSchema.trim() || '{}',
        timeoutMs: 10000,
        readOnly: tReadOnly,
        requiresConfirmation: tConfirm,
        authSecretRef: tSecretRef.trim() || undefined,
      });
      setTName('');
      setTDesc('');
      setTEndpoint('');
      setTSecretRef('');
      await onReload();
      notify('success', 'HTTP 工具已入库并写入 Outbox，将自动同步至 etcd。');
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '注册工具失败');
    }
  }

  async function submitMcp(e: React.FormEvent) {
    e.preventDefault();
    if (!auth) return onOpenLogin();
    if (mTransport === 'stdio' && !isAdmin) {
      notify('warning', 'stdio MCP 会在引擎节点执行进程，仅允许 ADMIN 角色注册。');
      return;
    }
    try {
      const args = mArgs
        .split(/\s+/)
        .map((s) => s.trim())
        .filter(Boolean);
      await api.upsertMcpServer(auth.token, {
        name: mName.trim(),
        transport: mTransport,
        endpoint: mEndpoint.trim(),
        status: 'active',
        args: mTransport === 'stdio' && args.length > 0 ? args : undefined,
        supervise: mTransport === 'stdio' ? mSupervise : undefined,
      });
      setMName('');
      setMEndpoint('');
      setMArgs('');
      await onReload();
      notify('success', 'MCP Server 已写入 Outbox，Engine 将动态热接入。');
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '接入 MCP 失败');
    }
  }

  async function removeMcp(name: string) {
    if (!auth) return onOpenLogin();
    try {
      await api.deleteMcpServer(auth.token, name);
      await onReload();
      notify('success', `已下线 MCP Server：${name}`);
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '删除 MCP 失败');
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex gap-2 border-b border-[#E4E7EC]">
        <button
          type="button"
          onClick={() => setTab('tools')}
          className={`inline-flex items-center gap-1.5 border-b-2 px-4 py-2.5 text-sm font-medium transition ${
            tab === 'tools'
              ? 'border-[#1D4ED8] text-[#1D4ED8]'
              : 'border-transparent text-[#616B78] hover:text-[#14181F]'
          }`}
        >
          <Wrench className="h-4 w-4" />
          工具注册表 ({tools.length})
        </button>
        <button
          type="button"
          onClick={() => setTab('mcp')}
          className={`inline-flex items-center gap-1.5 border-b-2 px-4 py-2.5 text-sm font-medium transition ${
            tab === 'mcp'
              ? 'border-[#1D4ED8] text-[#1D4ED8]'
              : 'border-transparent text-[#616B78] hover:text-[#14181F]'
          }`}
        >
          <Plug className="h-4 w-4" />
          MCP 服务 ({mcps.length})
        </button>
      </div>

      {tab === 'tools' ? (
        <div className="grid gap-4 lg:grid-cols-12">
          <div className="rounded-xl border border-[#E4E7EC] bg-white lg:col-span-7">
            <div className="border-b border-[#EEF0F4] px-4 py-3 text-sm font-semibold text-[#14181F]">
              已注册工具
            </div>
            <div className="divide-y divide-[#EEF0F4]">
              {tools.length === 0 ? (
                <div className="p-6 text-center text-xs text-[#616B78]">暂无工具记录。</div>
              ) : (
                tools.map((t) => (
                  <div key={t.id} className="p-4">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-sm font-semibold text-[#14181F]">
                        #{t.id} {t.name}
                      </span>
                      <Badge tone={statusTone(t.type)}>{t.type}</Badge>
                      <Badge tone={t.readOnly ? 'teal' : 'amber'}>
                        {t.readOnly ? '只读' : '有副作用'}
                      </Badge>
                      {t.requiresConfirmation && <Badge tone="red">需 HITL 确认</Badge>}
                    </div>
                    <p className="mt-1 text-xs leading-5 text-[#616B78]">{t.description}</p>
                    {t.endpoint && (
                      <div className="mt-1 font-mono text-[11px] text-[#475467]">
                        endpoint: {t.endpoint}
                      </div>
                    )}
                  </div>
                ))
              )}
            </div>
          </div>

          <form
            onSubmit={submitTool}
            className="space-y-3 rounded-xl border border-[#E4E7EC] bg-white p-4 lg:col-span-5"
          >
            <div className="text-sm font-semibold text-[#14181F]">注册 HTTP 工具</div>
            <p className="text-xs leading-5 text-[#616B78]">
              远程 HTTP 工具默认启用 SSRF 与 DNS Rebinding 防护，禁止填写明文密钥（请使用 <code className="rounded bg-[#F2F4F7] px-1 font-mono">env:VAR</code> 引用）。
            </p>
            <input
              required
              value={tName}
              onChange={(e) => setTName(e.target.value)}
              placeholder="工具名称（如 fetch_weather）"
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
            />
            <input
              required
              value={tEndpoint}
              onChange={(e) => setTEndpoint(e.target.value)}
              placeholder="HTTPS Endpoint"
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
            />
            <input
              value={tDesc}
              onChange={(e) => setTDesc(e.target.value)}
              placeholder="能力描述（供 LLM 决策）"
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
            />
            <input
              value={tSecretRef}
              onChange={(e) => setTSecretRef(e.target.value)}
              placeholder="密钥引用（可选，如 env:TOOL_TOKEN）"
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 font-mono text-xs outline-none focus:border-[#1D4ED8]"
            />
            <textarea
              rows={3}
              value={tSchema}
              onChange={(e) => setTSchema(e.target.value)}
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 font-mono text-xs outline-none focus:border-[#1D4ED8]"
            />
            <div className="flex items-center gap-4 text-xs text-[#344054]">
              <label className="inline-flex items-center gap-1.5">
                <input
                  type="checkbox"
                  checked={tReadOnly}
                  onChange={(e) => setTReadOnly(e.target.checked)}
                />
                只读工具（可安全重试）
              </label>
              <label className="inline-flex items-center gap-1.5">
                <input
                  type="checkbox"
                  checked={tConfirm}
                  onChange={(e) => setTConfirm(e.target.checked)}
                />
                需要人工确认
              </label>
            </div>
            <button
              type="submit"
              disabled={!canWrite}
              className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-[#1D4ED8] px-4 py-2 text-xs font-medium text-white hover:bg-[#1E40AF] disabled:opacity-50"
            >
              <Plus className="h-3.5 w-3.5" />
              注册并下发工具
            </button>
          </form>
        </div>
      ) : (
        <div className="grid gap-4 lg:grid-cols-12">
          <div className="rounded-xl border border-[#E4E7EC] bg-white lg:col-span-7">
            <div className="border-b border-[#EEF0F4] px-4 py-3 text-sm font-semibold text-[#14181F]">
              已接入 MCP Server
            </div>
            <div className="divide-y divide-[#EEF0F4]">
              {mcps.length === 0 ? (
                <div className="p-6 text-center text-xs text-[#616B78]">
                  尚未接入外部 MCP Server。接入后工具会以 <code className="font-mono">mcp__服务名__工具名</code> 注入 ReAct。
                </div>
              ) : (
                mcps.map((m) => (
                  <div key={m.id} className="flex items-start justify-between gap-3 p-4">
                    <div>
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-sm font-semibold text-[#14181F]">{m.name}</span>
                        <Badge tone="blue">{m.transport}</Badge>
                        <Badge tone={statusTone(m.status)}>{m.status}</Badge>
                      </div>
                      <div className="mt-1 font-mono text-[11px] text-[#475467]">{m.endpoint}</div>
                    </div>
                    {canWrite && (
                      <button
                        type="button"
                        onClick={() => removeMcp(m.name)}
                        className="rounded-md p-1.5 text-[#616B78] hover:bg-[#FEF2F2] hover:text-[#B91C1C]"
                        title="下线 MCP Server"
                      >
                        <Trash2 className="h-4 w-4" />
                      </button>
                    )}
                  </div>
                ))
              )}
            </div>
          </div>

          <form
            onSubmit={submitMcp}
            className="space-y-3 rounded-xl border border-[#E4E7EC] bg-white p-4 lg:col-span-5"
          >
            <div className="text-sm font-semibold text-[#14181F]">接入 MCP Server</div>
            <div className="flex items-start gap-2 rounded-lg border border-[#FDE68A] bg-[#FFFBEB] p-2.5 text-[11px] leading-4.5 text-[#92400E]">
              <ShieldAlert className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              <span>
                安全限制：<strong>stdio</strong> 传输会在引擎宿主机启动子进程，后端已限制为仅{' '}
                <strong>ADMIN</strong> 可注册，且会过滤核心密钥环境变量。
              </span>
            </div>
            <input
              required
              value={mName}
              onChange={(e) => setMName(e.target.value)}
              placeholder="服务名（不能含双下划线 __）"
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
            />
            <select
              value={mTransport}
              onChange={(e) => setMTransport(e.target.value as 'streamable_http' | 'stdio' | 'sse')}
              className="w-full rounded-lg border border-[#D0D5DD] bg-white px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
            >
              <option value="streamable_http">streamable_http（推荐远程，已加 SSRF 防护）</option>
              <option value="stdio">stdio（仅 ADMIN，本地子进程）</option>
              <option value="sse">sse（旧版兼容）</option>
            </select>
            <input
              required
              value={mEndpoint}
              onChange={(e) => setMEndpoint(e.target.value)}
              placeholder={mTransport === 'stdio' ? '可执行文件路径（如 /usr/bin/mcp-server）' : 'http(s)://...'}
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
            />
            {mTransport === 'stdio' && (
              <>
                <input
                  value={mArgs}
                  onChange={(e) => setMArgs(e.target.value)}
                  placeholder="启动参数（空格分隔，可选）"
                  className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 font-mono text-xs outline-none focus:border-[#1D4ED8]"
                />
                <label className="inline-flex items-center gap-1.5 text-xs text-[#344054]">
                  <input
                    type="checkbox"
                    checked={mSupervise}
                    onChange={(e) => setMSupervise(e.target.checked)}
                  />
                  启用崩溃巡检拉起与熔断
                </label>
              </>
            )}
            <button
              type="submit"
              disabled={!canWrite}
              className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-[#1D4ED8] px-4 py-2 text-xs font-medium text-white hover:bg-[#1E40AF] disabled:opacity-50"
            >
              <Plus className="h-3.5 w-3.5" />
              热接入 MCP
            </button>
          </form>
        </div>
      )}
    </div>
  );
}

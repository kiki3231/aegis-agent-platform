import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Send,
  Square,
  RotateCcw,
  ChevronDown,
  ChevronRight,
  Check,
  X,
  AlertTriangle,
  Cpu,
  Wrench,
  Sparkles,
  CheckCircle2,
  XCircle,
  SlidersHorizontal,
} from 'lucide-react';
import { api, hasRole } from '../api';
import type { AgentEntity, AuthSession, ChatMessage, TimelineEvent } from '../types';
import { Badge } from '../components/Badge';

const QUICK_PROMPTS = [
  '帮我算一下 (2+3)*4',
  '计算 (15 + 25) * 3 - 10',
  '你好，请介绍一下你能做什么',
];

function safeParseJson(raw: string): Record<string, unknown> {
  try {
    const val = JSON.parse(raw) as unknown;
    return val && typeof val === 'object' && !Array.isArray(val)
      ? (val as Record<string, unknown>)
      : { value: val };
  } catch {
    return { raw };
  }
}

export function ChatPage({
  auth,
  agents,
  onOpenLogin,
  notify,
}: {
  auth: AuthSession | null;
  agents: AgentEntity[];
  onOpenLogin: () => void;
  notify: (tone: 'success' | 'error' | 'info' | 'warning', text: string) => void;
}) {
  const [agentId, setAgentId] = useState<string>(() => (agents[0] ? String(agents[0].id) : '1'));
  const [sessionId, setSessionId] = useState('');
  const [requestId, setRequestId] = useState('');
  const [resumeFromSeq, setResumeFromSeq] = useState('');
  const [showAdvanced, setShowAdvanced] = useState(false);

  const [input, setInput] = useState('帮我算一下 (2+3)*4');
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [timeline, setTimeline] = useState<TimelineEvent[]>([]);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [streaming, setStreaming] = useState(false);
  const [lastSeq, setLastSeq] = useState<number>(0);

  const [confirmReasons, setConfirmReasons] = useState<Record<string, string>>({});
  const [handledConfirms, setHandledConfirms] = useState<Record<string, 'approved' | 'denied'>>({});

  const abortRef = useRef<AbortController | null>(null);
  const answerRef = useRef('');
  const canChat = hasRole(auth, 'DEVELOPER', 'ADMIN');

  const selectedAgent = useMemo(
    () => agents.find((a) => String(a.id) === agentId),
    [agents, agentId]
  );

  useEffect(() => {
    if (agents.length > 0 && !agents.some((a) => String(a.id) === agentId)) {
      setAgentId(String(agents[0].id));
    }
  }, [agents, agentId]);

  async function handleSend(overrideMsg?: string, resumeMode = false) {
    if (!auth) {
      onOpenLogin();
      return;
    }
    if (!canChat) {
      notify('warning', '当前账号为 VIEWER（只读），发起对话请切换为 developer 或 admin。');
      return;
    }
    const text = (overrideMsg ?? input).trim();
    if (!resumeMode && !text) {
      notify('warning', '请输入要发送的消息内容。');
      return;
    }
    const parsedAgentId = Number(agentId);
    if (!Number.isFinite(parsedAgentId) || parsedAgentId <= 0) {
      notify('warning', '请选择有效的 Agent ID。');
      return;
    }

    const assistantMsgId = `a-${Date.now()}`;
    answerRef.current = '';
    if (!resumeMode) {
      setMessages((prev) => [
        ...prev,
        { id: `u-${Date.now()}`, role: 'user', content: text },
        { id: assistantMsgId, role: 'assistant', content: '' },
      ]);
      setInput('');
    } else {
      setMessages((prev) => [...prev, { id: assistantMsgId, role: 'assistant', content: '' }]);
    }

    const controller = new AbortController();
    abortRef.current = controller;
    setStreaming(true);

    const parsedSeq = Number(resumeFromSeq);
    const useSeq = resumeMode && Number.isFinite(parsedSeq) && parsedSeq > 0 ? parsedSeq : undefined;

    try {
      await api.streamChat(
        auth.token,
        {
          agentId: parsedAgentId,
          sessionId: sessionId.trim() || null,
          message: resumeMode ? '' : text,
          requestId: requestId.trim() || null,
          resumeFromSeq: useSeq ?? null,
        },
        {
          lastEventId: useSeq ? String(useSeq) : undefined,
          signal: controller.signal,
          onEvent: ({ type, seq, raw }) => {
            const data = safeParseJson(raw);
            if (seq && seq > 0) {
              setLastSeq((prev) => Math.max(prev, seq));
            }
            if (type === 'session') {
              const sid = typeof data.session_id === 'string' ? data.session_id : '';
              if (sid) setSessionId(sid);
              return;
            }
            if (type === 'token') {
              const delta = typeof data.content === 'string' ? data.content : '';
              answerRef.current += delta;
              setMessages((prev) =>
                prev.map((m) => (m.id === assistantMsgId ? { ...m, content: answerRef.current } : m))
              );
              return;
            }
            if (type === 'done') {
              const finalAns = typeof data.final_answer === 'string' ? data.final_answer : answerRef.current;
              const iters = typeof data.iterations === 'number' ? data.iterations : undefined;
              const usage = data.token_usage as { total_tokens?: number; total?: number } | undefined;
              const totalTok = usage?.total_tokens ?? usage?.total;
              const metaParts = [
                iters ? `${iters} 轮迭代` : '',
                typeof totalTok === 'number' && totalTok > 0 ? `${totalTok} tokens` : '',
              ].filter(Boolean);
              setMessages((prev) =>
                prev.map((m) =>
                  m.id === assistantMsgId
                    ? { ...m, content: finalAns || '（已完成，无文本输出）', meta: metaParts.join(' · ') }
                    : m
                )
              );
            }
            if (type === 'error') {
              const errMsg = typeof data.message === 'string' ? data.message : raw;
              const errCode = typeof data.code === 'string' ? data.code : 'ERROR';
              setMessages((prev) =>
                prev.map((m) =>
                  m.id === assistantMsgId
                    ? { ...m, role: 'error', content: `${errCode}: ${errMsg}` }
                    : m
                )
              );
            }

            setTimeline((prev) => [
              ...prev,
              {
                uid: `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
                type,
                seq,
                raw,
                data,
                timestamp: new Date().toLocaleTimeString('zh-CN', { hour12: false }),
              },
            ]);
          },
        }
      );
    } catch (err) {
      const msg = err instanceof Error ? err.message : '流式请求失败';
      setMessages((prev) =>
        prev.map((m) =>
          m.id === assistantMsgId ? { ...m, role: 'error', content: msg } : m
        )
      );
      notify('error', msg);
    } finally {
      abortRef.current = null;
      setStreaming(false);
    }
  }

  async function handleCancel() {
    abortRef.current?.abort();
    if (auth && sessionId.trim()) {
      try {
        await api.cancelSession(auth.token, sessionId.trim());
        notify('info', `已向后端发送取消指令：${sessionId.trim()}`);
      } catch (err) {
        notify('error', err instanceof Error ? err.message : '取消会话失败');
      }
    }
    setStreaming(false);
  }

  async function handleConfirm(callId: string, approved: boolean) {
    if (!auth) {
      onOpenLogin();
      return;
    }
    const sid = sessionId.trim();
    if (!sid) {
      notify('warning', '缺少 Session ID，无法提交确认。');
      return;
    }
    try {
      await api.confirmToolCall(auth.token, {
        sessionId: sid,
        callId,
        approved,
        reason: confirmReasons[callId]?.trim() || (approved ? '' : '用户在控制台拒绝执行'),
      });
      setHandledConfirms((prev) => ({ ...prev, [callId]: approved ? 'approved' : 'denied' }));
      notify(approved ? 'success' : 'warning', approved ? `已批准工具调用 ${callId}` : `已拒绝工具调用 ${callId}`);
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '确认操作失败');
    }
  }

  function resetSession() {
    abortRef.current?.abort();
    setStreaming(false);
    setSessionId('');
    setRequestId('');
    setResumeFromSeq('');
    setLastSeq(0);
    setMessages([]);
    setTimeline([]);
    setHandledConfirms({});
    setConfirmReasons({});
  }

  return (
    <div className="space-y-4">
      <div className="rounded-xl border border-[#E4E7EC] bg-white p-4">
        <div className="flex flex-wrap items-end gap-3">
          <div className="min-w-48 flex-1">
            <label className="mb-1 block text-xs font-medium text-[#344054]">选择 Agent</label>
            {agents.length > 0 ? (
              <select
                value={agentId}
                onChange={(e) => setAgentId(e.target.value)}
                className="w-full rounded-lg border border-[#D0D5DD] bg-white px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
              >
                {agents.map((a) => (
                  <option key={a.id} value={String(a.id)}>
                    #{a.id} · {a.name}
                  </option>
                ))}
              </select>
            ) : (
              <input
                type="number"
                min={1}
                value={agentId}
                onChange={(e) => setAgentId(e.target.value)}
                className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
                placeholder="输入已发布的 Agent ID（如 1）"
              />
            )}
          </div>

          <div className="min-w-52 flex-1">
            <label className="mb-1 block text-xs font-medium text-[#344054]">
              Session ID <span className="font-normal text-[#616B78]">（留空自动创建）</span>
            </label>
            <input
              value={sessionId}
              onChange={(e) => setSessionId(e.target.value)}
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 font-mono text-xs outline-none focus:border-[#1D4ED8]"
              placeholder="自动生成并回填"
            />
          </div>

          <button
            type="button"
            onClick={() => setShowAdvanced((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-lg border border-[#D0D5DD] bg-white px-3 py-2 text-xs font-medium text-[#344054] hover:bg-[#F9FAFB]"
          >
            <SlidersHorizontal className="h-3.5 w-3.5" />
            续传参数
          </button>

          <button
            type="button"
            onClick={resetSession}
            className="inline-flex items-center gap-1.5 rounded-lg border border-[#D0D5DD] bg-white px-3 py-2 text-xs font-medium text-[#344054] hover:bg-[#F9FAFB]"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            新会话
          </button>
        </div>

        {showAdvanced && (
          <div className="mt-3 grid gap-3 border-t border-[#EEF0F4] pt-3 md:grid-cols-3">
            <div>
              <label className="mb-1 block text-xs font-medium text-[#344054]">Request ID（幂等键）</label>
              <input
                value={requestId}
                onChange={(e) => setRequestId(e.target.value)}
                className="w-full rounded-lg border border-[#D0D5DD] px-3 py-1.5 font-mono text-xs outline-none focus:border-[#1D4ED8]"
                placeholder="相同 ID 只建一个 run"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-[#344054]">
                Last-Event-ID / resumeFromSeq
              </label>
              <input
                type="number"
                min={0}
                value={resumeFromSeq}
                onChange={(e) => setResumeFromSeq(e.target.value)}
                className="w-full rounded-lg border border-[#D0D5DD] px-3 py-1.5 font-mono text-xs outline-none focus:border-[#1D4ED8]"
                placeholder={`当前最新序号：${lastSeq}`}
              />
            </div>
            <div className="flex items-end">
              <button
                type="button"
                disabled={streaming}
                onClick={() => handleSend(undefined, true)}
                className="w-full rounded-lg border border-[#C7D7FE] bg-[#EFF4FF] px-3 py-1.5 text-xs font-medium text-[#1D4ED8] hover:bg-[#E0EAFF] disabled:opacity-50"
              >
                按序号断线续传
              </button>
            </div>
          </div>
        )}
      </div>

      <div className="grid gap-4 lg:grid-cols-12">
        {/* 左侧：对话面板 */}
        <section className="flex h-[calc(100vh-225px)] min-h-[500px] flex-col rounded-xl border border-[#E4E7EC] bg-white lg:col-span-6">
          <div className="flex items-center justify-between border-b border-[#EEF0F4] px-4 py-3">
            <div className="flex items-center gap-2">
              <span className="text-sm font-semibold text-[#14181F]">对话窗口</span>
              {selectedAgent && <Badge tone="neutral">{selectedAgent.name}</Badge>}
            </div>
            {streaming && <Badge tone="blue">流式执行中...</Badge>}
          </div>

          <div className="flex-1 space-y-3 overflow-y-auto p-4">
            {messages.length === 0 ? (
              <div className="flex h-full flex-col items-center justify-center text-center">
                <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#EFF4FF] text-[#1D4ED8]">
                  <Sparkles className="h-5 w-5" />
                </div>
                <div className="mt-3 text-sm font-medium text-[#14181F]">输入一条指令开始测试</div>
                <p className="mt-1 max-w-xs text-xs leading-5 text-[#616B78]">
                  未配置真实 API Key 时，包含“算 / 计算”的问题会自动触发内置计算器工具，展示完整 ReAct 循环。
                </p>
                <div className="mt-4 flex flex-wrap justify-center gap-2">
                  {QUICK_PROMPTS.map((p) => (
                    <button
                      key={p}
                      type="button"
                      onClick={() => setInput(p)}
                      className="rounded-full border border-[#D0D5DD] bg-[#F9FAFB] px-3 py-1 text-xs text-[#344054] hover:border-[#C7D7FE] hover:bg-[#EFF4FF] hover:text-[#1D4ED8]"
                    >
                      {p}
                    </button>
                  ))}
                </div>
              </div>
            ) : (
              messages.map((m) => (
                <div
                  key={m.id}
                  className={`flex ${m.role === 'user' ? 'justify-end' : 'justify-start'}`}
                >
                  <div
                    className={`max-w-[85%] rounded-xl px-3.5 py-2.5 text-sm leading-6 whitespace-pre-wrap ${
                      m.role === 'user'
                        ? 'bg-[#1D4ED8] text-white'
                        : m.role === 'error'
                        ? 'border border-[#FECACA] bg-[#FEF2F2] text-[#B91C1C]'
                        : 'border border-[#E4E7EC] bg-[#F9FAFB] text-[#14181F]'
                    }`}
                  >
                    {m.content || (streaming && m.role === 'assistant' ? '正在思考...' : '')}
                    {m.meta && (
                      <div className="mt-1.5 text-[11px] text-[#616B78]">{m.meta}</div>
                    )}
                  </div>
                </div>
              ))
            )}
          </div>

          <form
            onSubmit={(e) => {
              e.preventDefault();
              void handleSend();
            }}
            className="border-t border-[#EEF0F4] p-3"
          >
            <div className="flex items-end gap-2">
              <textarea
                rows={2}
                value={input}
                onChange={(e) => setInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.shiftKey) {
                    e.preventDefault();
                    void handleSend();
                  }
                }}
                placeholder="输入消息（Enter 发送，Shift+Enter 换行）"
                className="flex-1 resize-none rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8] focus:ring-2 focus:ring-[#1D4ED8]/15"
              />
              {streaming ? (
                <button
                  type="button"
                  onClick={handleCancel}
                  className="inline-flex h-[42px] shrink-0 items-center gap-1.5 rounded-lg bg-[#B91C1C] px-4 text-sm font-medium text-white hover:bg-[#991B1B]"
                >
                  <Square className="h-3.5 w-3.5" />
                  停止
                </button>
              ) : (
                <button
                  type="submit"
                  className="inline-flex h-[42px] shrink-0 items-center gap-1.5 rounded-lg bg-[#1D4ED8] px-4 text-sm font-medium text-white hover:bg-[#1E40AF]"
                >
                  <Send className="h-3.5 w-3.5" />
                  发送
                </button>
              )}
            </div>
          </form>
        </section>

        {/* 右侧：ReAct 执行时间线 */}
        <section className="flex h-[calc(100vh-225px)] min-h-[500px] flex-col rounded-xl border border-[#E4E7EC] bg-white lg:col-span-6">
          <div className="flex items-center justify-between border-b border-[#EEF0F4] px-4 py-3">
            <span className="text-sm font-semibold text-[#14181F]">ReAct 执行时间线</span>
            <div className="flex items-center gap-2">
              {lastSeq > 0 && <Badge tone="neutral">seq {lastSeq}</Badge>}
              {timeline.length > 0 && (
                <button
                  type="button"
                  onClick={() => setTimeline([])}
                  className="text-xs text-[#616B78] hover:text-[#14181F]"
                >
                  清空
                </button>
              )}
            </div>
          </div>

          <div className="flex-1 space-y-2.5 overflow-y-auto p-4">
            {timeline.length === 0 ? (
              <div className="flex h-full flex-col items-center justify-center text-center text-xs text-[#616B78]">
                <Cpu className="h-8 w-8 text-[#D0D5DD]" />
                <div className="mt-2 font-medium text-[#344054]">等待执行事件</div>
                <p className="mt-1 max-w-xs leading-5">
                  每次调用都会按顺序记录 thought、tool_call、tool_result、confirm_request 与 done 事件，便于排查和审计。
                </p>
              </div>
            ) : (
              timeline.map((ev) => {
                const isOpen = Boolean(expanded[ev.uid]);
                const callId = typeof ev.data.call_id === 'string' ? ev.data.call_id : '';
                const toolName = typeof ev.data.tool === 'string' ? ev.data.tool : '';
                const confirmState = callId ? handledConfirms[callId] : undefined;

                const style = eventMeta(ev.type);
                const Icon = style.icon;

                return (
                  <div
                    key={ev.uid}
                    className={`rounded-lg border p-3 text-xs ${style.card}`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <Icon className={`h-3.5 w-3.5 shrink-0 ${style.iconColor}`} />
                        <span className="font-semibold text-[#14181F]">{style.label}</span>
                        {toolName && (
                          <span className="rounded bg-white/80 px-1.5 py-0.5 font-mono text-[11px] text-[#344054]">
                            {toolName}
                          </span>
                        )}
                        {ev.seq && (
                          <span className="font-mono text-[11px] text-[#616B78]">#{ev.seq}</span>
                        )}
                      </div>
                      <div className="flex items-center gap-2">
                        <span className="text-[11px] text-[#616B78]">{ev.timestamp}</span>
                        <button
                          type="button"
                          onClick={() =>
                            setExpanded((prev) => ({ ...prev, [ev.uid]: !prev[ev.uid] }))
                          }
                          className="text-[#616B78] hover:text-[#14181F]"
                          title="展开/收起原始 JSON"
                        >
                          {isOpen ? (
                            <ChevronDown className="h-3.5 w-3.5" />
                          ) : (
                            <ChevronRight className="h-3.5 w-3.5" />
                          )}
                        </button>
                      </div>
                    </div>

                    <div className="mt-1.5 text-[#344054]">
                      {ev.type === 'thought' && String(ev.data.content ?? '')}
                      {ev.type === 'tool_call' && (
                        <span className="font-mono text-[11px]">
                          参数：{JSON.stringify(ev.data.arguments ?? {})}
                        </span>
                      )}
                      {ev.type === 'tool_result' && (
                        <div className="space-y-1">
                          <div className="line-clamp-3 font-mono text-[11px]">
                            {String(ev.data.result ?? '')}
                          </div>
                          {ev.data.error ? (
                            <div className="text-[#B91C1C]">错误：{String(ev.data.error)}</div>
                          ) : null}
                        </div>
                      )}
                      {ev.type === 'done' && (
                        <span>
                          执行完成 · 迭代 {String(ev.data.iterations ?? '-')} 轮
                        </span>
                      )}
                      {ev.type === 'error' && (
                        <span className="text-[#B91C1C]">
                          {String(ev.data.code ?? 'ERROR')}：{String(ev.data.message ?? '')}
                        </span>
                      )}
                    </div>

                    {ev.type === 'confirm_request' && callId && (
                      <div className="mt-2.5 rounded-lg border border-[#FDE68A] bg-white p-2.5">
                        <div className="text-[11px] font-medium text-[#92400E]">
                          危险工具待人工确认（HITL）：请核对参数后批准或拒绝
                        </div>
                        {confirmState ? (
                          <div className="mt-1.5">
                            <Badge tone={confirmState === 'approved' ? 'teal' : 'red'}>
                              {confirmState === 'approved' ? '已批准执行' : '已拒绝执行'}
                            </Badge>
                          </div>
                        ) : (
                          <div className="mt-2 space-y-2">
                            <input
                              value={confirmReasons[callId] ?? ''}
                              onChange={(e) =>
                                setConfirmReasons((prev) => ({ ...prev, [callId]: e.target.value }))
                              }
                              placeholder="可选：拒绝原因（会作为 observation 回传给模型）"
                              className="w-full rounded border border-[#D0D5DD] px-2.5 py-1 text-xs outline-none focus:border-[#1D4ED8]"
                            />
                            <div className="flex gap-2">
                              <button
                                type="button"
                                onClick={() => handleConfirm(callId, true)}
                                className="inline-flex items-center gap-1 rounded-md bg-[#0F766E] px-3 py-1 text-xs font-medium text-white hover:bg-[#115E59]"
                              >
                                <Check className="h-3.5 w-3.5" />
                                批准执行
                              </button>
                              <button
                                type="button"
                                onClick={() => handleConfirm(callId, false)}
                                className="inline-flex items-center gap-1 rounded-md bg-[#B91C1C] px-3 py-1 text-xs font-medium text-white hover:bg-[#991B1B]"
                              >
                                <X className="h-3.5 w-3.5" />
                                拒绝
                              </button>
                            </div>
                          </div>
                        )}
                      </div>
                    )}

                    {isOpen && (
                      <pre className="mt-2 overflow-x-auto rounded bg-white/90 p-2 font-mono text-[11px] leading-5 text-[#344054]">
                        {JSON.stringify(ev.data, null, 2)}
                      </pre>
                    )}
                  </div>
                );
              })
            )}
          </div>
        </section>
      </div>
    </div>
  );
}

function eventMeta(type: TimelineEvent['type']) {
  switch (type) {
    case 'thought':
      return {
        label: '思考',
        icon: Cpu,
        iconColor: 'text-[#1D4ED8]',
        card: 'border-[#C7D7FE] bg-[#F5F8FF]',
      };
    case 'tool_call':
      return {
        label: '调用工具',
        icon: Wrench,
        iconColor: 'text-[#B45309]',
        card: 'border-[#FDE68A] bg-[#FFFCF2]',
      };
    case 'tool_result':
      return {
        label: '工具返回',
        icon: CheckCircle2,
        iconColor: 'text-[#0F766E]',
        card: 'border-[#A7F3D0] bg-[#F2FBF8]',
      };
    case 'confirm_request':
      return {
        label: '待人工确认',
        icon: AlertTriangle,
        iconColor: 'text-[#B45309]',
        card: 'border-[#FCD34D] bg-[#FFFBEB]',
      };
    case 'done':
      return {
        label: '完成',
        icon: CheckCircle2,
        iconColor: 'text-[#0F766E]',
        card: 'border-[#A7F3D0] bg-[#ECFDF5]',
      };
    case 'error':
      return {
        label: '错误',
        icon: XCircle,
        iconColor: 'text-[#B91C1C]',
        card: 'border-[#FECACA] bg-[#FEF2F2]',
      };
    default:
      return {
        label: type,
        icon: Sparkles,
        iconColor: 'text-[#616B78]',
        card: 'border-[#E4E7EC] bg-[#F9FAFB]',
      };
  }
}

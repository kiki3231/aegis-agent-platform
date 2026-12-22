import { useState } from 'react';
import { CheckCircle2, Circle, Sparkles, MessageSquareCode, Bot, BookOpen, Wrench, ArrowRight } from 'lucide-react';
import { api, hasRole } from '../api';
import type { AgentEntity, AuthSession, NavPage } from '../types';
import { Badge } from '../components/Badge';

export function GuidePage({
  auth,
  healthOk,
  agents,
  onNavigate,
  onOpenLogin,
  onReload,
  notify,
}: {
  auth: AuthSession | null;
  healthOk: boolean | null;
  agents: AgentEntity[];
  onNavigate: (p: NavPage) => void;
  onOpenLogin: () => void;
  onReload: () => Promise<void>;
  notify: (tone: 'success' | 'error' | 'info' | 'warning', text: string) => void;
}) {
  const [creatingDemo, setCreatingDemo] = useState(false);
  const canPublish = hasRole(auth, 'ADMIN');

  const steps = [
    {
      done: healthOk === true,
      title: '确认控制面服务在线',
      desc: 'agent-admin 监听 :8080，PostgreSQL / Redis / etcd 已就绪。',
      action: healthOk ? null : { label: '查看系统状态', onClick: () => onNavigate('status') },
    },
    {
      done: Boolean(auth),
      title: '登录换取开发 JWT',
      desc: '演示环境内置 admin（发布/管理）、developer（调试/创建）、viewer（只读）。',
      action: { label: auth ? '切换账号' : '立即登录', onClick: onOpenLogin },
    },
    {
      done: agents.length > 0,
      title: '创建并发布一个可测试的 Agent',
      desc: '发布后版本会被冻结并生成 SHA-256 指纹。未配置真实 LLM Key 时会自动用 Mock LLM 跑通计算器调用。',
      action: {
        label: canPublish ? '前往 Agent 管理' : '查看 Agent',
        onClick: () => onNavigate('agents'),
      },
    },
    {
      done: false,
      title: '进入对话调试观察完整 ReAct 事件流',
      desc: '发送“帮我算一下 (2+3)*4”，右侧时间线会实时展示 thought、tool_call、tool_result、done 与 event_seq。',
      action: { label: '打开对话调试', onClick: () => onNavigate('chat') },
    },
  ];

  async function quickStartDemo() {
    if (!auth) {
      onOpenLogin();
      return;
    }
    if (!canPublish) {
      notify('warning', '一键发布需要 ADMIN 角色，请先点击左侧“切换”登录 admin/admin。');
      return;
    }
    setCreatingDemo(true);
    try {
      const demoName = `demo-calc-${Date.now().toString().slice(-4)}`;
      const created = await api.createAgent(auth.token, {
        name: demoName,
        systemPrompt: '你是 Aegis 演示助手，遇到数学问题请调用 calculator 工具后回答。',
        model: 'deepseek-chat',
        temperature: 0.2,
        toolIds: [1, 2],
        kbIds: [],
        mcpServers: [],
        mode: 'single',
        maxIterations: 8,
      });
      await api.publishAgent(auth.token, created.id, 1);
      await onReload();
      notify('success', `已创建并发布演示 Agent「${demoName}」（ID=${created.id}），即将前往对话调试。`);
      onNavigate('chat');
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '创建演示 Agent 失败');
    } finally {
      setCreatingDemo(false);
    }
  }

  return (
    <div className="space-y-6">
      <section className="rounded-xl border border-[#E4E7EC] bg-white p-6">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="max-w-2xl">
            <Badge tone="blue">Aegis Agent Runtime</Badge>
            <h2 className="mt-2.5 text-xl font-semibold text-[#14181F]">
              五分钟跑通一次完整的持久化 Agent 对话
            </h2>
            <p className="mt-2 text-sm leading-6 text-[#616B78]">
              这里把 Agent 执行拆成可审计、可恢复的步骤流。不需要填 LLM API Key，也能在本地用内置 Mock LLM 完整体验
              ReAct 工具调用、SSE 断点续传、人工确认（HITL）、动态工具目录与知识库入库链路。
            </p>
          </div>
          <button
            type="button"
            onClick={quickStartDemo}
            disabled={creatingDemo}
            className="inline-flex shrink-0 items-center gap-2 rounded-lg bg-[#1D4ED8] px-4 py-2.5 text-sm font-medium text-white hover:bg-[#1E40AF] disabled:opacity-50"
          >
            <Sparkles className="h-4 w-4" />
            {creatingDemo ? '正在创建...' : '一键创建演示 Agent'}
          </button>
        </div>
      </section>

      <section className="rounded-xl border border-[#E4E7EC] bg-white p-6">
        <h3 className="text-sm font-semibold text-[#14181F]">上手检查清单</h3>
        <div className="mt-4 divide-y divide-[#EEF0F4]">
          {steps.map((s, idx) => (
            <div key={s.title} className="flex items-start justify-between gap-4 py-3.5 first:pt-0 last:pb-0">
              <div className="flex items-start gap-3">
                {s.done ? (
                  <CheckCircle2 className="mt-0.5 h-5 w-5 shrink-0 text-[#0F766E]" />
                ) : (
                  <Circle className="mt-0.5 h-5 w-5 shrink-0 text-[#98A2B3]" />
                )}
                <div>
                  <div className="text-sm font-medium text-[#14181F]">
                    {idx + 1}. {s.title}
                  </div>
                  <p className="mt-0.5 text-xs leading-5 text-[#616B78]">{s.desc}</p>
                </div>
              </div>
              {s.action && (
                <button
                  type="button"
                  onClick={s.action.onClick}
                  className="shrink-0 rounded-lg border border-[#D0D5DD] bg-white px-3 py-1.5 text-xs font-medium text-[#344054] hover:bg-[#F9FAFB]"
                >
                  {s.action.label}
                </button>
              )}
            </div>
          ))}
        </div>
      </section>

      <section className="grid gap-4 md:grid-cols-4">
        {[
          { id: 'chat' as NavPage, title: '对话调试', desc: '实时观察 ReAct 时间线、审批危险工具、测试断线续传。', icon: MessageSquareCode },
          { id: 'agents' as NavPage, title: 'Agent 管理', desc: '配置单 Agent 或 Supervisor 模式，版本发布后不可变。', icon: Bot },
          { id: 'tools' as NavPage, title: '工具与 MCP', desc: '通过 Outbox → etcd 下发 HTTP 工具和 MCP 服务。', icon: Wrench },
          { id: 'knowledge' as NavPage, title: '知识库 RAG', desc: '上传 Markdown 文档异步切片、向量化写入 pgvector。', icon: BookOpen },
        ].map((card) => {
          const Icon = card.icon;
          return (
            <button
              key={card.id}
              type="button"
              onClick={() => onNavigate(card.id)}
              className="group flex flex-col justify-between rounded-xl border border-[#E4E7EC] bg-white p-4 text-left transition hover:border-[#C7D7FE] hover:bg-[#FAFCFF]"
            >
              <div>
                <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-[#EFF4FF] text-[#1D4ED8]">
                  <Icon className="h-4 w-4" />
                </div>
                <div className="mt-3 text-sm font-semibold text-[#14181F]">{card.title}</div>
                <p className="mt-1 text-xs leading-5 text-[#616B78]">{card.desc}</p>
              </div>
              <div className="mt-3 inline-flex items-center gap-1 text-xs font-medium text-[#1D4ED8]">
                打开
                <ArrowRight className="h-3.5 w-3.5 transition-transform group-hover:translate-x-0.5" />
              </div>
            </button>
          );
        })}
      </section>
    </div>
  );
}

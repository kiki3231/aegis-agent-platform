import type { ReactNode } from 'react';
import {
  Compass,
  MessageSquareCode,
  Bot,
  Wrench,
  BookOpen,
  Activity,
  LogOut,
  UserCheck,
  Shield,
} from 'lucide-react';
import type { AuthSession, NavPage } from '../types';
import { Badge } from './Badge';

const NAV_ITEMS: { id: NavPage; label: string; icon: typeof Compass; hint: string }[] = [
  { id: 'guide', label: '快速引导', icon: Compass, hint: '上手清单与一键演示' },
  { id: 'chat', label: '对话调试', icon: MessageSquareCode, hint: 'SSE 事件流与 HITL' },
  { id: 'agents', label: 'Agent 管理', icon: Bot, hint: '创建、版本与发布冻结' },
  { id: 'tools', label: '工具与 MCP', icon: Wrench, hint: '动态下发与热接入' },
  { id: 'knowledge', label: '知识库 RAG', icon: BookOpen, hint: 'Markdown 切片入库' },
  { id: 'status', label: '系统状态', icon: Activity, hint: '健康检查与机制说明' },
];

export function Layout({
  page,
  onNavigate,
  auth,
  healthOk,
  onOpenLogin,
  onLogout,
  children,
}: {
  page: NavPage;
  onNavigate: (p: NavPage) => void;
  auth: AuthSession | null;
  healthOk: boolean | null;
  onOpenLogin: () => void;
  onLogout: () => void;
  children: ReactNode;
}) {
  const current = NAV_ITEMS.find((i) => i.id === page) ?? NAV_ITEMS[0];

  return (
    <div className="flex min-h-screen bg-[#F6F7F9]">
      <aside className="sticky top-0 flex h-screen w-56 shrink-0 flex-col border-r border-[#E4E7EC] bg-white px-3 py-4">
        <div className="mb-5 flex items-center gap-2.5 px-2">
          <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-[#1D4ED8] text-white">
            <Shield className="h-4.5 w-4.5" />
          </div>
          <div className="min-w-0">
            <div className="truncate text-sm font-semibold text-[#14181F]">Aegis Console</div>
            <div className="text-[11px] text-[#616B78]">Agent Runtime 控制面</div>
          </div>
        </div>

        <nav className="flex-1 space-y-1">
          {NAV_ITEMS.map((item) => {
            const Icon = item.icon;
            const active = page === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onNavigate(item.id)}
                className={`flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-sm transition ${
                  active
                    ? 'bg-[#EFF4FF] font-medium text-[#1D4ED8]'
                    : 'text-[#475467] hover:bg-[#F2F4F7] hover:text-[#14181F]'
                }`}
              >
                <Icon className="h-4 w-4 shrink-0" />
                <span className="truncate">{item.label}</span>
              </button>
            );
          })}
        </nav>

        <div className="mt-4 space-y-2 border-t border-[#E4E7EC] pt-3">
          <div className="flex items-center justify-between px-2 text-xs text-[#616B78]">
            <span>控制面健康</span>
            {healthOk === null ? (
              <Badge tone="neutral">检测中</Badge>
            ) : healthOk ? (
              <Badge tone="teal">正常</Badge>
            ) : (
              <Badge tone="red">离线</Badge>
            )}
          </div>
          {auth ? (
            <div className="rounded-lg border border-[#E4E7EC] bg-[#F9FAFB] p-2.5">
              <div className="flex items-center justify-between gap-1">
                <div className="flex min-w-0 items-center gap-1.5">
                  <UserCheck className="h-3.5 w-3.5 shrink-0 text-[#1D4ED8]" />
                  <span className="truncate text-xs font-semibold text-[#14181F]">{auth.username}</span>
                </div>
                <button
                  type="button"
                  onClick={onOpenLogin}
                  className="text-[11px] text-[#1D4ED8] hover:underline"
                >
                  切换
                </button>
              </div>
              <div className="mt-1.5 flex items-center justify-between">
                <Badge tone="blue">{auth.roles.join(', ') || 'USER'}</Badge>
                <button
                  type="button"
                  onClick={onLogout}
                  className="flex items-center gap-1 text-[11px] text-[#616B78] hover:text-[#B91C1C]"
                  title="退出登录"
                >
                  <LogOut className="h-3 w-3" />
                  退出
                </button>
              </div>
            </div>
          ) : (
            <button
              type="button"
              onClick={onOpenLogin}
              className="w-full rounded-lg bg-[#1D4ED8] px-3 py-2 text-xs font-medium text-white hover:bg-[#1E40AF]"
            >
              登录控制台
            </button>
          )}
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-20 flex h-14 shrink-0 items-center justify-between border-b border-[#E4E7EC] bg-white/90 px-6 backdrop-blur">
          <div className="flex items-baseline gap-3">
            <h1 className="text-base font-semibold text-[#14181F]">{current.label}</h1>
            <span className="text-xs text-[#616B78]">{current.hint}</span>
          </div>
          {!auth && (
            <button
              type="button"
              onClick={onOpenLogin}
              className="rounded-lg border border-[#C7D7FE] bg-[#EFF4FF] px-3 py-1.5 text-xs font-medium text-[#1D4ED8] hover:bg-[#E0EAFF]"
            >
              先登录换取 JWT
            </button>
          )}
        </header>

        <main className="mx-auto w-full max-w-6xl flex-1 px-6 py-6">{children}</main>
      </div>
    </div>
  );
}

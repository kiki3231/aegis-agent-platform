import { useCallback, useEffect, useState } from 'react';
import { api, loadAuth, saveAuth } from './api';
import { Layout } from './components/Layout';
import { AuthModal } from './components/AuthModal';
import { ToastStack } from './components/Toast';
import { GuidePage } from './pages/GuidePage';
import { ChatPage } from './pages/ChatPage';
import { AgentsPage } from './pages/AgentsPage';
import { ToolsMcpPage } from './pages/ToolsMcpPage';
import { KnowledgePage } from './pages/KnowledgePage';
import { StatusPage } from './pages/StatusPage';
import type {
  AgentEntity,
  AuthSession,
  KnowledgeBaseEntity,
  McpServerEntity,
  NavPage,
  ToastMessage,
  ToolEntity,
} from './types';

export default function App() {
  const [page, setPage] = useState<NavPage>('guide');
  const [auth, setAuth] = useState<AuthSession | null>(() => loadAuth());
  const [loginOpen, setLoginOpen] = useState(false);
  const [healthOk, setHealthOk] = useState<boolean | null>(null);

  const [agents, setAgents] = useState<AgentEntity[]>([]);
  const [tools, setTools] = useState<ToolEntity[]>([]);
  const [mcps, setMcps] = useState<McpServerEntity[]>([]);
  const [kbs, setKbs] = useState<KnowledgeBaseEntity[]>([]);
  const [toasts, setToasts] = useState<ToastMessage[]>([]);

  const notify = useCallback((tone: ToastMessage['tone'], text: string) => {
    const id = `${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
    setToasts((prev) => [...prev.slice(-3), { id, tone, text }]);
    window.setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, 4500);
  }, []);

  const checkHealth = useCallback(async () => {
    try {
      const res = await api.health();
      setHealthOk(res?.status === 'UP');
    } catch {
      setHealthOk(false);
    }
  }, []);

  const loadWorkspaceData = useCallback(async () => {
    if (!auth) {
      setAgents([]);
      setTools([]);
      setMcps([]);
      setKbs([]);
      return;
    }
    try {
      const [a, t, m, k] = await Promise.all([
        api.listAgents(auth.token),
        api.listTools(auth.token),
        api.listMcpServers(auth.token),
        api.listKnowledgeBases(auth.token),
      ]);
      setAgents(a);
      setTools(t);
      setMcps(m);
      setKbs(k);
    } catch (err) {
      const msg = err instanceof Error ? err.message : '加载数据失败';
      if (msg.includes('401')) {
        saveAuth(null);
        setAuth(null);
        setLoginOpen(true);
      }
      notify('error', msg);
    }
  }, [auth, notify]);

  useEffect(() => {
    void checkHealth();
  }, [checkHealth]);

  useEffect(() => {
    void loadWorkspaceData();
  }, [loadWorkspaceData]);

  function handleLogout() {
    saveAuth(null);
    setAuth(null);
    notify('info', '已退出登录');
  }

  return (
    <Layout
      page={page}
      onNavigate={setPage}
      auth={auth}
      healthOk={healthOk}
      onOpenLogin={() => setLoginOpen(true)}
      onLogout={handleLogout}
    >
      {page === 'guide' && (
        <GuidePage
          auth={auth}
          healthOk={healthOk}
          agents={agents}
          onNavigate={setPage}
          onOpenLogin={() => setLoginOpen(true)}
          onReload={loadWorkspaceData}
          notify={notify}
        />
      )}
      {page === 'chat' && (
        <ChatPage
          auth={auth}
          agents={agents}
          onOpenLogin={() => setLoginOpen(true)}
          notify={notify}
        />
      )}
      {page === 'agents' && (
        <AgentsPage
          auth={auth}
          agents={agents}
          tools={tools}
          kbs={kbs}
          mcps={mcps}
          onReload={loadWorkspaceData}
          onOpenLogin={() => setLoginOpen(true)}
          notify={notify}
        />
      )}
      {page === 'tools' && (
        <ToolsMcpPage
          auth={auth}
          tools={tools}
          mcps={mcps}
          onReload={loadWorkspaceData}
          onOpenLogin={() => setLoginOpen(true)}
          notify={notify}
        />
      )}
      {page === 'knowledge' && (
        <KnowledgePage
          auth={auth}
          kbs={kbs}
          onReload={loadWorkspaceData}
          onOpenLogin={() => setLoginOpen(true)}
          notify={notify}
        />
      )}
      {page === 'status' && <StatusPage healthOk={healthOk} onCheckHealth={checkHealth} />}

      <AuthModal
        open={loginOpen}
        canClose={true}
        onClose={() => setLoginOpen(false)}
        onSuccess={(session) => {
          setAuth(session);
          notify('success', `已登录为 ${session.username}（${session.roles.join(', ')}）`);
        }}
      />

      <ToastStack
        toasts={toasts}
        onDismiss={(id) => setToasts((prev) => prev.filter((t) => t.id !== id))}
      />
    </Layout>
  );
}

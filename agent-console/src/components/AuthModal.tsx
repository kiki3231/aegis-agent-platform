import { useState } from 'react';
import { ShieldCheck, X } from 'lucide-react';
import { api } from '../api';
import type { AuthSession } from '../types';

const DEV_PRESETS = [
  { username: 'admin', password: 'admin', desc: '全部权限（可发布 Agent、注册 stdio MCP）' },
  { username: 'developer', password: 'developer', desc: '开发调试（创建 Agent、对话、上传文档）' },
  { username: 'viewer', password: 'viewer', desc: '只读访问（查看 Agent、工具与知识库）' },
];

export function AuthModal({
  open,
  canClose,
  onClose,
  onSuccess,
}: {
  open: boolean;
  canClose: boolean;
  onClose: () => void;
  onSuccess: (session: AuthSession) => void;
}) {
  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('admin');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  if (!open) return null;

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setLoading(true);
    setError('');
    try {
      const session = await api.login(username.trim(), password);
      onSuccess(session);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '登录失败');
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-[#14181F]/35 p-4 backdrop-blur-[2px]">
      <div className="w-full max-w-md rounded-xl border border-[#E4E7EC] bg-white p-6 shadow-xl">
        <div className="flex items-start justify-between">
          <div className="flex items-center gap-2.5">
            <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-[#1D4ED8] text-white">
              <ShieldCheck className="h-5 w-5" />
            </div>
            <div>
              <h2 className="text-base font-semibold text-[#14181F]">登录 Aegis 控制台</h2>
              <p className="text-xs text-[#616B78]">开发模式换取 JWT（生产请关闭 dev-login 并接入 IdP）</p>
            </div>
          </div>
          {canClose && (
            <button
              type="button"
              onClick={onClose}
              className="rounded-md p-1 text-[#616B78] hover:bg-[#F2F4F7]"
              aria-label="关闭"
            >
              <X className="h-4 w-4" />
            </button>
          )}
        </div>

        <div className="mt-4 grid grid-cols-3 gap-2">
          {DEV_PRESETS.map((p) => {
            const active = username === p.username && password === p.password;
            return (
              <button
                key={p.username}
                type="button"
                onClick={() => {
                  setUsername(p.username);
                  setPassword(p.password);
                  setError('');
                }}
                className={`rounded-lg border px-2.5 py-2 text-left transition ${
                  active
                    ? 'border-[#1D4ED8] bg-[#EFF4FF] text-[#1D4ED8]'
                    : 'border-[#E4E7EC] bg-[#F9FAFB] text-[#344054] hover:border-[#C7D7FE]'
                }`}
              >
                <div className="text-xs font-semibold">{p.username}</div>
                <div className="mt-0.5 line-clamp-2 text-[11px] leading-3.5 text-[#616B78]">
                  {p.username === 'admin' ? '发布/管理' : p.username === 'developer' ? '调试/开发' : '仅查看'}
                </div>
              </button>
            );
          })}
        </div>

        <form onSubmit={submit} className="mt-4 space-y-3">
          <div>
            <label className="mb-1 block text-xs font-medium text-[#344054]">用户名</label>
            <input
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8] focus:ring-2 focus:ring-[#1D4ED8]/15"
              placeholder="admin / developer / viewer"
              required
            />
          </div>
          <div>
            <label className="mb-1 block text-xs font-medium text-[#344054]">密码</label>
            <input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8] focus:ring-2 focus:ring-[#1D4ED8]/15"
              required
            />
          </div>

          {error && (
            <div className="rounded-lg border border-[#FECACA] bg-[#FEF2F2] px-3 py-2 text-xs text-[#B91C1C]">
              {error}
            </div>
          )}

          <button
            type="submit"
            disabled={loading}
            className="w-full rounded-lg bg-[#1D4ED8] px-4 py-2.5 text-sm font-medium text-white hover:bg-[#1E40AF] disabled:opacity-50"
          >
            {loading ? '正在换取令牌...' : '登录并进入控制台'}
          </button>
        </form>
      </div>
    </div>
  );
}

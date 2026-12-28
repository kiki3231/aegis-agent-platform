import { useEffect, useState } from 'react';
import { Plus, Upload, RefreshCw, FileText } from 'lucide-react';
import { api, ApiError, hasRole } from '../api';
import type { AuthSession, KbDocumentEntity, KnowledgeBaseEntity } from '../types';
import { Badge, statusTone } from '../components/Badge';

export function KnowledgePage({
  auth,
  kbs,
  onReload,
  onOpenLogin,
  notify,
}: {
  auth: AuthSession | null;
  kbs: KnowledgeBaseEntity[];
  onReload: () => Promise<void>;
  onOpenLogin: () => void;
  notify: (tone: 'success' | 'error' | 'info' | 'warning', text: string) => void;
}) {
  const [selectedKbId, setSelectedKbId] = useState<number | null>(kbs[0]?.id ?? null);
  const [docs, setDocs] = useState<KbDocumentEntity[]>([]);
  const [newKbName, setNewKbName] = useState('');
  const [title, setTitle] = useState('');
  const [source, setSource] = useState('console-upload');
  const [externalId, setExternalId] = useState('');
  const [content, setContent] = useState('# 示例文档\n\n这里填写 Markdown 正文，提交后经 Kafka doc.ingest 异步切片并写入 pgvector。');
  const [uploading, setUploading] = useState(false);

  const canWrite = hasRole(auth, 'DEVELOPER', 'ADMIN');

  useEffect(() => {
    if (!selectedKbId && kbs[0]) setSelectedKbId(kbs[0].id);
  }, [kbs, selectedKbId]);

  useEffect(() => {
    if (!auth || !selectedKbId) {
      setDocs([]);
      return;
    }
    void loadDocs(selectedKbId);
  }, [auth, selectedKbId]);

  async function loadDocs(kbId: number) {
    if (!auth) return;
    try {
      const list = await api.listDocuments(auth.token, kbId);
      setDocs(list);
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '加载文档列表失败');
    }
  }

  async function createKb(e: React.FormEvent) {
    e.preventDefault();
    if (!auth) return onOpenLogin();
    try {
      const created = await api.createKnowledgeBase(auth.token, {
        name: newKbName.trim(),
        embedModel: 'text-embedding-3-small',
      });
      setNewKbName('');
      await onReload();
      setSelectedKbId(created.id);
      notify('success', `已创建知识库「${created.name}」`);
    } catch (err) {
      notify('error', err instanceof Error ? err.message : '创建知识库失败');
    }
  }

  async function uploadDoc(e: React.FormEvent) {
    e.preventDefault();
    if (!auth) return onOpenLogin();
    if (!selectedKbId) {
      notify('warning', '请先创建并选择一个知识库。');
      return;
    }
    setUploading(true);
    try {
      await api.uploadDocument(auth.token, selectedKbId, {
        title: title.trim(),
        content,
        source: source.trim() || 'console',
        externalId: externalId.trim() || undefined,
        contentType: 'markdown',
      });
      setTitle('');
      setExternalId('');
      await loadDocs(selectedKbId);
      notify('success', '文档已投递至 Kafka doc.ingest，请稍候点击刷新查看切片状态。');
    } catch (err) {
      if (err instanceof ApiError && err.documentExternalId) setExternalId(err.documentExternalId);
      notify('error', err instanceof Error ? err.message : '上传文档失败');
    } finally {
      setUploading(false);
    }
  }

  function handleFilePick(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    if (!file) return;
    if (!title) setTitle(file.name.replace(/\.md$/i, ''));
    const reader = new FileReader();
    reader.onload = () => setContent(String(reader.result ?? ''));
    reader.readAsText(file, 'utf-8');
  }

  return (
    <div className="grid gap-4 lg:grid-cols-12">
      <section className="space-y-4 lg:col-span-4">
        <div className="rounded-xl border border-[#E4E7EC] bg-white">
          <div className="border-b border-[#EEF0F4] px-4 py-3 text-sm font-semibold text-[#14181F]">
            知识库 ({kbs.length})
          </div>
          <div className="divide-y divide-[#EEF0F4]">
            {kbs.length === 0 ? (
              <div className="p-5 text-center text-xs text-[#616B78]">暂无知识库，请在下方新建。</div>
            ) : (
              kbs.map((kb) => {
                const active = selectedKbId === kb.id;
                return (
                  <button
                    key={kb.id}
                    type="button"
                    onClick={() => setSelectedKbId(kb.id)}
                    className={`flex w-full items-center justify-between px-4 py-3 text-left transition ${
                      active ? 'bg-[#EFF4FF]' : 'hover:bg-[#F9FAFB]'
                    }`}
                  >
                    <div>
                      <div className={`text-sm font-medium ${active ? 'text-[#1D4ED8]' : 'text-[#14181F]'}`}>
                        {kb.name}
                      </div>
                      <div className="font-mono text-[11px] text-[#616B78]">
                        ID: {kb.id} · {kb.embedModel}
                      </div>
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </div>

        <form onSubmit={createKb} className="space-y-2.5 rounded-xl border border-[#E4E7EC] bg-white p-4">
          <div className="text-sm font-semibold text-[#14181F]">新建知识库</div>
          <input
            required
            value={newKbName}
            onChange={(e) => setNewKbName(e.target.value)}
            placeholder="知识库名称（如 runbook）"
            className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
          />
          <button
            type="submit"
            disabled={!canWrite}
            className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-[#1D4ED8] px-3 py-2 text-xs font-medium text-white hover:bg-[#1E40AF] disabled:opacity-50"
          >
            <Plus className="h-3.5 w-3.5" />
            创建知识库
          </button>
        </form>
      </section>

      <section className="space-y-4 lg:col-span-8">
        <form onSubmit={uploadDoc} className="space-y-3 rounded-xl border border-[#E4E7EC] bg-white p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="text-sm font-semibold text-[#14181F]">上传 Markdown 文档</h3>
              <p className="text-xs text-[#616B78]">
                仅支持 Markdown（异步链路：Admin → Kafka → agent-ingest → pgvector，不阻塞在线对话）。
              </p>
            </div>
            <label className="cursor-pointer rounded-lg border border-[#D0D5DD] bg-[#F9FAFB] px-3 py-1.5 text-xs font-medium text-[#344054] hover:bg-[#EEF0F4]">
              选择 .md 文件
              <input type="file" accept=".md,.markdown,.txt" className="hidden" onChange={handleFilePick} />
            </label>
          </div>
          <div className="grid gap-3 md:grid-cols-3">
            <input
              required
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="文档标题 *"
              className="rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
            />
            <input
              value={source}
              onChange={(e) => setSource(e.target.value)}
              placeholder="来源标识（可选）"
              className="rounded-lg border border-[#D0D5DD] px-3 py-2 text-sm outline-none focus:border-[#1D4ED8]"
            />
            <input
              value={externalId}
              onChange={(e) => setExternalId(e.target.value)}
              placeholder="externalId 幂等键（可选）"
              className="rounded-lg border border-[#D0D5DD] px-3 py-2 font-mono text-xs outline-none focus:border-[#1D4ED8]"
            />
          </div>
          <textarea
            required
            rows={5}
            value={content}
            onChange={(e) => setContent(e.target.value)}
            className="w-full rounded-lg border border-[#D0D5DD] px-3 py-2 font-mono text-xs leading-5 outline-none focus:border-[#1D4ED8]"
          />
          <div className="flex justify-end">
            <button
              type="submit"
              disabled={!canWrite || uploading || !selectedKbId}
              className="inline-flex items-center gap-1.5 rounded-lg bg-[#1D4ED8] px-4 py-2 text-xs font-medium text-white hover:bg-[#1E40AF] disabled:opacity-50"
            >
              <Upload className="h-3.5 w-3.5" />
              {uploading ? '正在投递...' : '上传并异步入库'}
            </button>
          </div>
        </form>

        <div className="rounded-xl border border-[#E4E7EC] bg-white">
          <div className="flex items-center justify-between border-b border-[#EEF0F4] px-4 py-3">
            <span className="text-sm font-semibold text-[#14181F]">文档列表</span>
            {selectedKbId && (
              <button
                type="button"
                onClick={() => void loadDocs(selectedKbId)}
                className="inline-flex items-center gap-1 text-xs text-[#1D4ED8] hover:underline"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                刷新状态
              </button>
            )}
          </div>
          {docs.length === 0 ? (
            <div className="p-6 text-center text-xs text-[#616B78]">当前知识库暂无文档。</div>
          ) : (
            <div className="divide-y divide-[#EEF0F4]">
              {docs.map((d) => (
                <div key={d.id} className="flex items-center justify-between gap-3 px-4 py-3">
                  <div className="flex min-w-0 items-center gap-2.5">
                    <FileText className="h-4 w-4 shrink-0 text-[#616B78]" />
                    <div className="min-w-0">
                      <div className="truncate text-sm font-medium text-[#14181F]">{d.title}</div>
                      <div className="truncate font-mono text-[11px] text-[#616B78]">
                        id={d.id} · source={d.source || '-'} · ext={d.externalId || '-'}
                      </div>
                    </div>
                  </div>
                  <Badge tone={statusTone(d.status)}>{d.status}</Badge>
                </div>
              ))}
            </div>
          )}
        </div>
      </section>
    </div>
  );
}

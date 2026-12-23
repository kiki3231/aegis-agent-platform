import { RefreshCw, ShieldCheck, Layers, Lock, Repeat, AlertOctagon } from 'lucide-react';
import { Badge } from '../components/Badge';

const CONCEPTS = [
  {
    icon: Lock,
    title: 'Redis Lease + Fencing（Fail-Closed）',
    desc: '每个 run 必须先拿到 Redis 独占租约与单调递增 fencing token。Redis 不可用时拒绝执行；写入事件时存储层会校验 token，续租失败立即取消执行上下文。',
  },
  {
    icon: AlertOctagon,
    title: '工具 UNKNOWN 禁止盲目重试',
    desc: '有副作用的工具一旦超时或结果不确定，审计状态机会落为 UNKNOWN 并阻断自动重试，要求人工核对，防止重复扣款或重复发单。',
  },
  {
    icon: Repeat,
    title: 'at-least-once 与 Last-Event-ID 续传',
    desc: '所有流式事件按单调递增 event_seq 落 PostgreSQL。网络断线后凭 Last-Event-ID 或 resumeFromSeq 拉回缺失事件，客户端按 seq 去重。',
  },
  {
    icon: Layers,
    title: '单层 Supervisor 委派',
    desc: 'Supervisor 仅能向下委派一层 Worker（delegate_to_*），Worker 的 Checkpoints 与主任务完全隔离，共享 token 与并发硬限。',
  },
];

export function StatusPage({
  healthOk,
  onCheckHealth,
}: {
  healthOk: boolean | null;
  onCheckHealth: () => Promise<void>;
}) {
  return (
    <div className="space-y-6">
      <section className="rounded-xl border border-[#E4E7EC] bg-white p-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#EFF4FF] text-[#1D4ED8]">
              <ShieldCheck className="h-5 w-5" />
            </div>
            <div>
              <div className="text-sm font-semibold text-[#14181F]">agent-admin 控制面健康状态</div>
              <div className="text-xs text-[#616B78]">探测端点：GET /actuator/health</div>
            </div>
          </div>
          <div className="flex items-center gap-2.5">
            {healthOk === null ? (
              <Badge tone="neutral">检测中</Badge>
            ) : healthOk ? (
              <Badge tone="teal">UP（正常）</Badge>
            ) : (
              <Badge tone="red">DOWN（不可达）</Badge>
            )}
            <button
              type="button"
              onClick={() => void onCheckHealth()}
              className="inline-flex items-center gap-1.5 rounded-lg border border-[#D0D5DD] bg-white px-3 py-1.5 text-xs font-medium text-[#344054] hover:bg-[#F9FAFB]"
            >
              <RefreshCw className="h-3.5 w-3.5" />
              重新检测
            </button>
          </div>
        </div>
      </section>

      <section className="grid gap-4 md:grid-cols-2">
        {CONCEPTS.map((c) => {
          const Icon = c.icon;
          return (
            <div key={c.title} className="rounded-xl border border-[#E4E7EC] bg-white p-5">
              <div className="flex items-center gap-2">
                <Icon className="h-4 w-4 text-[#1D4ED8]" />
                <h3 className="text-sm font-semibold text-[#14181F]">{c.title}</h3>
              </div>
              <p className="mt-2 text-xs leading-5 text-[#616B78]">{c.desc}</p>
            </div>
          );
        })}
      </section>

      <section className="rounded-xl border border-[#E4E7EC] bg-white p-5">
        <h3 className="text-sm font-semibold text-[#14181F]">本地常用端口速查</h3>
        <div className="mt-3 grid gap-2 text-xs md:grid-cols-3">
          {[
            ['控制台 / Admin HTTP', 'http://localhost:8080'],
            ['Engine gRPC / Envoy LB', 'localhost:50051 / :50050'],
            ['Engine Readyz / Metrics', 'http://localhost:9091/readyz'],
            ['Ingest Healthz', 'http://localhost:9093/healthz'],
            ['Prometheus', 'http://localhost:9090'],
            ['Grafana', 'http://localhost:3000'],
          ].map(([label, addr]) => (
            <div key={label} className="rounded-lg border border-[#EEF0F4] bg-[#F9FAFB] px-3 py-2">
              <div className="text-[#616B78]">{label}</div>
              <div className="mt-0.5 font-mono text-[#14181F]">{addr}</div>
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}

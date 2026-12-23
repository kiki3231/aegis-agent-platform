import type { ReactNode } from 'react';

type Tone = 'neutral' | 'blue' | 'teal' | 'amber' | 'red';

const STYLES: Record<Tone, string> = {
  neutral: 'bg-[#EEF0F4] text-[#475467] border-[#E4E7EC]',
  blue: 'bg-[#EFF4FF] text-[#1D4ED8] border-[#C7D7FE]',
  teal: 'bg-[#ECFDF5] text-[#0F766E] border-[#A7F3D0]',
  amber: 'bg-[#FFFBEB] text-[#B45309] border-[#FDE68A]',
  red: 'bg-[#FEF2F2] text-[#B91C1C] border-[#FECACA]',
};

export function Badge({ tone = 'neutral', children }: { tone?: Tone; children: ReactNode }) {
  return (
    <span
      className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-xs font-medium leading-4 ${STYLES[tone]}`}
    >
      {children}
    </span>
  );
}

export function statusTone(status: string): Tone {
  const s = status.toLowerCase();
  if (['published', 'done', 'active', 'up', 'ready', 'ok', 'succeeded'].includes(s)) return 'teal';
  if (['pending', 'processing', 'draft', 'inactive', 'waiting_confirm'].includes(s)) return 'amber';
  if (['failed', 'error', 'down', 'cancelled'].includes(s)) return 'red';
  if (['supervisor', 'mcp', 'running'].includes(s)) return 'blue';
  return 'neutral';
}

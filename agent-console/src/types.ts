export type Role = 'ADMIN' | 'DEVELOPER' | 'VIEWER';

export interface AuthSession {
  username: string;
  token: string;
  roles: Role[];
}

export interface AgentEntity {
  id: number;
  name: string;
  createdAt?: string;
}

export interface AgentVersionEntity {
  id: number;
  agentId: number;
  version: number;
  systemPrompt: string;
  model: string;
  temperature: number;
  toolIds: number[];
  kbIds: number[];
  mcpServers: string[];
  workers: string;
  mode: 'single' | 'supervisor' | string;
  maxIterations: number;
  status: 'draft' | 'published' | 'archived' | string;
  definitionHash: string;
  createdAt?: string;
}

export interface ToolEntity {
  id: number;
  name: string;
  description: string;
  type: 'builtin' | 'http' | 'mcp' | string;
  schema: string;
  endpoint?: string | null;
  timeoutMs: number;
  requiresConfirmation: boolean;
  idempotencyKey?: string | null;
  readOnly: boolean;
  authSecretRef?: string | null;
  createdAt?: string;
}

export interface McpServerEntity {
  id: number;
  name: string;
  transport: 'stdio' | 'streamable_http' | 'sse' | string;
  endpoint: string;
  authConfig?: string;
  status: 'active' | 'inactive' | 'failed' | string;
  createdAt?: string;
}

export interface KnowledgeBaseEntity {
  id: number;
  name: string;
  embedModel: string;
  createdAt?: string;
}

export interface KbDocumentEntity {
  id: number;
  kbId: number;
  title: string;
  source: string;
  status: 'pending' | 'processing' | 'done' | 'failed' | string;
  externalId: string;
  createdAt?: string;
}

export type SseEventType =
  | 'session'
  | 'thought'
  | 'tool_call'
  | 'tool_result'
  | 'confirm_request'
  | 'token'
  | 'done'
  | 'error'
  | 'unknown';

export interface TimelineEvent {
  uid: string;
  type: SseEventType;
  seq?: number;
  raw: string;
  data: Record<string, unknown>;
  timestamp: string;
}

export interface ChatMessage {
  id: string;
  role: 'user' | 'assistant' | 'error';
  content: string;
  meta?: string;
}

export type NavPage = 'guide' | 'chat' | 'agents' | 'tools' | 'knowledge' | 'status';

export interface ToastMessage {
  id: string;
  tone: 'info' | 'success' | 'warning' | 'error';
  text: string;
}

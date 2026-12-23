import type {
  AgentEntity,
  AgentVersionEntity,
  AuthSession,
  KbDocumentEntity,
  KnowledgeBaseEntity,
  McpServerEntity,
  Role,
  SseEventType,
  ToolEntity,
} from './types';

const STORAGE_KEY = 'aegis_console_auth_v1';

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export function loadAuth(): AuthSession | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as AuthSession;
    if (!parsed.token || !parsed.username) return null;
    return parsed;
  } catch {
    return null;
  }
}

export function saveAuth(session: AuthSession | null): void {
  if (!session) {
    localStorage.removeItem(STORAGE_KEY);
  } else {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(session));
  }
}

export function hasRole(auth: AuthSession | null, ...roles: Role[]): boolean {
  if (!auth) return false;
  return roles.some((r) => auth.roles.includes(r));
}

function translateHttpError(status: number, rawText: string): string {
  let detail = rawText.trim();
  try {
    const parsed = JSON.parse(rawText) as { message?: string; error?: string };
    detail = parsed.message || parsed.error || detail;
  } catch {
    // 非 JSON 原样保留
  }
  if (status === 401) return `未授权或登录已过期（401）：请重新登录。${detail ? ` 详情：${detail}` : ''}`;
  if (status === 403) return `权限不足（403）：当前角色无法执行此操作。${detail ? ` 详情：${detail}` : ''}`;
  if (status === 404) return `资源不存在（404）：${detail || '请检查 ID 是否正确'}`;
  if (status === 409) return `资源冲突（409）：${detail || '名称已存在'}`;
  if (status === 503) return `下游服务不可用（503）：${detail || '请确认中间件与服务已启动'}`;
  return detail ? `HTTP ${status}：${detail}` : `请求失败（HTTP ${status}）`;
}

async function request<T>(path: string, token?: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {
    ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
    ...(init?.headers as Record<string, string> | undefined),
  };
  if (token) {
    headers.Authorization = `Bearer ${token}`;
  }
  const resp = await fetch(path, { ...init, headers });
  if (!resp.ok) {
    const txt = await resp.text();
    throw new ApiError(resp.status, translateHttpError(resp.status, txt));
  }
  if (resp.status === 204) return undefined as T;
  const text = await resp.text();
  if (!text) return undefined as T;
  return JSON.parse(text) as T;
}

export const api = {
  async health(): Promise<{ status: string }> {
    return request<{ status: string }>('/actuator/health');
  },

  async login(username: string, password: string): Promise<AuthSession> {
    const data = await request<{ access_token: string; roles: Role[] }>('/api/v1/auth/token', undefined, {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    });
    const session: AuthSession = {
      username,
      token: data.access_token,
      roles: data.roles ?? [],
    };
    saveAuth(session);
    return session;
  },

  listAgents(token: string) {
    return request<AgentEntity[]>('/api/v1/agents', token);
  },

  listAgentVersions(token: string, agentId: number) {
    return request<AgentVersionEntity[]>(`/api/v1/agents/${agentId}/versions`, token);
  },

  createAgent(
    token: string,
    payload: {
      name: string;
      systemPrompt: string;
      model: string;
      temperature: number;
      toolIds: number[];
      kbIds: number[];
      mcpServers: string[];
      mode: 'single' | 'supervisor';
      maxIterations: number;
      workers?: unknown[];
    }
  ) {
    return request<AgentEntity>('/api/v1/agents', token, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  createAgentVersion(
    token: string,
    agentId: number,
    payload: {
      systemPrompt?: string;
      model?: string;
      temperature?: number;
      toolIds?: number[];
      kbIds?: number[];
      mcpServers?: string[];
      mode?: 'single' | 'supervisor';
      maxIterations?: number;
      workers?: unknown[];
    }
  ) {
    return request<AgentVersionEntity>(`/api/v1/agents/${agentId}`, token, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  },

  publishAgent(token: string, agentId: number, version: number) {
    return request<AgentVersionEntity>(`/api/v1/agents/${agentId}/publish`, token, {
      method: 'POST',
      body: JSON.stringify({ version }),
    });
  },

  listTools(token: string) {
    return request<ToolEntity[]>('/api/v1/tools', token);
  },

  registerTool(
    token: string,
    payload: {
      name: string;
      description: string;
      type: string;
      schema: string;
      endpoint?: string;
      timeoutMs: number;
      requiresConfirmation: boolean;
      readOnly: boolean;
      idempotencyKey?: string;
      authSecretRef?: string;
    }
  ) {
    return request<ToolEntity>('/api/v1/tools', token, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  listMcpServers(token: string) {
    return request<McpServerEntity[]>('/api/v1/mcp-servers', token);
  },

  upsertMcpServer(
    token: string,
    payload: {
      name: string;
      transport: 'stdio' | 'streamable_http' | 'sse';
      endpoint: string;
      status: 'active' | 'inactive' | 'failed';
      args?: string[];
      env?: string[];
      dir?: string;
      supervise?: boolean;
      disableStandaloneSse?: boolean;
      authSecretRef?: string;
    }
  ) {
    return request<McpServerEntity>('/api/v1/mcp-servers', token, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  deleteMcpServer(token: string, name: string) {
    return request<void>(`/api/v1/mcp-servers/${encodeURIComponent(name)}`, token, {
      method: 'DELETE',
    });
  },

  listKnowledgeBases(token: string) {
    return request<KnowledgeBaseEntity[]>('/api/v1/knowledge-bases', token);
  },

  createKnowledgeBase(token: string, payload: { name: string; embedModel: string }) {
    return request<KnowledgeBaseEntity>('/api/v1/knowledge-bases', token, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  listDocuments(token: string, kbId: number) {
    return request<KbDocumentEntity[]>(`/api/v1/knowledge-bases/${kbId}/documents`, token);
  },

  uploadDocument(
    token: string,
    kbId: number,
    payload: { title: string; content: string; source?: string; externalId?: string; contentType?: string }
  ) {
    return request<Record<string, unknown>>(`/api/v1/knowledge-bases/${kbId}/documents`, token, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  confirmToolCall(
    token: string,
    payload: { sessionId: string; callId: string; approved: boolean; reason: string }
  ) {
    return request<{ ok: boolean }>('/api/v1/chat/confirm', token, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  cancelSession(token: string, sessionId: string) {
    return request<{ ok: boolean; session_id: string }>(
      `/api/v1/sessions/${encodeURIComponent(sessionId)}/cancel`,
      token,
      { method: 'POST' }
    );
  },

  async streamChat(
    token: string,
    body: {
      agentId: number;
      sessionId?: string | null;
      message: string;
      requestId?: string | null;
      runId?: string | null;
      resumeFromSeq?: number | null;
    },
    opts: {
      lastEventId?: string;
      signal?: AbortSignal;
      onEvent: (evt: { type: SseEventType; seq?: number; raw: string }) => void;
    }
  ): Promise<void> {
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
      Authorization: `Bearer ${token}`,
    };
    if (opts.lastEventId) {
      headers['Last-Event-ID'] = opts.lastEventId;
    }

    const resp = await fetch('/api/v1/chat', {
      method: 'POST',
      headers,
      body: JSON.stringify(body),
      signal: opts.signal,
    });
    if (!resp.ok) {
      const txt = await resp.text();
      throw new ApiError(resp.status, translateHttpError(resp.status, txt));
    }
    if (!resp.body) {
      throw new Error('响应不包含 SSE 流，请确认后端服务状态。');
    }

    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    let eventName = 'unknown';
    let eventId: number | undefined;
    let sawDone = false;

    const dispatch = (line: string) => {
      if (line === '') {
        eventName = 'unknown';
        eventId = undefined;
        return;
      }
      if (line.startsWith('event:')) {
        eventName = line.slice(6).trim();
      } else if (line.startsWith('id:')) {
        const parsed = Number(line.slice(3).trim());
        if (Number.isFinite(parsed) && parsed > 0) {
          eventId = parsed;
        }
      } else if (line.startsWith('data:')) {
        const raw = line.slice(5).trim();
        const type = normalizeEventType(eventName);
        if (type === 'done') sawDone = true;
        opts.onEvent({ type, seq: eventId, raw });
      }
    };

    try {
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        const lines = buffer.split(/\r?\n/);
        buffer = lines.pop() ?? '';
        for (const line of lines) {
          dispatch(line);
        }
      }
      if (buffer.trim()) {
        dispatch(buffer);
      }
    } catch (err) {
      if (opts.signal?.aborted) return;
      const msg = String(err instanceof Error ? err.message : err);
      if (sawDone && /network|fetch|load failed/i.test(msg)) return;
      throw err;
    }
  },
};

function normalizeEventType(name: string): SseEventType {
  switch (name) {
    case 'session':
    case 'thought':
    case 'tool_call':
    case 'tool_result':
    case 'confirm_request':
    case 'token':
    case 'done':
    case 'error':
      return name;
    default:
      return 'unknown';
  }
}

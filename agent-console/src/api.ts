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
  documentExternalId?: string;
  constructor(status: number, message: string, documentExternalId?: string) {
    super(message);
    this.status = status;
    this.documentExternalId = documentExternalId;
  }
}

export function loadAuth(): AuthSession | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (parsed === null || typeof parsed !== 'object') return null;
    const session = parsed as Record<string, unknown>;
    if (typeof session.token !== 'string' || !session.token.trim()
      || typeof session.username !== 'string' || !session.username.trim()
      || !Array.isArray(session.roles)
      || !session.roles.every((role): role is Role =>
        role === 'ADMIN' || role === 'DEVELOPER' || role === 'VIEWER')) return null;
    return { token: session.token, username: session.username, roles: session.roles };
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
    let documentExternalId: string | undefined;
    const encoded = resp.headers.get('X-Document-External-Id');
    if (encoded) {
      try {
        documentExternalId = decodeURIComponent(encoded.replace(/\+/g, ' '));
      } catch {
        documentExternalId = undefined;
      }
    }
    throw new ApiError(resp.status, translateHttpError(resp.status, txt), documentExternalId);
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
    let schema: unknown;
    try {
      schema = JSON.parse(payload.schema);
    } catch {
      throw new Error('Schema 必须是有效的 JSON 对象。');
    }
    if (schema === null || typeof schema !== 'object' || Array.isArray(schema)) {
      throw new Error('Schema 必须是有效的 JSON 对象。');
    }
    return request<ToolEntity>('/api/v1/tools', token, {
      method: 'POST',
      body: JSON.stringify({ ...payload, schema }),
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

  async uploadDocument(
    token: string,
    kbId: number,
    payload: { title: string; content: string; source?: string; externalId?: string; contentType?: string }
  ) {
    const externalId = payload.externalId?.trim() || Array.from(
      crypto.getRandomValues(new Uint8Array(16)), (value) => value.toString(16).padStart(2, '0')
    ).join('');
    try {
      return await request<Record<string, unknown>>(`/api/v1/knowledge-bases/${kbId}/documents`, token, {
        method: 'POST',
        body: JSON.stringify({ ...payload, externalId }),
      });
    } catch (error) {
      if (error instanceof ApiError) {
        error.documentExternalId ??= externalId;
        throw error;
      }
      throw new ApiError(0, error instanceof Error ? error.message : String(error), externalId);
    }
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
    let eventData: string[] = [];
    let sawTerminal = false;

    const dispatch = (line: string) => {
      if (line === '') {
        if (eventData.length > 0) {
          if (eventName === 'stream_complete') {
            sawTerminal = true;
          } else {
            const type = normalizeEventType(eventName);
            if (type === 'done' || type === 'error') sawTerminal = true;
            opts.onEvent({ type, seq: eventId, raw: eventData.join('\n') });
          }
        }
        eventName = 'unknown';
        eventId = undefined;
        eventData = [];
        return;
      }
      if (line.startsWith(':')) return;
      const separator = line.indexOf(':');
      const field = separator < 0 ? line : line.slice(0, separator);
      const value = separator < 0 ? '' : line.slice(separator + 1).replace(/^ /, '');
      if (field === 'event') {
        eventName = value;
      } else if (field === 'id') {
        const parsed = Number(value);
        if (Number.isSafeInteger(parsed) && parsed > 0) {
          eventId = parsed;
        }
      } else if (field === 'data') {
        eventData.push(value);
      }
    };

    try {
      while (true) {
        const { done, value } = await reader.read();
        buffer += done ? decoder.decode() : decoder.decode(value, { stream: true });
        const lineBreak = /\r\n|\r|\n/g;
        let start = 0;
        let match: RegExpExecArray | null;
        while ((match = lineBreak.exec(buffer)) !== null) {
          if (!done && match[0] === '\r' && lineBreak.lastIndex === buffer.length) break;
          dispatch(buffer.slice(start, match.index));
          start = lineBreak.lastIndex;
        }
        buffer = buffer.slice(start);
        if (done) break;
      }
      if (!sawTerminal && !opts.signal?.aborted) {
        throw new Error('SSE 流在完成前中断，可使用最后的事件序号重试续传。');
      }
    } catch (err) {
      if (opts.signal?.aborted) return;
      const msg = String(err instanceof Error ? err.message : err);
      if (sawTerminal && /network|fetch|load failed/i.test(msg)) return;
      throw err;
    } finally {
      reader.releaseLock();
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

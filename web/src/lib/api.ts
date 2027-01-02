import type { PromptFile, SysStats, ZenithConfig } from '../types/zenith';

export interface ServerInfo {
  status: string;
  server: string;
  transport: string;
  config_path?: string;
  socket_path?: string;
  [key: string]: unknown;
}

export type ConfigResponse = ZenithConfig & {
  path?: string;
};

export interface OkResponse {
  ok: boolean;
}

export interface SavePromptResponse {
  ok: boolean;
  size: number;
}

export interface GroupNotesResponse {
  jid?: string;
  content: string;
  updated?: string;
}

export interface ExportAIRawResponse {
  path?: string;
  filename?: string;
  [key: string]: unknown;
}

export interface ServerStatusResponse {
  running: boolean;
}

async function parseErrorMessage(response: Response): Promise<string> {
  const fallback = `HTTP ${response.status} ${response.statusText}`.trim();
  try {
    const text = await response.text();
    if (!text) return fallback;
    try {
      const json = JSON.parse(text) as { error?: unknown; message?: unknown };
      if (typeof json.error === 'string' && json.error) return json.error;
      if (typeof json.message === 'string' && json.message) return json.message;
    } catch {
      return text;
    }
    return text;
  } catch {
    return fallback;
  }
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (init?.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const response = await fetch(url, { ...init, headers });
  if (!response.ok) {
    throw new Error(await parseErrorMessage(response));
  }
  if (response.status === 204) {
    return undefined as T;
  }
  const text = await response.text();
  if (!text) {
    return null as T;
  }
  return JSON.parse(text) as T;
}

export function rpc<T = unknown>(method: string, params?: unknown): Promise<T> {
  return requestJSON<T>(`/api/rpc/${encodeURIComponent(method)}`, {
    method: 'POST',
    body: params === undefined ? undefined : JSON.stringify(params),
  });
}

export function fetchInfo(): Promise<ServerInfo> {
  return requestJSON<ServerInfo>('/api/info');
}

export function fetchSysStats(): Promise<SysStats> {
  return requestJSON<SysStats>('/api/sysstats');
}

export function fetchConfig(): Promise<ConfigResponse> {
  return requestJSON<ConfigResponse>('/api/config');
}

export function saveConfig(cfg: ZenithConfig): Promise<OkResponse> {
  const payload: ZenithConfig = {
    OpenAI: cfg.OpenAI,
    CommandCode: cfg.CommandCode,
    WhatsApp: cfg.WhatsApp,
    History: cfg.History,
    Prompt: cfg.Prompt,
    TUI: cfg.TUI,
    Tinyfish: cfg.Tinyfish,
    Media: cfg.Media,
    Sandbox: cfg.Sandbox,
  };
  return requestJSON<OkResponse>('/api/config', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export function fetchPrompts(): Promise<PromptFile[]> {
  return requestJSON<PromptFile[]>('/api/prompts');
}

export function fetchPromptFile(name: string): Promise<PromptFile> {
  return requestJSON<PromptFile>(`/api/prompts/${encodeURIComponent(name)}`);
}

export function savePromptFile(name: string, content: string): Promise<SavePromptResponse> {
  return requestJSON<SavePromptResponse>(`/api/prompts/${encodeURIComponent(name)}`, {
    method: 'POST',
    body: JSON.stringify({ content }),
  });
}

export function fetchGroupNotes(jid: string): Promise<GroupNotesResponse> {
  return requestJSON<GroupNotesResponse>(`/api/group-notes/${encodeURIComponent(jid)}`);
}

export function saveGroupNotes(jid: string, content: string): Promise<OkResponse> {
  return requestJSON<OkResponse>(`/api/group-notes/${encodeURIComponent(jid)}`, {
    method: 'POST',
    body: JSON.stringify({ content }),
  });
}

export function clearGroupNotes(jid: string): Promise<OkResponse> {
  return requestJSON<OkResponse>(`/api/group-notes/${encodeURIComponent(jid)}`, {
    method: 'DELETE',
  });
}

export function exportAIRaw(direction: string, payload: string): Promise<ExportAIRawResponse> {
  return requestJSON<ExportAIRawResponse>('/api/airaw/export', {
    method: 'POST',
    body: JSON.stringify({ direction, payload }),
  });
}

export function startServer(): Promise<ServerStatusResponse> {
  return requestJSON<ServerStatusResponse>('/api/server/start', { method: 'POST' });
}

export function stopServer(): Promise<ServerStatusResponse> {
  return requestJSON<ServerStatusResponse>('/api/server/stop', { method: 'POST' });
}

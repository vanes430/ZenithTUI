export type TabId = 'dashboard' | 'config' | 'manage' | 'prompts' | 'airaw';

export type WAStatus = 0 | 1 | 2; // 0 = Pairing, 1 = Connected, 2 = Disconnected

export interface QRCodeEvent {
  type: 'qr';
  code: string;
}

export interface StatusEvent {
  type: 'status';
  status: WAStatus;
  detail?: string;
  bot_number?: string;
}

export interface ChatEvent {
  type: 'chat';
  user: string;
  role: 'user' | 'assistant' | string;
  content: string;
  timestamp?: string;
}

export interface LogEvent {
  type: 'log';
  level: string;
  message: string;
  at?: string;
  link?: string;
}

export interface CacheMetricsEvent {
  type: 'metrics';
  requests?: number;
  cached_tokens?: number;
  prompt_tokens?: number;
  completion_tokens?: number;
  avg_tps?: number;
}

export interface WorkerStatusEvent {
  type: 'worker';
  busy?: number;
  queued?: number;
}

export interface AIRawEvent {
  type: 'airaw';
  at?: string;
  user?: string;
  direction?: 'REQ' | 'RES' | string;
  model?: string;
  summary?: string;
  payload?: string;
}

export type ZenithEvent =
  | QRCodeEvent
  | StatusEvent
  | ChatEvent
  | LogEvent
  | CacheMetricsEvent
  | WorkerStatusEvent
  | AIRawEvent;

export interface LogEntry {
  id: number;
  level: string;
  message: string;
  at: string;
  link?: string;
  repeat: number;
  expanded: boolean;
}

export interface CacheMetrics {
  requests: number;
  cached_tokens: number;
  prompt_tokens: number;
  completion_tokens: number;
  avg_tps: number;
}

export interface WorkerStatus {
  busy: number;
  queued: number;
}

export interface ManageUserItem {
  UserID: string;
  Name: string;
  Messages: number;
  EstTokens: number;
  HasMemory: boolean;
  UpdatedAt: string;
  UserMsgs: number;
  BotMsgs: number;
}

export interface ManageGroupItem {
  JID: string;
  Name: string;
  Unlocked: boolean;
  NotesChars: number;
  NotesUpdated: string;
}

export interface SysStats {
  mem_used_mb: number;
  mem_total_mb: number;
  mem_pct: number;
  load1: number;
  load5: number;
  load15: number;
  uptime_sec: number;
  proc_alloc_mb: number;
  proc_sys_mb: number;
  proc_pct: number;
  goroutines: number;
}

export interface ZenithConfig {
  OpenAI: {
    APIKey: string;
    BaseURL: string;
    Model: string;
    MaxTokens: number;
    MaxReplyTokens: number;
    PromptCacheKeyPrefix: string;
    ReasoningEffort: string;
  };
  CommandCode: {
    Enabled: boolean;
    BaseURL: string;
    APIKey: string;
    Model: string;
    ModelPeakTime: string;
    ModelOffPeak: string;
    ReasoningEffort: string;
  };
  WhatsApp: {
    DBPath: string;
    DebounceMS: number;
    QRSize: string;
  };
  History: {
    Dir: string;
    MaxMessages: number;
    CompactThresholdTokens: number;
    CompactKeepTokens: number;
  };
  Prompt: {
    SystemFile: string;
  };
  TUI: {
    MaxLogs: number;
  };
  Tinyfish: {
    APIKey: string;
  };
  Media: {
    BaseURL: string;
    APIKey: string;
    Model: string;
  };
  Sandbox: {
    MaxMB: number;
    TempTTLHours: number;
  };
}

export interface PromptFile {
  name: string;
  size: number;
  content: string;
}

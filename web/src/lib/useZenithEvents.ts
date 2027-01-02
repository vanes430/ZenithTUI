import { useCallback, useEffect, useRef, useState } from 'react';
import { fetchSysStats } from './api';
import type {
  AIRawEvent,
  CacheMetrics,
  ChatEvent,
  LogEntry,
  SysStats,
  WAStatus,
  WorkerStatus,
  ZenithEvent,
} from '../types/zenith';

const MAX_LOGS = 1000;
const MAX_SESSIONS = 20;
const MAX_AI_RAW = 100;
const DEFAULT_QR_SIZE = '300x300';

const INITIAL_METRICS: CacheMetrics = {
  requests: 0,
  cached_tokens: 0,
  prompt_tokens: 0,
  completion_tokens: 0,
  avg_tps: 0,
};

const INITIAL_WORKER: WorkerStatus = {
  busy: 0,
  queued: 0,
};

function logCoalescible(level: string): boolean {
  const lower = level.toLowerCase();
  return lower !== 'in' && lower !== 'out' && lower !== 'in_blocked';
}

function statusLabel(status: WAStatus): string {
  switch (status) {
    case 0:
      return 'Pairing';
    case 1:
      return 'Connected';
    default:
      return 'Disconnected';
  }
}

function buildQRLink(code: string): string {
  return `https://api.qrserver.com/v1/create-qr-code/?size=${DEFAULT_QR_SIZE}&data=${encodeURIComponent(code)}`;
}

function appendLogEntry(
  prev: LogEntry[],
  nextIdRef: React.MutableRefObject<number>,
  level: string,
  message: string,
  at?: string,
  link?: string,
): LogEntry[] {
  const timestamp = at && at.length > 0 ? at : new Date().toISOString();
  const last = prev[prev.length - 1];
  if (
    logCoalescible(level) &&
    last !== undefined &&
    last.level === level &&
    last.message === message
  ) {
    const updatedLast: LogEntry = {
      ...last,
      repeat: last.repeat < 2 ? 2 : last.repeat + 1,
      at: timestamp,
      link: link && link.length > 0 ? link : last.link,
    };
    return [...prev.slice(0, -1), updatedLast];
  }

  const id = nextIdRef.current++;
  const entry: LogEntry = {
    id,
    level,
    message,
    at: timestamp,
    link: link && link.length > 0 ? link : undefined,
    repeat: 0,
    expanded: false,
  };
  const next = [...prev, entry];
  if (next.length > MAX_LOGS) {
    return next.slice(next.length - MAX_LOGS);
  }
  return next;
}

export interface ZenithState {
  sseConnected: boolean;
  status: WAStatus;
  statusDetail: string;
  botNumber: string;
  qrCode: string;
  qrLink: string;
  logs: LogEntry[];
  sessions: ChatEvent[];
  metrics: CacheMetrics;
  worker: WorkerStatus;
  aiRaw: AIRawEvent[];
  sysStats: SysStats | null;
  clearLogs: () => void;
  appendLocalLog: (level: string, message: string, link?: string) => void;
  toggleLogExpanded: (id: number) => void;
  clearAIRaw: () => void;
}

export function useZenithEvents(): ZenithState {
  const [sseConnected, setSseConnected] = useState(false);
  const [status, setStatus] = useState<WAStatus>(2);
  const [statusDetail, setStatusDetail] = useState('');
  const [botNumber, setBotNumber] = useState('');
  const [qrCode, setQrCode] = useState('');
  const [qrLink, setQrLink] = useState('');
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [sessions, setSessions] = useState<ChatEvent[]>([]);
  const [metrics, setMetrics] = useState<CacheMetrics>(INITIAL_METRICS);
  const [worker, setWorker] = useState<WorkerStatus>(INITIAL_WORKER);
  const [aiRaw, setAIRaw] = useState<AIRawEvent[]>([]);
  const [sysStats, setSysStats] = useState<SysStats | null>(null);

  const nextLogIdRef = useRef(1);

  const appendLocalLog = useCallback((level: string, message: string, link?: string) => {
    setLogs((prev) => appendLogEntry(prev, nextLogIdRef, level, message, undefined, link));
  }, []);

  const clearLogs = useCallback(() => {
    setLogs([]);
  }, []);

  const toggleLogExpanded = useCallback((id: number) => {
    setLogs((prev) =>
      prev.map((entry) => (entry.id === id ? { ...entry, expanded: !entry.expanded } : entry)),
    );
  }, []);

  const clearAIRaw = useCallback(() => {
    setAIRaw([]);
  }, []);

  // SSE subscription to /event
  useEffect(() => {
    const source = new EventSource('/event');

    source.onopen = () => {
      setSseConnected(true);
    };

    source.onerror = () => {
      setSseConnected(false);
    };

    source.onmessage = (event) => {
      let data: ZenithEvent;
      try {
        data = JSON.parse(event.data) as ZenithEvent;
      } catch {
        return;
      }

      switch (data.type) {
        case 'qr': {
          const link = buildQRLink(data.code);
          setStatus(0);
          setQrCode(data.code);
          setQrLink(link);
          setLogs((prev) =>
            appendLogEntry(
              prev,
              nextLogIdRef,
              'info',
              'WhatsApp pairing QR received — Scan QR: [ Click Here ]',
              undefined,
              link,
            ),
          );
          break;
        }
        case 'status': {
          const nextStatus: WAStatus =
            data.status === 0 || data.status === 1 || data.status === 2 ? data.status : 2;
          setStatus(nextStatus);
          if (nextStatus === 1) {
            setQrCode('');
            setQrLink('');
          }
          if (data.bot_number) {
            setBotNumber(data.bot_number);
          }
          if (nextStatus === 2 && data.detail?.toLowerCase() === 'logged out') {
            setBotNumber('');
          }
          if (data.detail) {
            setStatusDetail(data.detail);
          }
          setLogs((prev) =>
            appendLogEntry(
              prev,
              nextLogIdRef,
              'info',
              `WhatsApp ${statusLabel(nextStatus)}: ${data.detail ?? ''}`,
            ),
          );
          break;
        }
        case 'chat': {
          setSessions((prev) => {
            const next = [...prev, data];
            return next.length > MAX_SESSIONS ? next.slice(next.length - MAX_SESSIONS) : next;
          });
          const role = (data.role ?? '').toLowerCase();
          if (role === 'user') {
            setLogs((prev) =>
              appendLogEntry(
                prev,
                nextLogIdRef,
                'in',
                `${data.user}: ${data.content}`,
                data.timestamp,
              ),
            );
          } else if (role === 'assistant') {
            setLogs((prev) =>
              appendLogEntry(
                prev,
                nextLogIdRef,
                'out',
                `${data.user}: ${data.content}`,
                data.timestamp,
              ),
            );
          }
          break;
        }
        case 'log': {
          setLogs((prev) =>
            appendLogEntry(prev, nextLogIdRef, data.level, data.message, data.at, data.link),
          );
          break;
        }
        case 'metrics': {
          setMetrics({
            requests: data.requests ?? 0,
            cached_tokens: data.cached_tokens ?? 0,
            prompt_tokens: data.prompt_tokens ?? 0,
            completion_tokens: data.completion_tokens ?? 0,
            avg_tps: data.avg_tps ?? 0,
          });
          break;
        }
        case 'worker': {
          setWorker({
            busy: data.busy ?? 0,
            queued: data.queued ?? 0,
          });
          break;
        }
        case 'airaw': {
          setAIRaw((prev) => {
            const next = [...prev, data];
            return next.length > MAX_AI_RAW ? next.slice(next.length - MAX_AI_RAW) : next;
          });
          break;
        }
      }
    };

    return () => {
      source.close();
      setSseConnected(false);
    };
  }, []);

  // Poll /api/sysstats every 1s
  useEffect(() => {
    let active = true;
    const poll = async () => {
      try {
        const stats = await fetchSysStats();
        if (active && stats) {
          setSysStats(stats);
        }
      } catch {
        // Ignore transient polling failures while backend is offline/restarting
      }
    };

    void poll();
    const timer = window.setInterval(() => {
      void poll();
    }, 1000);

    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, []);

  return {
    sseConnected,
    status,
    statusDetail,
    botNumber,
    qrCode,
    qrLink,
    logs,
    sessions,
    metrics,
    worker,
    aiRaw,
    sysStats,
    clearLogs,
    appendLocalLog,
    toggleLogExpanded,
    clearAIRaw,
  };
}

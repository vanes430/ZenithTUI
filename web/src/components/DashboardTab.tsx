import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent, KeyboardEvent as ReactKeyboardEvent, MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import { Copy, Search, X } from 'lucide-react';
import { rpc, startServer, stopServer } from '../lib/api';
import type { ZenithState } from '../lib/useZenithEvents';
import type { LogEntry } from '../types/zenith';

type LogFilterKey = 'all' | 'ai' | 'wa' | 'err';

const LOG_FILTERS: ReadonlyArray<{ key: LogFilterKey; label: string }> = [
  { key: 'all', label: 'All' },
  { key: 'ai', label: 'AI' },
  { key: 'wa', label: 'WA' },
  { key: 'err', label: 'Err' },
];

const CLICK_HERE_LABEL = '[ Click Here ]';
const LONG_LOG_THRESHOLD = 140;
const MAX_CMD_HISTORY = 50;
const URL_REGEX = /(https?:\/\/[^\s]+)/g;

function containsLogWord(text: string, word: string): boolean {
  const tokens = text.split(/[^a-z0-9]+/i);
  return tokens.includes(word);
}

function logMatchesFilter(entry: LogEntry, filter: LogFilterKey): boolean {
  const level = entry.level.toLowerCase();
  const message = entry.message.toLowerCase();
  switch (filter) {
    case 'ai':
      if (level === 'out') return true;
      if (level.includes('cache') || message.includes('cache')) return true;
      return containsLogWord(level, 'ai') || containsLogWord(message, 'ai');
    case 'wa':
      if (level === 'in' || level === 'in_blocked') return true;
      if (entry.link) return true;
      for (const word of ['wa', 'qr', 'link', 'whatsapp']) {
        if (containsLogWord(level, word) || containsLogWord(message, word)) {
          return true;
        }
      }
      return false;
    case 'err':
      return level === 'error' || level === 'err' || level === 'warn' || level === 'warning';
    default:
      return true;
  }
}

function logMatchesSearch(entry: LogEntry, query: string): boolean {
  if (!query) return true;
  const haystack = `${entry.level} ${entry.message}`.toLowerCase();
  return haystack.includes(query.toLowerCase());
}

function isMetaLog(entry: LogEntry): boolean {
  if (entry.level.toLowerCase().startsWith('console')) return true;
  const msg = entry.message.toLowerCase();
  return msg.startsWith('[console]') || msg === 'copied to clipboard';
}

function formatTimeHMS(isoOrRaw: string): string {
  const parsed = new Date(isoOrRaw);
  if (Number.isNaN(parsed.getTime())) {
    const match = isoOrRaw.match(/(\d{2}:\d{2}:\d{2})/);
    return match?.[1] ?? isoOrRaw.slice(0, 8);
  }
  const hh = String(parsed.getHours()).padStart(2, '0');
  const mm = String(parsed.getMinutes()).padStart(2, '0');
  const ss = String(parsed.getSeconds()).padStart(2, '0');
  return `${hh}:${mm}:${ss}`;
}

function formatDuration(seconds: number): string {
  const safe = Math.max(0, Math.floor(seconds));
  const hh = String(Math.floor(safe / 3600)).padStart(2, '0');
  const mm = String(Math.floor((safe % 3600) / 60)).padStart(2, '0');
  const ss = String(safe % 60).padStart(2, '0');
  return `${hh}:${mm}:${ss}`;
}

function formatCompactNumber(num: number): string {
  if (num < 1_000) return `${Math.round(num)}`;
  if (num < 1_000_000) return `${(num / 1_000).toFixed(1).replace(/\.0$/, '')}K`;
  if (num < 1_000_000_000) return `${(num / 1_000_000).toFixed(1).replace(/\.0$/, '')}M`;
  return `${(num / 1_000_000_000).toFixed(1).replace(/\.0$/, '')}B`;
}

function thresholdHex(percent: number): string {
  if (percent >= 80) return '#ff5555';
  if (percent >= 60) return '#ffb86c';
  return '#50fa7b';
}

function cacheHitHex(percent: number): string {
  if (percent >= 50) return '#50fa7b';
  if (percent >= 20) return '#ffb86c';
  return '#ff5555';
}

function computeBadge(entry: LogEntry): {
  text: string;
  color: string;
  msgColor: string;
  msgUnderline?: boolean;
  kind: 'in' | 'in_blocked' | 'out' | 'link' | 'other';
} {
  const level = entry.level.toLowerCase();
  const message = entry.message;
  const lowerMsg = message.toLowerCase();

  if (level === 'in') {
    return { text: '→ IN', color: '#50fa7b', msgColor: '#ffffff', kind: 'in' };
  }
  if (level === 'in_blocked') {
    return { text: '→ IN', color: '#ff5555', msgColor: '#a0aed6', kind: 'in_blocked' };
  }
  if (level === 'out') {
    return { text: '← OUT', color: '#bd93f9', msgColor: '#ffffff', kind: 'out' };
  }
  if (entry.link || message.includes('http://') || message.includes('https://')) {
    return {
      text: '[LINK]',
      color: '#8be9fd',
      msgColor: entry.link ? '#ffffff' : '#8be9fd',
      msgUnderline: !entry.link,
      kind: 'link',
    };
  }
  if (level.startsWith('console') || lowerMsg.startsWith('[console]')) {
    return {
      text: '[CNLS]',
      color: '#8be9fd',
      msgColor: '#8be9fd',
      msgUnderline: true,
      kind: 'other',
    };
  }
  if (level.startsWith('ai') || lowerMsg.startsWith('[ai]')) {
    return { text: '[AI  ]', color: '#50fa7b', msgColor: '#ffffff', kind: 'other' };
  }
  if (level.startsWith('wa') || lowerMsg.startsWith('[wa]')) {
    return { text: '[WA  ]', color: '#ffb86c', msgColor: '#ffffff', kind: 'other' };
  }
  if (level === 'warn' || level === 'warning') {
    return { text: '[WARN]', color: '#ffb86c', msgColor: '#ffffff', kind: 'other' };
  }
  if (level === 'error' || level === 'err') {
    return { text: '[ERR ]', color: '#ff5555', msgColor: '#ffffff', kind: 'other' };
  }
  if (level === 'debug') {
    return { text: '[DBG ]', color: '#a0aed6', msgColor: '#dce4f7', kind: 'other' };
  }
  return { text: '[INFO]', color: '#8be9fd', msgColor: '#ffffff', kind: 'other' };
}

function renderInlineLinks(text: string): ReactNode {
  const parts = text.split(URL_REGEX);
  if (parts.length === 1) return text;
  return parts.map((part, idx) => {
    if (part.startsWith('http://') || part.startsWith('https://')) {
      return (
        <a
          key={idx}
          href={part}
          target="_blank"
          rel="noopener noreferrer"
          className="text-[#8be9fd] underline decoration-[#8be9fd]/70 hover:text-white"
        >
          {part}
        </a>
      );
    }
    return part;
  });
}

function renderLogMessage(
  entry: LogEntry,
  kind: 'in' | 'in_blocked' | 'out' | 'link' | 'other',
  msgColor: string,
  msgUnderline?: boolean,
): ReactNode {
  const raw = entry.message;

  if ((kind === 'in' || kind === 'in_blocked' || kind === 'out') && !entry.link) {
    const prefix = kind === 'in' ? '🤖 ' : kind === 'in_blocked' ? '🚫 ' : '';
    const senderColor = kind === 'in_blocked' ? '#dce4f7' : '#8be9fd';
    const colonIdx = raw.indexOf(': ');
    if (colonIdx > 0) {
      const sender = raw.slice(0, colonIdx);
      const body = raw.slice(colonIdx + 2);
      return (
        <>
          {prefix && <span>{prefix}</span>}
          <span style={{ color: senderColor }}>{sender}</span>
          <span style={{ color: msgColor }}>: {body}</span>
        </>
      );
    }
    return (
      <span style={{ color: msgColor }}>
        {prefix}
        {raw}
      </span>
    );
  }

  if (entry.link) {
    const idx = raw.indexOf(CLICK_HERE_LABEL);
    if (idx !== -1) {
      const before = raw.slice(0, idx);
      const after = raw.slice(idx + CLICK_HERE_LABEL.length);
      return (
        <span style={{ color: msgColor }}>
          {before}
          <a
            href={entry.link}
            target="_blank"
            rel="noopener noreferrer"
            className="text-[#8be9fd] underline decoration-[#8be9fd]/80 hover:text-white"
          >
            {CLICK_HERE_LABEL}
          </a>
          {after}
        </span>
      );
    }
    return (
      <span style={{ color: msgColor }}>
        {raw}
        {raw ? ' ' : ''}
        <a
          href={entry.link}
          target="_blank"
          rel="noopener noreferrer"
          className="text-[#8be9fd] underline decoration-[#8be9fd]/80 hover:text-white"
        >
          {CLICK_HERE_LABEL}
        </a>
      </span>
    );
  }

  if (kind === 'link') {
    return <span style={{ color: msgColor }}>{renderInlineLinks(raw)}</span>;
  }

  return (
    <span className={msgUnderline ? 'underline' : undefined} style={{ color: msgColor }}>
      {raw}
    </span>
  );
}

function StatsDivider({ title, color }: { title: string; color: string }) {
  return (
    <div className="flex items-center gap-2 pt-0.5 text-[11px] font-semibold tracking-wider uppercase">
      <span className="shrink-0" style={{ color }}>
        {title}
      </span>
      <span className="h-px flex-1 bg-[#44475a]" />
    </div>
  );
}

function StatsRow({
  label,
  value,
  valueColor,
}: {
  label: string;
  value: ReactNode;
  valueColor?: string;
}) {
  return (
    <div className="flex items-center justify-between gap-2 text-[12px] leading-[1.45]">
      <span className="shrink-0 text-[#dce4f7]">{label}</span>
      <span className="min-w-0 truncate text-right font-medium" style={valueColor ? { color: valueColor } : undefined}>
        {value}
      </span>
    </div>
  );
}

function ProgressBar({ percent, color }: { percent: number; color: string }) {
  const clamped = Math.max(0, Math.min(100, percent));
  return (
    <div className="my-0.5 h-1.5 w-full overflow-hidden rounded-[2px] bg-[#44475a]">
      <div
        className="h-full transition-all duration-300"
        style={{ width: `${clamped}%`, backgroundColor: color }}
      />
    </div>
  );
}

async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fall back to execCommand below
  }
  try {
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(area);
    return ok;
  } catch {
    return false;
  }
}

interface DashboardTabProps {
  zenith: ZenithState;
}

export function DashboardTab({ zenith }: DashboardTabProps) {
  const [logFilter, setLogFilter] = useState<LogFilterKey>('all');
  const [logSearching, setLogSearching] = useState(false);
  const [logSearch, setLogSearch] = useState('');
  const [scrolledUp, setScrolledUp] = useState(false);
  const [copiedNotice, setCopiedNotice] = useState(false);

  const [consoleInput, setConsoleInput] = useState('');
  const [cmdHistory, setCmdHistory] = useState<string[]>([]);
  const [cmdHistIdx, setCmdHistIdx] = useState(-1);
  const [serverBusy, setServerBusy] = useState(false);
  const [serverOverride, setServerOverride] = useState<boolean | null>(null);
  const [pendingAction, setPendingAction] = useState<string | null>(null);

  const logsContainerRef = useRef<HTMLDivElement | null>(null);
  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const consoleInputRef = useRef<HTMLInputElement | null>(null);
  const copyTimerRef = useRef<number | null>(null);
  const pendingTimerRef = useRef<number | null>(null);
  const pendingRef = useRef<{ action: string; until: number } | null>(null);
  const autoScrollRef = useRef(true);

  const serverRunning = serverOverride ?? zenith.sseConnected;
  const isConnected = zenith.status === 1;

  // Reset optimistic server override when SSE state flips to match.
  useEffect(() => {
    if (serverOverride !== null && zenith.sseConnected === serverOverride) {
      setServerOverride(null);
    }
  }, [zenith.sseConnected, serverOverride]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
      if (pendingTimerRef.current !== null) window.clearTimeout(pendingTimerRef.current);
    };
  }, []);

  const flashCopied = useCallback(() => {
    setCopiedNotice(true);
    if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    copyTimerRef.current = window.setTimeout(() => {
      setCopiedNotice(false);
      copyTimerRef.current = null;
    }, 2000);
  }, []);

  const handleCopyText = useCallback(
    async (text: string) => {
      const ok = await copyText(text);
      if (ok) flashCopied();
    },
    [flashCopied],
  );

  const filteredLogs = useMemo(() => {
    return zenith.logs.filter(
      (entry) => logMatchesFilter(entry, logFilter) && logMatchesSearch(entry, logSearch),
    );
  }, [zenith.logs, logFilter, logSearch]);

  const scrollToBottom = useCallback(() => {
    const el = logsContainerRef.current;
    if (!el) return;
    el.scrollTop = el.scrollHeight;
    autoScrollRef.current = true;
    setScrolledUp(false);
  }, []);

  useEffect(() => {
    if (autoScrollRef.current) {
      const el = logsContainerRef.current;
      if (el) {
        el.scrollTop = el.scrollHeight;
      }
    }
  }, [filteredLogs]);

  const handleLogsScroll = useCallback(() => {
    const el = logsContainerRef.current;
    if (!el) return;
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const atBottom = distanceFromBottom <= 24;
    autoScrollRef.current = atBottom;
    setScrolledUp(!atBottom);
  }, []);

  // Global keyboard shortcuts for Dashboard: Ctrl+F search, Alt+F cycle filter, PgUp/PgDn scroll
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === 'f') {
        event.preventDefault();
        setLogSearching(true);
        window.requestAnimationFrame(() => searchInputRef.current?.focus());
        return;
      }
      if (event.altKey && !event.ctrlKey && !event.metaKey && event.key.toLowerCase() === 'f') {
        event.preventDefault();
        setLogFilter((prev) => {
          const idx = LOG_FILTERS.findIndex((f) => f.key === prev);
          return LOG_FILTERS[(idx + 1) % LOG_FILTERS.length]?.key ?? 'all';
        });
        return;
      }
      if (event.key === 'PageUp' || event.key === 'PageDown') {
        const activeTag = document.activeElement?.tagName.toLowerCase();
        if (activeTag === 'textarea') return;
        const el = logsContainerRef.current;
        if (!el) return;
        event.preventDefault();
        const delta = Math.max(80, Math.floor(el.clientHeight * 0.75));
        el.scrollTop += event.key === 'PageUp' ? -delta : delta;
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const guardBusyAction = useCallback(
    (action: string): boolean => {
      if (zenith.worker.busy === 0 && zenith.worker.queued === 0) {
        pendingRef.current = null;
        setPendingAction(null);
        return true;
      }
      const now = Date.now();
      if (pendingRef.current && pendingRef.current.action === action && now < pendingRef.current.until) {
        pendingRef.current = null;
        setPendingAction(null);
        if (pendingTimerRef.current !== null) {
          window.clearTimeout(pendingTimerRef.current);
          pendingTimerRef.current = null;
        }
        return true;
      }
      pendingRef.current = { action, until: now + 5000 };
      setPendingAction(action);
      if (pendingTimerRef.current !== null) window.clearTimeout(pendingTimerRef.current);
      pendingTimerRef.current = window.setTimeout(() => {
        pendingRef.current = null;
        setPendingAction(null);
        pendingTimerRef.current = null;
      }, 5000);
      zenith.appendLocalLog(
        'warn',
        `⚠ ${zenith.worker.busy} worker(s) busy (${zenith.worker.queued} queued) — trigger ${action} again within 5s to force`,
      );
      return false;
    },
    [zenith],
  );

  const doReconnect = useCallback(async () => {
    try {
      await rpc('reconnect');
      zenith.appendLocalLog('info', 'WhatsApp reconnect requested');
    } catch (err) {
      zenith.appendLocalLog('err', `reconnect: ${err instanceof Error ? err.message : String(err)}`);
    }
  }, [zenith]);

  const doDisconnect = useCallback(async () => {
    try {
      await rpc('disconnect');
      zenith.appendLocalLog('info', 'WhatsApp disconnect requested');
    } catch (err) {
      zenith.appendLocalLog('err', `disconnect: ${err instanceof Error ? err.message : String(err)}`);
    }
  }, [zenith]);

  const doStartServer = useCallback(async () => {
    if (serverBusy) return;
    setServerBusy(true);
    zenith.appendLocalLog('info', 'Starting background server…');
    try {
      await startServer();
      setServerOverride(true);
      zenith.appendLocalLog('info', 'Background server started');
    } catch (err) {
      zenith.appendLocalLog('err', `start server: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setServerBusy(false);
    }
  }, [serverBusy, zenith]);

  const doStopServer = useCallback(async () => {
    if (serverBusy) return;
    setServerBusy(true);
    zenith.appendLocalLog('info', 'Stopping background server…');
    try {
      await stopServer();
      setServerOverride(false);
      zenith.appendLocalLog('info', 'Background server stopped');
    } catch (err) {
      zenith.appendLocalLog('err', `stop server: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setServerBusy(false);
    }
  }, [serverBusy, zenith]);

  const doRestart = useCallback(async () => {
    if (serverBusy) return;
    setServerBusy(true);
    zenith.appendLocalLog('info', 'Restarting background server…');
    try {
      await stopServer();
      setServerOverride(false);
      await startServer();
      setServerOverride(true);
      zenith.appendLocalLog('info', 'Background server restarted');
    } catch (err) {
      zenith.appendLocalLog('err', `restart: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setServerBusy(false);
    }
  }, [serverBusy, zenith]);

  const runConsoleCommand = useCallback(
    async (rawLine: string) => {
      const line = rawLine.trim();
      if (!line) return;

      setCmdHistory((prev) => {
        if (prev[prev.length - 1] === line) return prev;
        const next = [...prev, line];
        return next.length > MAX_CMD_HISTORY ? next.slice(next.length - MAX_CMD_HISTORY) : next;
      });
      setCmdHistIdx(-1);

      const lower = line.toLowerCase();
      const parts = lower.split(/\s+/);
      let action = '';
      let force = false;
      if (parts.length === 1 || (parts.length === 2 && (parts[1] === '--force' || parts[1] === '-f'))) {
        if (
          parts[0] === 'restart' ||
          parts[0] === 'quit' ||
          parts[0] === 'reconnect' ||
          parts[0] === 'disconnect'
        ) {
          action = parts[0];
          force = parts.length === 2;
        }
      }

      if (lower === 'help') {
        zenith.appendLocalLog(
          'info',
          'commands: clear sessions reset <user> reset metrics compact <nomor> reconnect disconnect restart quit  |  click the action buttons to restart/reconnect/disconnect/quit',
        );
        return;
      }

      if (lower === 'sessions') {
        try {
          const res = await rpc<{ out?: string }>('sessions');
          const out = res?.out ?? '';
          for (const outLine of out.replace(/\n+$/, '').split('\n')) {
            if (outLine) zenith.appendLocalLog('info', outLine);
          }
        } catch (err) {
          zenith.appendLocalLog('err', `sessions: ${err instanceof Error ? err.message : String(err)}`);
        }
        return;
      }

      if (lower === 'reset metrics') {
        try {
          await rpc('reset_metrics');
          zenith.appendLocalLog('info', 'metrics reset to 0');
        } catch (err) {
          zenith.appendLocalLog('err', `reset metrics: ${err instanceof Error ? err.message : String(err)}`);
        }
        return;
      }

      if (lower === 'reset' || lower.startsWith('reset ')) {
        const target = line.slice('reset'.length).trim();
        if (!target) {
          zenith.appendLocalLog('err', 'usage: reset <user|all>');
          return;
        }
        try {
          const res = await rpc<{ out?: string }>('reset', { target });
          zenith.appendLocalLog('info', res?.out || `reset ${target}`);
        } catch (err) {
          zenith.appendLocalLog('err', `reset: ${err instanceof Error ? err.message : String(err)}`);
        }
        return;
      }

      if (lower === 'compact' || lower.startsWith('compact ')) {
        const target = line.slice('compact'.length).trim();
        if (!target) {
          zenith.appendLocalLog('err', 'usage: compact <nomor>');
          return;
        }
        zenith.appendLocalLog('info', `compacting ${target}…`);
        try {
          const res = await rpc<{ out?: string }>('compact', { target });
          zenith.appendLocalLog('info', res?.out || `compacted ${target}`);
        } catch (err) {
          zenith.appendLocalLog('err', `compact: ${err instanceof Error ? err.message : String(err)}`);
        }
        return;
      }

      if (lower === 'copy') {
        for (let i = zenith.logs.length - 1; i >= 0; i -= 1) {
          const entry = zenith.logs[i];
          if (!entry || isMetaLog(entry)) continue;
          await handleCopyText(entry.message);
          return;
        }
        return;
      }

      if (lower === 'clear') {
        zenith.clearLogs();
        autoScrollRef.current = true;
        setScrolledUp(false);
        return;
      }

      if (action === 'reconnect') {
        if (force || guardBusyAction('reconnect')) {
          await doReconnect();
        }
        return;
      }

      if (action === 'disconnect') {
        if (force || guardBusyAction('disconnect')) {
          await doDisconnect();
        }
        return;
      }

      if (action === 'restart') {
        if (force || guardBusyAction('restart')) {
          await doRestart();
        }
        return;
      }

      if (action === 'quit') {
        if (force || guardBusyAction('quit')) {
          await doStopServer();
        }
        return;
      }

      zenith.appendLocalLog('console', `[console] ${line}`);
    },
    [doDisconnect, doReconnect, doRestart, doStopServer, guardBusyAction, handleCopyText, zenith],
  );

  const handleConsoleSubmit = (event: FormEvent) => {
    event.preventDefault();
    const text = consoleInput;
    setConsoleInput('');
    void runConsoleCommand(text);
  };

  const handleConsoleKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowUp') {
      if (cmdHistory.length === 0) return;
      event.preventDefault();
      const nextIdx = cmdHistIdx === -1 ? cmdHistory.length - 1 : Math.max(0, cmdHistIdx - 1);
      setCmdHistIdx(nextIdx);
      setConsoleInput(cmdHistory[nextIdx] ?? '');
    } else if (event.key === 'ArrowDown') {
      if (cmdHistIdx === -1) return;
      event.preventDefault();
      if (cmdHistIdx + 1 >= cmdHistory.length) {
        setCmdHistIdx(-1);
        setConsoleInput('');
      } else {
        const nextIdx = cmdHistIdx + 1;
        setCmdHistIdx(nextIdx);
        setConsoleInput(cmdHistory[nextIdx] ?? '');
      }
    }
  };

  const handleSearchKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault();
      setLogSearch('');
      setLogSearching(false);
      consoleInputRef.current?.focus();
    } else if (event.key === 'Enter') {
      event.preventDefault();
      if (!logSearch) setLogSearching(false);
      consoleInputRef.current?.focus();
    }
  };

  const handleRowContextMenu = (event: ReactMouseEvent, message: string) => {
    event.preventDefault();
    void handleCopyText(message);
  };

  // Stats calculations
  const stats = zenith.sysStats;
  const hostMemPct = stats?.mem_pct ?? 0;
  const hostMemColor = thresholdHex(hostMemPct);
  const procMemPct =
    stats && stats.proc_sys_mb > 0 ? (stats.proc_alloc_mb / stats.proc_sys_mb) * 100 : 0;
  const procMemColor = thresholdHex(procMemPct);
  const cacheHitRate =
    zenith.metrics.prompt_tokens > 0
      ? (100 * zenith.metrics.cached_tokens) / zenith.metrics.prompt_tokens
      : 0;
  const hitColor = cacheHitHex(cacheHitRate);
  const botNumDisplay = isConnected && zenith.botNumber ? zenith.botNumber : '-';
  const botNumColor = isConnected && zenith.botNumber ? '#50fa7b' : '#ff5555';

  return (
    <div className="flex h-full min-h-0 gap-2 overflow-hidden bg-[#282a36] p-2">
      {/* Left Column: Logs + Console */}
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        {/* Logs Panel */}
        <section className="relative flex min-h-0 flex-1 flex-col border border-[#44475a] bg-[#282a36]">
          {/* Panel Header */}
          <div className="flex h-7 shrink-0 items-center justify-between gap-2 border-b border-[#44475a] bg-[#282a36] px-2 select-none">
            <div className="flex min-w-0 items-center gap-2.5">
              <span className="shrink-0 bg-[#44475a] px-2 py-0.5 text-[11px] font-medium text-[#dce4f7]">
                {scrolledUp ? 'Logs (↑)' : 'Logs'}
              </span>
              <div className="flex items-center gap-2" role="tablist" aria-label="Log filters">
                {LOG_FILTERS.map((filter) => {
                  const active = logFilter === filter.key;
                  return (
                    <button
                      key={filter.key}
                      type="button"
                      role="tab"
                      aria-selected={active}
                      onClick={() => setLogFilter(filter.key)}
                      className={
                        active
                          ? 'cursor-pointer text-[11px] font-bold text-[#8be9fd] underline underline-offset-2'
                          : 'cursor-pointer text-[11px] text-[#a0aed6] transition-colors hover:text-[#dce4f7]'
                      }
                    >
                      {filter.label}
                    </button>
                  );
                })}
              </div>
            </div>

            <div className="flex shrink-0 items-center gap-1.5">
              {copiedNotice && (
                <span className="bg-[#50fa7b] px-2 py-0.5 text-[11px] font-bold text-[#282a36]">
                  ✓ Copied!
                </span>
              )}

              {logSearching || logSearch ? (
                <div className="flex items-center gap-1 bg-[#8be9fd] px-1.5 py-0.5 text-[11px] font-bold text-[#282a36]">
                  <span>/</span>
                  <input
                    ref={searchInputRef}
                    type="text"
                    value={logSearch}
                    onChange={(e) => setLogSearch(e.target.value)}
                    onKeyDown={handleSearchKeyDown}
                    placeholder="search…"
                    aria-label="Search logs"
                    className="w-28 bg-transparent text-[11px] font-bold text-[#282a36] placeholder-[#282a36]/60 outline-none sm:w-40"
                  />
                  <button
                    type="button"
                    onClick={() => {
                      setLogSearch('');
                      setLogSearching(false);
                    }}
                    title="Clear search (Esc)"
                    className="cursor-pointer text-[#282a36] hover:opacity-70"
                  >
                    <X className="h-3 w-3" />
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  onClick={() => {
                    setLogSearching(true);
                    window.requestAnimationFrame(() => searchInputRef.current?.focus());
                  }}
                  title="Search logs (Ctrl+F)"
                  className="flex cursor-pointer items-center gap-1 bg-[#44475a] px-1.5 py-0.5 text-[11px] text-[#dce4f7] transition-colors hover:bg-[#6272a4] hover:text-white"
                >
                  <Search className="h-3 w-3" />
                  <span className="hidden sm:inline">Ctrl+F</span>
                </button>
              )}

              {scrolledUp && (
                <button
                  type="button"
                  onClick={scrollToBottom}
                  className="cursor-pointer bg-[#8be9fd] px-2 py-0.5 text-[11px] font-bold text-[#282a36] transition-opacity hover:opacity-90"
                >
                  [ ↓ Bottom ]
                </button>
              )}
            </div>
          </div>

          {/* Log Stream */}
          <div
            ref={logsContainerRef}
            onScroll={handleLogsScroll}
            className="min-h-0 flex-1 overflow-y-auto px-2 py-1.5 text-[12px] leading-[1.48]"
          >
            {filteredLogs.length === 0 ? (
              <div className="py-1 text-[#a0aed6]">
                {zenith.logs.length === 0 ? 'waiting for events…' : 'no logs match the active filter/search'}
              </div>
            ) : (
              filteredLogs.map((entry) => {
                const badge = computeBadge(entry);
                const isLong = entry.message.length > LONG_LOG_THRESHOLD || entry.message.includes('\n');
                const collapsed = isLong && !entry.expanded;

                return (
                  <div
                    key={entry.id}
                    onContextMenu={(e) => handleRowContextMenu(e, entry.message)}
                    className="group flex items-start gap-1.5 rounded-[2px] px-1 py-px hover:bg-[#44475a]/35"
                    title="Right-click to copy raw message"
                  >
                    <span className="shrink-0 text-[#a0aed6]">{formatTimeHMS(entry.at)}</span>
                    <span
                      className="shrink-0 whitespace-pre font-medium"
                      style={{ color: badge.color }}
                    >
                      {badge.text}
                    </span>

                    <div
                      className={
                        collapsed
                          ? 'min-w-0 flex-1 truncate whitespace-nowrap'
                          : 'min-w-0 flex-1 break-words whitespace-pre-wrap'
                      }
                    >
                      {renderLogMessage(entry, badge.kind, badge.msgColor, badge.msgUnderline)}
                    </div>

                    {entry.repeat >= 2 && (
                      <span className="shrink-0 text-[11px] font-medium text-[#ffb86c]">
                        x{entry.repeat}
                      </span>
                    )}

                    {isLong && (
                      <button
                        type="button"
                        onClick={() => zenith.toggleLogExpanded(entry.id)}
                        className="shrink-0 cursor-pointer bg-[#44475a] px-1.5 text-[10px] leading-[1.5] text-[#dce4f7] hover:bg-[#6272a4] hover:text-white"
                      >
                        {entry.expanded ? '[collapse]' : '[expand]'}
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() => void handleCopyText(entry.message)}
                      title="Copy message"
                      aria-label="Copy log message"
                      className="shrink-0 cursor-pointer p-0.5 text-[#a0aed6] opacity-0 transition-opacity group-hover:opacity-100 hover:text-[#8be9fd]"
                    >
                      <Copy className="h-3 w-3" />
                    </button>
                  </div>
                );
              })
            )}
          </div>
        </section>

        {/* Console Panel */}
        <section className="flex shrink-0 flex-col border border-[#44475a] bg-[#282a36]">
          <div className="flex h-6 items-center border-b border-[#44475a] px-2 select-none">
            <span className="bg-[#44475a] px-2 py-0 text-[11px] font-medium text-[#dce4f7]">
              Console
            </span>
          </div>
          <form onSubmit={handleConsoleSubmit} className="flex items-center px-2.5 py-2">
            <span className="shrink-0 pr-1.5 font-bold text-[#8be9fd] select-none">❯</span>
            <input
              ref={consoleInputRef}
              type="text"
              value={consoleInput}
              onChange={(e) => {
                setConsoleInput(e.target.value);
                setCmdHistIdx(-1);
              }}
              onKeyDown={handleConsoleKeyDown}
              placeholder="help · clear · sessions · compact <user> · reset <user|all>"
              autoComplete="off"
              spellCheck={false}
              aria-label="Console command input"
              className="w-full bg-transparent text-[13px] text-white placeholder-[#a0aed6] caret-[#8be9fd] outline-none"
            />
          </form>
        </section>
      </div>

      {/* Right Column: System & Bot Stats + Actions */}
      <div className="flex w-[24%] min-w-[290px] max-w-[360px] shrink-0 flex-col gap-2">
        {/* System & Bot Panel */}
        <section className="flex min-h-0 flex-1 flex-col border border-[#44475a] bg-[#282a36]">
          <div className="flex h-7 shrink-0 items-center border-b border-[#44475a] px-2 select-none">
            <span className="bg-[#44475a] px-2 py-0.5 text-[11px] font-medium text-[#dce4f7]">
              System &amp; Bot
            </span>
          </div>

          <div className="min-h-0 flex-1 space-y-2.5 overflow-y-auto px-3 py-2.5">
            {/* HOST */}
            <div className="space-y-1">
              <StatsDivider title="HOST" color="#8be9fd" />
              {stats && stats.mem_total_mb > 0 ? (
                <>
                  <StatsRow
                    label="RAM"
                    value={
                      <>
                        <span style={{ color: hostMemColor }}>{Math.round(hostMemPct)}%</span>{' '}
                        <span className="font-normal text-[#dce4f7]">
                          {stats.mem_used_mb}/{stats.mem_total_mb} MB
                        </span>
                      </>
                    }
                  />
                  <ProgressBar percent={hostMemPct} color={hostMemColor} />
                </>
              ) : (
                <StatsRow label="RAM" value="n/a" valueColor="#a0aed6" />
              )}
              <StatsRow
                label="Load"
                value={
                  stats
                    ? `${stats.load1.toFixed(2)} ${stats.load5.toFixed(2)} ${stats.load15.toFixed(2)}`
                    : '-'
                }
                valueColor="#ffb86c"
              />
              <StatsRow
                label="Uptime"
                value={stats ? formatDuration(stats.uptime_sec) : '00:00:00'}
                valueColor="#8be9fd"
              />
            </div>

            {/* BOT */}
            <div className="space-y-1">
              <StatsDivider title="BOT" color="#50fa7b" />
              <StatsRow label="Bot Number" value={botNumDisplay} valueColor={botNumColor} />
              <StatsRow
                label="Process RAM"
                value={
                  <>
                    <span style={{ color: procMemColor }}>{Math.round(procMemPct)}%</span>{' '}
                    <span className="font-normal text-[#dce4f7]">
                      {stats?.proc_alloc_mb ?? 0}/{stats?.proc_sys_mb ?? 0} MB
                    </span>
                  </>
                }
              />
              <ProgressBar percent={procMemPct} color={procMemColor} />
              <StatsRow
                label="Goroutines"
                value={stats?.goroutines ?? 0}
                valueColor="#bd93f9"
              />
              <StatsRow
                label="Sessions"
                value={`${zenith.sessions.length} active`}
                valueColor="#8be9fd"
              />
              <StatsRow
                label="Thread 1"
                value={zenith.worker.busy >= 1 ? '● BUSY' : '○ IDLE'}
                valueColor={zenith.worker.busy >= 1 ? '#ffb86c' : '#50fa7b'}
              />
              <StatsRow
                label="Thread 2"
                value={zenith.worker.busy >= 2 ? '● BUSY' : '○ IDLE'}
                valueColor={zenith.worker.busy >= 2 ? '#ffb86c' : '#50fa7b'}
              />
              <StatsRow
                label="FIFO"
                value={zenith.worker.queued > 0 ? `queue ${zenith.worker.queued}` : '0'}
                valueColor="#8be9fd"
              />
            </div>

            {/* PROMPT CACHE */}
            <div className="space-y-1">
              <StatsDivider title="PROMPT CACHE" color="#ffb86c" />
              <StatsRow
                label="Cache Hit"
                value={`${Math.round(cacheHitRate)}%`}
                valueColor={hitColor}
              />
              <ProgressBar percent={cacheHitRate} color={hitColor} />
              <StatsRow label="Requests" value={zenith.metrics.requests} valueColor="#8be9fd" />
              <StatsRow
                label="Input"
                value={formatCompactNumber(zenith.metrics.prompt_tokens)}
                valueColor="#8be9fd"
              />
              <StatsRow
                label="Output"
                value={formatCompactNumber(zenith.metrics.completion_tokens)}
                valueColor="#50fa7b"
              />
              <StatsRow
                label="Cached"
                value={formatCompactNumber(zenith.metrics.cached_tokens)}
                valueColor="#ffb86c"
              />
              <StatsRow
                label="Avg TPS"
                value={
                  zenith.metrics.avg_tps > 0 ? `${zenith.metrics.avg_tps.toFixed(1)} tok/s` : '-'
                }
                valueColor={zenith.metrics.avg_tps > 0 ? '#50fa7b' : '#ff5555'}
              />
            </div>

            {/* PAIRING */}
            {zenith.qrLink && (
              <div className="space-y-1.5">
                <StatsDivider title="PAIRING" color="#bd93f9" />
                <div className="flex flex-col items-center gap-2 rounded-[3px] border border-[#ffb86c] bg-[#282a36] p-2.5 text-center">
                  <div className="text-[11px] text-[#a0aed6]">Scan to link a device</div>
                  <div className="overflow-hidden rounded-[3px] bg-white p-1.5">
                    <img
                      src={zenith.qrLink}
                      alt="WhatsApp pairing QR code"
                      className="h-36 w-36 object-contain"
                    />
                  </div>
                  <a
                    href={zenith.qrLink}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-[12px] font-medium text-[#8be9fd] underline hover:text-white"
                  >
                    [ Click Here ]
                  </a>
                </div>
              </div>
            )}
          </div>
        </section>

        {/* Actions 3x2 Button Grid */}
        <section className="flex shrink-0 flex-col border border-[#44475a] bg-[#282a36]">
          <div className="flex h-6 items-center border-b border-[#44475a] px-2 select-none">
            <span className="bg-[#44475a] px-2 py-0 text-[11px] font-medium text-[#dce4f7]">
              Actions
            </span>
          </div>

          <div className="grid grid-cols-2 gap-1.5 p-2">
            <button
              type="button"
              disabled={serverBusy}
              onClick={() => {
                if (guardBusyAction('restart')) void doRestart();
              }}
              className={`cursor-pointer bg-[#44475a] px-2 py-1.5 text-center text-[12px] font-medium text-[#ffb86c] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-60 ${
                pendingAction === 'restart' ? 'ring-1 ring-[#ffb86c]' : ''
              }`}
            >
              ↻ Restart
            </button>

            <button
              type="button"
              disabled={serverBusy}
              onClick={() => {
                if (guardBusyAction('quit')) void doStopServer();
              }}
              className={`cursor-pointer bg-[#44475a] px-2 py-1.5 text-center text-[12px] font-medium text-[#ff5555] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-60 ${
                pendingAction === 'quit' ? 'ring-1 ring-[#ff5555]' : ''
              }`}
            >
              ⏻ Quit
            </button>

            <button
              type="button"
              onClick={() => {
                if (guardBusyAction('reconnect')) void doReconnect();
              }}
              className={`cursor-pointer bg-[#44475a] px-2 py-1.5 text-center text-[12px] font-medium text-[#8be9fd] transition-colors hover:bg-[#6272a4] ${
                pendingAction === 'reconnect' ? 'ring-1 ring-[#8be9fd]' : ''
              }`}
            >
              {isConnected ? '⚡ Reconnect' : '⚡ Connect'}
            </button>

            <button
              type="button"
              disabled={!isConnected}
              onClick={() => {
                if (!isConnected) return;
                if (guardBusyAction('disconnect')) void doDisconnect();
              }}
              className={`bg-[#44475a] px-2 py-1.5 text-center text-[12px] font-medium transition-colors ${
                isConnected
                  ? 'cursor-pointer text-[#ff5555] hover:bg-[#6272a4]'
                  : 'cursor-not-allowed text-[#a0aed6] opacity-60'
              } ${pendingAction === 'disconnect' ? 'ring-1 ring-[#ff5555]' : ''}`}
            >
              ⏻ Disconnect
            </button>

            <button
              type="button"
              disabled={serverBusy || serverRunning}
              onClick={() => void doStartServer()}
              className={`bg-[#44475a] px-2 py-1.5 text-center text-[12px] font-medium transition-colors ${
                !serverRunning && !serverBusy
                  ? 'cursor-pointer text-[#50fa7b] hover:bg-[#6272a4]'
                  : 'cursor-not-allowed text-[#a0aed6] opacity-60'
              }`}
            >
              ▶ Start Server
            </button>

            <button
              type="button"
              disabled={serverBusy || !serverRunning}
              onClick={() => void doStopServer()}
              className={`bg-[#44475a] px-2 py-1.5 text-center text-[12px] font-medium transition-colors ${
                serverRunning && !serverBusy
                  ? 'cursor-pointer text-[#ff5555] hover:bg-[#6272a4]'
                  : 'cursor-not-allowed text-[#a0aed6] opacity-60'
              }`}
            >
              ⏹ Stop Server
            </button>
          </div>
        </section>
      </div>
    </div>
  );
}

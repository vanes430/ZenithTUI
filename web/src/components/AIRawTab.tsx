import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { exportAIRaw } from '../lib/api';
import type { ZenithState } from '../lib/useZenithEvents';
import type { AIRawEvent } from '../types/zenith';

type DirectionFilter = 'all' | 'req' | 'res';

const FILTER_CYCLE: ReadonlyArray<DirectionFilter> = ['all', 'req', 'res'];

interface StatusBanner {
  text: string;
  isError: boolean;
}

interface AIRawTabProps {
  zenith: ZenithState;
}

function normalizeDirection(dir?: string): string {
  const upper = (dir ?? '').trim().toUpperCase();
  return upper || 'REQ';
}

function formatEventTime(at?: string): string {
  if (!at) return '--:--:--';
  const date = new Date(at);
  if (Number.isNaN(date.getTime())) {
    const match = at.match(/\d{2}:\d{2}:\d{2}/);
    return match ? match[0] : at.slice(0, 8);
  }
  const hh = String(date.getHours()).padStart(2, '0');
  const mm = String(date.getMinutes()).padStart(2, '0');
  const ss = String(date.getSeconds()).padStart(2, '0');
  return `${hh}:${mm}:${ss}`;
}

function tryPrettyJSON(payload: string): { formatted: string; isJSON: boolean } {
  if (!payload) return { formatted: '', isJSON: false };
  try {
    const parsed: unknown = JSON.parse(payload);
    return { formatted: JSON.stringify(parsed, null, 2), isJSON: true };
  } catch {
    return { formatted: payload, isJSON: false };
  }
}

async function copyText(text: string): Promise<boolean> {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fallback below
    }
  }
  try {
    const el = document.createElement('textarea');
    el.value = text;
    el.style.position = 'fixed';
    el.style.opacity = '0';
    document.body.appendChild(el);
    el.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(el);
    return ok;
  } catch {
    return false;
  }
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export function AIRawTab({ zenith }: AIRawTabProps) {
  const events = zenith.aiRaw;
  const onClear = zenith.clearAIRaw;

  const [filter, setFilter] = useState<DirectionFilter>('all');
  const [search, setSearch] = useState('');
  const [searchFocused, setSearchFocused] = useState(false);
  const [pretty, setPretty] = useState(true);
  const [following, setFollowing] = useState(true);
  const [selectedEventRef, setSelectedEventRef] = useState<AIRawEvent | null>(null);
  const [status, setStatus] = useState<StatusBanner | null>(null);
  const [copyNotice, setCopyNotice] = useState(false);
  const [exporting, setExporting] = useState(false);

  const searchInputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const payloadRef = useRef<HTMLPreElement>(null);
  const copyTimerRef = useRef<number | null>(null);

  const filteredEvents = useMemo(() => {
    const q = search.trim().toLowerCase();
    return events.filter((event) => {
      if (filter !== 'all') {
        if (normalizeDirection(event.direction).toLowerCase() !== filter) {
          return false;
        }
      }
      if (!q) return true;
      const hay = `${event.user ?? ''} ${event.model ?? ''} ${event.summary ?? ''} ${event.direction ?? ''} ${event.payload ?? ''}`.toLowerCase();
      return hay.includes(q);
    });
  }, [events, filter, search]);

  // Display newest entry at top (1:1 TUI parity).
  const displayEvents = useMemo(() => [...filteredEvents].reverse(), [filteredEvents]);

  // Resolve selected display index while preserving follow-newest semantics.
  const selectedDisplayIndex = useMemo(() => {
    if (displayEvents.length === 0) return -1;
    if (following) return 0;
    if (selectedEventRef) {
      const idx = displayEvents.indexOf(selectedEventRef);
      if (idx >= 0) return idx;
    }
    return 0;
  }, [displayEvents, following, selectedEventRef]);

  const selectedEvent =
    selectedDisplayIndex >= 0 ? displayEvents[selectedDisplayIndex] : null;

  // Keep payload scrolled to top when following a newly arrived event.
  useEffect(() => {
    if (following && payloadRef.current) {
      payloadRef.current.scrollTop = 0;
    }
  }, [following, selectedEvent]);

  // Auto-scroll selected row into view during keyboard navigation.
  useEffect(() => {
    if (selectedDisplayIndex < 0 || !listRef.current) return;
    const row = listRef.current.querySelector<HTMLElement>(
      `[data-airaw-idx="${selectedDisplayIndex}"]`,
    );
    row?.scrollIntoView({ block: 'nearest' });
  }, [selectedDisplayIndex]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  const cycleFilter = useCallback(() => {
    setFilter((prev) => {
      const idx = FILTER_CYCLE.indexOf(prev);
      return FILTER_CYCLE[(idx + 1) % FILTER_CYCLE.length] ?? 'all';
    });
    setFollowing(true);
    setSelectedEventRef(null);
  }, []);

  const selectDisplayIndex = useCallback(
    (idx: number) => {
      if (displayEvents.length === 0) return;
      const clamped = Math.max(0, Math.min(displayEvents.length - 1, idx));
      setSelectedEventRef(displayEvents[clamped] ?? null);
      setFollowing(clamped === 0);
      if (payloadRef.current) payloadRef.current.scrollTop = 0;
    },
    [displayEvents],
  );

  const handleClear = useCallback(() => {
    onClear();
    setSelectedEventRef(null);
    setFollowing(true);
    setStatus(null);
  }, [onClear]);

  const renderedPayload = useMemo(() => {
    const raw = (selectedEvent?.payload ?? '').replace(/\r\n/g, '\n').replace(/\r/g, '\n');
    if (!pretty) return { text: raw, isJSON: false };
    const result = tryPrettyJSON(raw);
    return { text: result.formatted, isJSON: result.isJSON };
  }, [selectedEvent, pretty]);

  const handleCopy = useCallback(async () => {
    if (!selectedEvent) {
      setStatus({ text: '✗ no captured event selected', isError: true });
      return;
    }
    const ok = await copyText(renderedPayload.text);
    if (!ok) {
      setStatus({ text: '✗ Failed to copy payload', isError: true });
      return;
    }
    setStatus(null);
    setCopyNotice(true);
    if (copyTimerRef.current !== null) {
      window.clearTimeout(copyTimerRef.current);
    }
    copyTimerRef.current = window.setTimeout(() => {
      setCopyNotice(false);
      copyTimerRef.current = null;
    }, 2000);
  }, [selectedEvent, renderedPayload.text]);

  const handleExport = useCallback(async () => {
    if (!selectedEvent) {
      setStatus({ text: 'no entry selected', isError: true });
      return;
    }
    if (exporting) return;
    setExporting(true);
    setStatus({ text: 'exporting…', isError: false });
    try {
      const dir = normalizeDirection(selectedEvent.direction);
      const res = await exportAIRaw(dir, selectedEvent.payload ?? '');
      const savedPath = res?.path || res?.filename || 'data/exports';
      setStatus({ text: `✓ Saved ${savedPath}`, isError: false });
    } catch (err) {
      setStatus({ text: `✗ ${errorText(err)}`, isError: true });
    } finally {
      setExporting(false);
    }
  }, [selectedEvent, exporting]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.altKey || event.ctrlKey || event.metaKey) return;

      const target = event.target as HTMLElement | null;
      const isSearchTarget = target === searchInputRef.current;
      const isTextInput =
        target instanceof HTMLInputElement ||
        target instanceof HTMLTextAreaElement ||
        target?.isContentEditable;

      if (isSearchTarget) {
        if (event.key === 'Escape') {
          event.preventDefault();
          setSearch('');
          searchInputRef.current?.blur();
        } else if (event.key === 'Enter') {
          event.preventDefault();
          searchInputRef.current?.blur();
        }
        return;
      }

      if (isTextInput) return;

      switch (event.key) {
        case '/':
          event.preventDefault();
          searchInputRef.current?.focus();
          break;
        case 'Escape':
          if (search) {
            event.preventDefault();
            setSearch('');
          }
          break;
        case 'f':
        case 'F':
          event.preventDefault();
          cycleFilter();
          break;
        case 'e':
        case 'E':
          event.preventDefault();
          void handleExport();
          break;
        case 'c':
        case 'C':
          event.preventDefault();
          handleClear();
          break;
        case 'ArrowUp':
          event.preventDefault();
          selectDisplayIndex(selectedDisplayIndex - 1);
          break;
        case 'ArrowDown':
          event.preventDefault();
          selectDisplayIndex(selectedDisplayIndex + 1);
          break;
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    search,
    cycleFilter,
    handleExport,
    handleClear,
    selectDisplayIndex,
    selectedDisplayIndex,
  ]);

  const leftTitle = useMemo(() => {
    let label =
      filteredEvents.length !== events.length
        ? `CAPTURED · ${filteredEvents.length}/${events.length}`
        : `CAPTURED · ${events.length}`;
    if (filter !== 'all') {
      label += ` [${filter.toUpperCase()}]`;
    }
    return label;
  }, [filteredEvents.length, events.length, filter]);

  const rightTitle = useMemo(() => {
    if (!selectedEvent) return 'PAYLOAD';
    const parts = ['PAYLOAD', normalizeDirection(selectedEvent.direction)];
    if (selectedEvent.model?.trim()) parts.push(selectedEvent.model.trim());
    if (selectedEvent.summary?.trim()) parts.push(selectedEvent.summary.trim());
    return parts.join(' · ');
  }, [selectedEvent]);

  const filterLabel = filter === 'all' ? 'All' : filter.toUpperCase();

  return (
    <div className="flex h-full w-full overflow-hidden p-2 pt-3">
      <div className="relative flex min-h-0 flex-1 flex-col border border-[#44475a] bg-[#282a36]">
        {/* Top border pills */}
        <div className="pointer-events-none absolute -top-2.5 right-2 left-2 flex items-center justify-between gap-2">
          {/* Search pill */}
          <div
            className={`pointer-events-auto flex items-center gap-1 px-1.5 py-0 text-[11px] ${
              searchFocused || search
                ? 'bg-[#8be9fd] font-bold text-[#282a36]'
                : 'bg-[#44475a] text-[#dce4f7]'
            }`}
          >
            <span className="select-none">/</span>
            <input
              ref={searchInputRef}
              type="text"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value);
                setFollowing(true);
                setSelectedEventRef(null);
              }}
              onFocus={() => setSearchFocused(true)}
              onBlur={() => setSearchFocused(false)}
              placeholder="search…"
              aria-label="Filter captured AI traffic"
              className={`w-36 bg-transparent text-[11px] outline-none placeholder:opacity-60 sm:w-44 ${
                searchFocused || search
                  ? 'text-[#282a36] placeholder:text-[#282a36]'
                  : 'text-[#dce4f7] placeholder:text-[#a0aed6]'
              }`}
            />
            {search && (
              <button
                type="button"
                onClick={() => setSearch('')}
                className="cursor-pointer px-0.5 text-[10px] hover:opacity-80"
                title="Clear search (Esc)"
              >
                ×
              </button>
            )}
          </div>

          {/* Right control pills & status */}
          <div className="pointer-events-auto flex items-center gap-1.5">
            {copyNotice && (
              <span className="bg-[#44475a] px-2 py-0 text-[11px] text-[#50fa7b]">
                ✓ Copied!
              </span>
            )}
            {!copyNotice && status && (
              <span
                title={status.text}
                className={`max-w-[260px] truncate bg-[#44475a] px-2 py-0 text-[11px] ${
                  status.isError ? 'text-[#ff5555]' : 'text-[#50fa7b]'
                }`}
              >
                {status.text}
              </span>
            )}
            <button
              type="button"
              onClick={cycleFilter}
              title="Cycle direction filter (f)"
              className={`cursor-pointer bg-[#44475a] px-2 py-0 text-[11px] transition-colors hover:bg-[#6272a4] ${
                filter === 'req'
                  ? 'text-[#8be9fd]'
                  : filter === 'res'
                    ? 'text-[#50fa7b]'
                    : 'text-[#dce4f7]'
              }`}
            >
              [f] {filterLabel}
            </button>
            <button
              type="button"
              onClick={() => setPretty((prev) => !prev)}
              title="Toggle Pretty / Raw JSON view"
              className="cursor-pointer bg-[#44475a] px-2 py-0 text-[11px] text-[#bd93f9] transition-colors hover:bg-[#6272a4]"
            >
              {pretty ? 'Pretty' : 'Raw'}
            </button>
            <button
              type="button"
              disabled={!selectedEvent}
              onClick={() => void handleCopy()}
              className="cursor-pointer bg-[#44475a] px-2 py-0 text-[11px] text-[#dce4f7] transition-colors hover:bg-[#6272a4] hover:text-[#ffffff] disabled:cursor-not-allowed disabled:opacity-40"
            >
              Copy
            </button>
            <button
              type="button"
              disabled={!selectedEvent || exporting}
              onClick={() => void handleExport()}
              className="cursor-pointer bg-[#44475a] px-2 py-0 text-[11px] text-[#8be9fd] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40"
            >
              [e] Export
            </button>
            <button
              type="button"
              disabled={events.length === 0}
              onClick={handleClear}
              className="cursor-pointer bg-[#44475a] px-2 py-0 text-[11px] text-[#ff5555] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40"
            >
              [c] Clear
            </button>
          </div>
        </div>

        {/* Master-detail split */}
        <div className="flex min-h-0 flex-1 overflow-hidden">
          {/* Left pane: Captured list (~32%) */}
          <aside className="flex w-[32%] min-w-[260px] shrink-0 flex-col border-r border-[#44475a]">
            <div className="flex shrink-0 items-center gap-2 px-2.5 pt-3 pb-1 text-[11px] text-[#dce4f7] select-none">
              <span className="whitespace-nowrap">{leftTitle}</span>
              <span className="h-px flex-1 bg-[#44475a]" />
              {following && displayEvents.length > 0 && (
                <span className="text-[10px] text-[#50fa7b]" title="Auto-following newest event">
                  ● live
                </span>
              )}
            </div>

            <div ref={listRef} className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-1.5">
              {displayEvents.length === 0 ? (
                <div className="px-1.5 py-1 text-xs text-[#a0aed6]">
                  {events.length > 0
                    ? 'no matching AI traffic'
                    : 'no captured AI traffic yet'}
                </div>
              ) : (
                displayEvents.map((event, idx) => {
                  const selected = idx === selectedDisplayIndex;
                  const dir = normalizeDirection(event.direction);
                  const dirColor =
                    dir === 'REQ'
                      ? 'text-[#8be9fd]'
                      : dir === 'RES'
                        ? 'text-[#50fa7b]'
                        : 'text-[#dce4f7]';
                  const time = formatEventTime(event.at);
                  const user = (event.user ?? '').trim();
                  const summary = (event.summary ?? '').trim();

                  return (
                    <button
                      key={`${event.at ?? ''}-${idx}-${dir}-${user}`}
                      type="button"
                      data-airaw-idx={idx}
                      onClick={() => selectDisplayIndex(idx)}
                      className={`flex w-full cursor-pointer items-center gap-1.5 px-1.5 py-0.5 text-left text-xs transition-colors ${
                        selected
                          ? 'bg-[#44475a]/70 text-[#ffffff]'
                          : 'text-[#ffffff] hover:bg-[#44475a]/30'
                      }`}
                    >
                      <span
                        className={`shrink-0 select-none ${
                          selected ? 'text-[#8be9fd]' : 'text-transparent'
                        }`}
                      >
                        ▌
                      </span>
                      <span className="shrink-0 text-[11px] text-[#a0aed6]">{time}</span>
                      <span className={`shrink-0 text-[11px] font-medium ${dirColor}`}>
                        {dir}
                      </span>
                      {user && (
                        <span className="shrink-0 truncate max-w-[35%]" title={user}>
                          {user}
                        </span>
                      )}
                      {summary && (
                        <span
                          className="min-w-0 flex-1 truncate text-[11px] text-[#dce4f7]"
                          title={summary}
                        >
                          {summary}
                        </span>
                      )}
                    </button>
                  );
                })
              )}
            </div>
          </aside>

          {/* Right pane: Payload viewer (~68%) */}
          <section className="flex min-w-0 flex-1 flex-col">
            <div className="flex shrink-0 items-center gap-2 px-2.5 pt-3 pb-1 text-[11px] text-[#dce4f7] select-none">
              <span className="truncate whitespace-nowrap" title={rightTitle}>
                {rightTitle}
              </span>
              <span className="h-px flex-1 bg-[#44475a]" />
            </div>

            {!selectedEvent ? (
              <div className="flex-1 px-3 py-2 text-xs text-[#a0aed6]">
                waiting for AI traffic…
              </div>
            ) : (
              <pre
                ref={payloadRef}
                className="m-0 min-h-0 flex-1 overflow-auto px-3 py-1.5 font-mono text-[12.5px] leading-[1.45] whitespace-pre-wrap break-words text-[#ffffff]"
              >
                {renderedPayload.text}
              </pre>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}

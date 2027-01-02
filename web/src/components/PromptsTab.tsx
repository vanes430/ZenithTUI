import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { fetchPromptFile, fetchPrompts, savePromptFile } from '../lib/api';
import type { PromptFile } from '../types/zenith';

const CONFIRM_WINDOW_MS = 5000;

interface StatusBanner {
  text: string;
  isError: boolean;
}

function byteLength(text: string): number {
  return new TextEncoder().encode(text).length;
}

function formatSize(bytes: number): string {
  if (bytes >= 1024) {
    return `${bytes} B (${(bytes / 1024).toFixed(1)} KB)`;
  }
  return `${bytes} B`;
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function computeCursor(value: string, selectionStart: number): { row: number; col: number } {
  const before = value.slice(0, selectionStart);
  const lines = before.split('\n');
  const lastLine = lines[lines.length - 1] ?? '';
  return {
    row: lines.length,
    col: lastLine.length + 1,
  };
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

export function PromptsTab() {
  const [files, setFiles] = useState<PromptFile[]>([]);
  const [selectedName, setSelectedName] = useState('');
  const [content, setContent] = useState('');
  const [originalContent, setOriginalContent] = useState('');
  const [loadingList, setLoadingList] = useState(false);
  const [loadingFile, setLoadingFile] = useState(false);
  const [saving, setSaving] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState('');
  const [status, setStatus] = useState<StatusBanner | null>(null);
  const [copyNotice, setCopyNotice] = useState(false);
  const [cursor, setCursor] = useState({ row: 1, col: 1 });

  const gutterRef = useRef<HTMLDivElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const confirmRef = useRef<{ action: string; until: number } | null>(null);
  const copyTimerRef = useRef<number | null>(null);

  const isDirty = selectedName !== '' && content !== originalContent;

  const confirmDiscard = useCallback((action: string, warning: string): boolean => {
    const now = Date.now();
    const pending = confirmRef.current;
    if (pending && pending.action === action && now < pending.until) {
      confirmRef.current = null;
      return true;
    }
    confirmRef.current = { action, until: now + CONFIRM_WINDOW_MS };
    setStatus({ text: warning, isError: true });
    return false;
  }, []);

  const loadFile = useCallback(async (name: string) => {
    setSelectedName(name);
    setLoadingFile(true);
    setError('');
    setStatus({ text: 'loading…', isError: false });
    try {
      const file = await fetchPromptFile(name);
      const normalized = (file?.content ?? '').replace(/\r\n/g, '\n').replace(/\r/g, '\n');
      setContent(normalized);
      setOriginalContent(normalized);
      setCursor({ row: 1, col: 1 });
      if (typeof file?.size === 'number') {
        setFiles((prev) =>
          prev.map((item) => (item.name === name ? { ...item, size: file.size } : item)),
        );
      }
      if (textareaRef.current) textareaRef.current.scrollTop = 0;
      if (gutterRef.current) gutterRef.current.scrollTop = 0;
      setStatus(null);
    } catch (err) {
      const msg = errorText(err);
      setError(msg);
      setStatus({ text: `✗ ${msg}`, isError: true });
    } finally {
      setLoadingFile(false);
    }
  }, []);

  const loadList = useCallback(
    async (preferName?: string) => {
      setLoadingList(true);
      setError('');
      setStatus({ text: 'loading…', isError: false });
      try {
        const list = await fetchPrompts();
        const sorted = [...(Array.isArray(list) ? list : [])]
          .filter((item) => item.name.toLowerCase().endsWith('.md'))
          .sort((a, b) => a.name.localeCompare(b.name));
        setFiles(sorted);
        setLoaded(true);
        if (sorted.length === 0) {
          setSelectedName('');
          setContent('');
          setOriginalContent('');
          setStatus(null);
          return;
        }
        const first = sorted[0];
        if (!first) {
          setSelectedName('');
          setContent('');
          setOriginalContent('');
          setStatus(null);
          return;
        }
        const target =
          preferName && sorted.some((f) => f.name === preferName)
            ? preferName
            : first.name;
        await loadFile(target);
      } catch (err) {
        const msg = errorText(err);
        setError(msg);
        setLoaded(true);
        setStatus({ text: `✗ ${msg}`, isError: true });
      } finally {
        setLoadingList(false);
      }
    },
    [loadFile],
  );

  useEffect(() => {
    void loadList();
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, [loadList]);

  const handleSelectFile = useCallback(
    (name: string) => {
      if (name === selectedName) return;
      if (
        isDirty &&
        !confirmDiscard(
          `switch:${name}`,
          `⚠ Unsaved changes — click ${name} again within 5s to discard`,
        )
      ) {
        return;
      }
      confirmRef.current = null;
      void loadFile(name);
    },
    [selectedName, isDirty, confirmDiscard, loadFile],
  );

  const handleReload = useCallback(() => {
    if (
      isDirty &&
      !confirmDiscard('reload', '⚠ Unsaved changes — click Reload again within 5s to discard')
    ) {
      return;
    }
    confirmRef.current = null;
    void loadList(selectedName);
  }, [isDirty, confirmDiscard, loadList, selectedName]);

  const handleSave = useCallback(async () => {
    if (!selectedName || loadingList || loadingFile || saving) return;
    setSaving(true);
    setStatus({ text: 'saving…', isError: false });
    try {
      await savePromptFile(selectedName, content);
      const nextBytes = byteLength(content);
      setOriginalContent(content);
      setFiles((prev) =>
        prev.map((item) => (item.name === selectedName ? { ...item, size: nextBytes } : item)),
      );
      confirmRef.current = null;
      setStatus({ text: '✓ Saved (live!)', isError: false });
    } catch (err) {
      setStatus({ text: `✗ ${errorText(err)}`, isError: true });
    } finally {
      setSaving(false);
    }
  }, [selectedName, loadingList, loadingFile, saving, content]);

  const handleCopy = useCallback(async () => {
    const ok = await copyText(content);
    if (!ok) {
      setStatus({ text: '✗ Failed to copy prompt', isError: true });
      return;
    }
    setCopyNotice(true);
    if (copyTimerRef.current !== null) {
      window.clearTimeout(copyTimerRef.current);
    }
    copyTimerRef.current = window.setTimeout(() => {
      setCopyNotice(false);
      copyTimerRef.current = null;
    }, 2000);
  }, [content]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
        event.preventDefault();
        void handleSave();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [handleSave]);

  const lines = useMemo(() => content.split('\n'), [content]);
  const lineCount = Math.max(1, lines.length);
  const estTokens = content.length === 0 ? 0 : Math.ceil(content.length / 4);
  const activeBytes = useMemo(() => {
    if (!selectedName) return 0;
    if (isDirty) return byteLength(content);
    const match = files.find((f) => f.name === selectedName);
    return typeof match?.size === 'number' ? match.size : byteLength(content);
  }, [selectedName, isDirty, content, files]);

  const updateCursorFromTarget = useCallback((el: HTMLTextAreaElement) => {
    setCursor(computeCursor(el.value, el.selectionStart ?? 0));
  }, []);

  const lineNumbers = useMemo(() => {
    const arr: number[] = [];
    for (let i = 1; i <= lineCount; i += 1) arr.push(i);
    return arr;
  }, [lineCount]);

  return (
    <div className="flex h-full w-full overflow-hidden p-2 pt-3">
      <div className="relative flex min-h-0 flex-1 flex-col border border-[#44475a] bg-[#282a36]">
        {/* Unsaved badge on top border */}
        {isDirty && (
          <div className="absolute -top-2.5 left-3">
            <span className="bg-[#44475a] px-2 py-0 text-[11px] font-medium text-[#ffb86c]">
              * Unsaved changes
            </span>
          </div>
        )}

        {/* Two-column body */}
        <div className="flex min-h-0 flex-1 overflow-hidden">
          {/* Left column: Files (~25%, min-w-[220px]) */}
          <aside className="flex w-[25%] min-w-[220px] shrink-0 flex-col border-r border-[#44475a]">
            <div className="flex shrink-0 items-center gap-2 px-2.5 pt-2.5 pb-1 text-[11px] text-[#dce4f7] select-none">
              <span className="whitespace-nowrap">FILES · {files.length}</span>
              <span className="h-px flex-1 bg-[#44475a]" />
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-2">
              {files.length === 0 ? (
                <div className="px-1.5 py-1 text-xs">
                  {!loaded || loadingList ? (
                    <span className="text-[#a0aed6]">loading…</span>
                  ) : error ? (
                    <span className="text-[#ff5555]">error: {error}</span>
                  ) : (
                    <span className="text-[#a0aed6]">no .md prompts</span>
                  )}
                </div>
              ) : (
                files.map((file) => {
                  const selected = file.name === selectedName;
                  return (
                    <button
                      key={file.name}
                      type="button"
                      onClick={() => handleSelectFile(file.name)}
                      className={`flex w-full cursor-pointer items-center justify-between gap-2 px-1.5 py-0.5 text-left text-xs transition-colors ${
                        selected
                          ? 'bg-[#44475a]/70 text-[#ffffff]'
                          : 'text-[#dce4f7] hover:bg-[#44475a]/30 hover:text-[#ffffff]'
                      }`}
                    >
                      <span className="flex min-w-0 items-center">
                        <span
                          className={`mr-1.5 shrink-0 select-none ${
                            selected ? 'text-[#8be9fd]' : 'text-transparent'
                          }`}
                        >
                          ▌
                        </span>
                        <span className="truncate" title={file.name}>
                          {file.name}
                        </span>
                      </span>
                      <span className="shrink-0 text-[10px] text-[#a0aed6]">
                        {file.size} B
                      </span>
                    </button>
                  );
                })
              )}
            </div>
          </aside>

          {/* Right column: Editor (~75%) */}
          <section className="flex min-w-0 flex-1 flex-col">
            <div className="flex shrink-0 items-center gap-2 px-2.5 pt-2.5 pb-1 text-[11px] text-[#dce4f7] select-none">
              <span className="truncate whitespace-nowrap">
                {selectedName
                  ? `${selectedName} · ${formatSize(activeBytes)}`
                  : 'SELECT A PROMPT'}
              </span>
              <span className="h-px flex-1 bg-[#44475a]" />
            </div>

            {error && !selectedName ? (
              <div className="flex-1 px-3 py-2 text-xs text-[#ff5555]">error: {error}</div>
            ) : !loaded && loadingList ? (
              <div className="flex-1 px-3 py-2 text-xs text-[#a0aed6]">loading prompts…</div>
            ) : !selectedName ? (
              <div className="flex-1 px-3 py-2 text-xs text-[#a0aed6]">select a prompt file</div>
            ) : (
              <div className="flex min-h-0 flex-1 overflow-hidden">
                <div
                  ref={gutterRef}
                  aria-hidden="true"
                  className="w-12 shrink-0 overflow-hidden border-r border-[#44475a] bg-[#282a36] py-1.5 pr-2 text-right font-mono text-[13px] leading-[1.45] select-none"
                >
                  {lineNumbers.map((lineNo) => (
                    <div
                      key={lineNo}
                      className={
                        lineNo === cursor.row ? 'text-[#ffffff]' : 'text-[#a0aed6]'
                      }
                    >
                      {lineNo}
                    </div>
                  ))}
                </div>

                <textarea
                  ref={textareaRef}
                  value={content}
                  disabled={loadingFile}
                  onChange={(e) => {
                    const next = e.target.value.replace(/\r\n/g, '\n').replace(/\r/g, '\n');
                    setContent(next);
                    updateCursorFromTarget(e.currentTarget);
                    if (status?.text.startsWith('⚠')) {
                      setStatus(null);
                    }
                  }}
                  onClick={(e) => updateCursorFromTarget(e.currentTarget)}
                  onKeyUp={(e) => updateCursorFromTarget(e.currentTarget)}
                  onSelect={(e) => updateCursorFromTarget(e.currentTarget)}
                  onScroll={(e) => {
                    if (gutterRef.current) {
                      gutterRef.current.scrollTop = e.currentTarget.scrollTop;
                    }
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Tab' && !e.ctrlKey && !e.metaKey && !e.altKey) {
                      e.preventDefault();
                      const el = e.currentTarget;
                      const start = el.selectionStart ?? 0;
                      const end = el.selectionEnd ?? 0;
                      const next = `${el.value.slice(0, start)}  ${el.value.slice(end)}`;
                      setContent(next);
                      window.requestAnimationFrame(() => {
                        el.selectionStart = start + 2;
                        el.selectionEnd = start + 2;
                        setCursor(computeCursor(next, start + 2));
                      });
                    }
                  }}
                  spellCheck={false}
                  wrap="off"
                  className="min-h-0 flex-1 resize-none overflow-auto bg-[#282a36] px-3 py-1.5 font-mono text-[13px] leading-[1.45] text-[#ffffff] outline-none disabled:opacity-60"
                />
              </div>
            )}

            {/* Editor live status bar */}
            <div className="flex shrink-0 items-center border-t border-[#44475a]/60 px-3 py-1 text-[11px] text-[#a0aed6] select-none">
              Ln {cursor.row}, Col {cursor.col} · {lineCount} lines · ~{estTokens} tokens
            </div>
          </section>
        </div>

        {/* Bottom border bar: status on left, pills on right */}
        <div className="flex shrink-0 items-center justify-between gap-2 border-t border-[#44475a] px-2.5 py-1 text-[11px]">
          <div className="min-w-0 truncate">
            {copyNotice ? (
              <span className="text-[#50fa7b]">✓ Copied prompt</span>
            ) : status ? (
              <span className={status.isError ? 'text-[#ff5555]' : 'text-[#50fa7b]'}>
                {status.text}
              </span>
            ) : (
              <span className="text-[#a0aed6]">Saves take effect live via HotPrompt</span>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            <button
              type="button"
              disabled={!selectedName || loadingFile}
              onClick={() => void handleCopy()}
              className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] text-[#dce4f7] transition-colors hover:bg-[#6272a4] hover:text-[#ffffff] disabled:cursor-not-allowed disabled:opacity-40"
            >
              Copy
            </button>
            <button
              type="button"
              disabled={!selectedName || loadingList || loadingFile || saving}
              onClick={() => void handleSave()}
              className={`cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40 ${
                isDirty ? 'text-[#50fa7b]' : 'text-[#a0aed6]'
              }`}
            >
              [Ctrl+S] Save
            </button>
            <button
              type="button"
              disabled={loadingList || loadingFile || saving}
              onClick={handleReload}
              className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] text-[#8be9fd] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-40"
            >
              Reload
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

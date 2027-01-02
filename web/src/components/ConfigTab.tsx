import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ChevronLeft, ChevronRight, Eye, EyeOff } from 'lucide-react';
import { fetchConfig, saveConfig, startServer, stopServer } from '../lib/api';
import type { ZenithConfig } from '../types/zenith';

const REASONING_EFFORT_OPTIONS = [
  'none',
  'off',
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
] as const;

type SectionKey = keyof ZenithConfig;
type FieldKind = 'string' | 'secret' | 'int' | 'bool' | 'enum';

interface FieldSpec {
  key: string;
  prop: string;
  kind: FieldKind;
}

interface SectionSpec {
  section: string;
  prop: SectionKey;
  fields: FieldSpec[];
}

const CONFIG_SECTIONS: ReadonlyArray<SectionSpec> = [
  {
    section: 'openai',
    prop: 'OpenAI',
    fields: [
      { key: 'api_key', prop: 'APIKey', kind: 'secret' },
      { key: 'base_url', prop: 'BaseURL', kind: 'string' },
      { key: 'model', prop: 'Model', kind: 'string' },
      { key: 'max_tokens', prop: 'MaxTokens', kind: 'int' },
      { key: 'max_reply_tokens', prop: 'MaxReplyTokens', kind: 'int' },
      { key: 'prompt_cache_key_prefix', prop: 'PromptCacheKeyPrefix', kind: 'string' },
      { key: 'reasoning_effort', prop: 'ReasoningEffort', kind: 'enum' },
    ],
  },
  {
    section: 'command_code',
    prop: 'CommandCode',
    fields: [
      { key: 'enabled', prop: 'Enabled', kind: 'bool' },
      { key: 'base_url', prop: 'BaseURL', kind: 'string' },
      { key: 'api_key', prop: 'APIKey', kind: 'secret' },
      { key: 'model', prop: 'Model', kind: 'string' },
      { key: 'model_peak_time', prop: 'ModelPeakTime', kind: 'string' },
      { key: 'model_off_peak', prop: 'ModelOffPeak', kind: 'string' },
      { key: 'reasoning_effort', prop: 'ReasoningEffort', kind: 'enum' },
    ],
  },
  {
    section: 'whatsapp',
    prop: 'WhatsApp',
    fields: [
      { key: 'db_path', prop: 'DBPath', kind: 'string' },
      { key: 'debounce_ms', prop: 'DebounceMS', kind: 'int' },
      { key: 'qr_size', prop: 'QRSize', kind: 'string' },
    ],
  },
  {
    section: 'history',
    prop: 'History',
    fields: [
      { key: 'dir', prop: 'Dir', kind: 'string' },
      { key: 'max_messages', prop: 'MaxMessages', kind: 'int' },
      { key: 'compact_threshold_tokens', prop: 'CompactThresholdTokens', kind: 'int' },
      { key: 'compact_keep_tokens', prop: 'CompactKeepTokens', kind: 'int' },
    ],
  },
  {
    section: 'prompt',
    prop: 'Prompt',
    fields: [{ key: 'system_file', prop: 'SystemFile', kind: 'string' }],
  },
  {
    section: 'tui',
    prop: 'TUI',
    fields: [{ key: 'max_logs', prop: 'MaxLogs', kind: 'int' }],
  },
  {
    section: 'tinyfish',
    prop: 'Tinyfish',
    fields: [{ key: 'api_key', prop: 'APIKey', kind: 'secret' }],
  },
  {
    section: 'media',
    prop: 'Media',
    fields: [
      { key: 'base_url', prop: 'BaseURL', kind: 'string' },
      { key: 'api_key', prop: 'APIKey', kind: 'secret' },
      { key: 'model', prop: 'Model', kind: 'string' },
    ],
  },
  {
    section: 'sandbox',
    prop: 'Sandbox',
    fields: [
      { key: 'max_mb', prop: 'MaxMB', kind: 'int' },
      { key: 'temp_ttl_hours', prop: 'TempTTLHours', kind: 'int' },
    ],
  },
];

type DraftMap = Record<string, string>;

function fieldId(section: string, key: string): string {
  return `${section}.${key}`;
}

function configToDrafts(cfg: ZenithConfig): DraftMap {
  const drafts: DraftMap = {};
  for (const sec of CONFIG_SECTIONS) {
    const sectionObj = cfg[sec.prop] as Record<string, unknown> | undefined;
    for (const field of sec.fields) {
      const value = sectionObj?.[field.prop];
      if (field.kind === 'bool') {
        drafts[fieldId(sec.section, field.key)] = value ? 'true' : 'false';
      } else if (field.kind === 'int') {
        drafts[fieldId(sec.section, field.key)] = String(typeof value === 'number' ? value : 0);
      } else {
        drafts[fieldId(sec.section, field.key)] = typeof value === 'string' ? value : '';
      }
    }
  }
  return drafts;
}

function draftsToConfig(drafts: DraftMap): { config: ZenithConfig | null; error: string | null } {
  const out: Record<string, Record<string, unknown>> = {};
  for (const sec of CONFIG_SECTIONS) {
    const sectionObj: Record<string, unknown> = {};
    for (const field of sec.fields) {
      const id = fieldId(sec.section, field.key);
      const raw = (drafts[id] ?? '').trim();
      if (field.kind === 'int') {
        if (!/^-?\d+$/.test(raw)) {
          return { config: null, error: `${id}: invalid integer "${drafts[id] ?? ''}"` };
        }
        sectionObj[field.prop] = Number.parseInt(raw, 10);
      } else if (field.kind === 'bool') {
        sectionObj[field.prop] = raw.toLowerCase() === 'true';
      } else {
        sectionObj[field.prop] = raw;
      }
    }
    out[sec.prop] = sectionObj;
  }
  return { config: out as unknown as ZenithConfig, error: null };
}

function cycleReasoningEffort(current: string, delta: number): string {
  const normalized = current.trim().toLowerCase();
  const idx = REASONING_EFFORT_OPTIONS.findIndex((v) => v === normalized);
  if (idx < 0) {
    return delta < 0
      ? (REASONING_EFFORT_OPTIONS[REASONING_EFFORT_OPTIONS.length - 1] ?? 'max')
      : REASONING_EFFORT_OPTIONS[0];
  }
  const len = REASONING_EFFORT_OPTIONS.length;
  return REASONING_EFFORT_OPTIONS[(idx + (delta % len) + len) % len] ?? REASONING_EFFORT_OPTIONS[0];
}

function fieldHint(field: FieldSpec | null, revealSecret: boolean): string {
  if (!field) return '';
  if (field.kind === 'secret') {
    return revealSecret
      ? `${field.key}: revealed (Ctrl+R hide)`
      : `${field.key}: masked (Ctrl+R reveal)`;
  }
  if (field.kind === 'enum') return `${field.key}: ←/→ to cycle`;
  if (field.kind === 'bool') return `${field.key}: Space to toggle`;
  if (field.kind === 'int' && field.key === 'max_tokens') {
    return 'max_tokens: max output tokens (0 = default)';
  }
  if (field.kind === 'int') return `${field.key}: integer`;
  return `${field.key}: type to edit`;
}

export function ConfigTab() {
  const [configPath, setConfigPath] = useState('');
  const [loaded, setLoaded] = useState(false);
  const [loadErr, setLoadErr] = useState('');
  const [drafts, setDrafts] = useState<DraftMap>({});
  const [savedSnapshot, setSavedSnapshot] = useState('');
  const [revealSecret, setRevealSecret] = useState(false);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState('');
  const [statusErr, setStatusErr] = useState(false);
  const [focusedField, setFocusedField] = useState<FieldSpec | null>(null);

  const pendingReloadRef = useRef<number>(0);

  const dirty = useMemo(() => {
    if (!loaded) return false;
    return JSON.stringify(drafts) !== savedSnapshot;
  }, [drafts, loaded, savedSnapshot]);

  const loadFromServer = useCallback(async () => {
    setRevealSecret(false);
    setLoadErr('');
    setStatus('loading…');
    setStatusErr(false);
    setBusy(true);
    try {
      const cfg = await fetchConfig();
      const nextDrafts = configToDrafts(cfg);
      setConfigPath(typeof cfg.path === 'string' ? cfg.path : '');
      setDrafts(nextDrafts);
      setSavedSnapshot(JSON.stringify(nextDrafts));
      setLoaded(true);
      setStatus('');
      setStatusErr(false);
      pendingReloadRef.current = 0;
    } catch (err) {
      setLoadErr(err instanceof Error ? err.message : String(err));
      setLoaded(true);
      setStatus('');
      setStatusErr(false);
    } finally {
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    void loadFromServer();
  }, [loadFromServer]);

  const handleSave = useCallback(
    async (restart: boolean) => {
      if (busy) return;
      const { config, error } = draftsToConfig(drafts);
      if (error || !config) {
        setStatus(`✗ ${error ?? 'invalid config'}`);
        setStatusErr(true);
        return;
      }
      setBusy(true);
      setStatus(restart ? 'saving & restarting…' : 'saving…');
      setStatusErr(false);
      try {
        await saveConfig(config);
        const snap = JSON.stringify(drafts);
        setSavedSnapshot(snap);
        pendingReloadRef.current = 0;
        if (!restart) {
          setStatus('✓ Saved! Click Restart to apply');
          setStatusErr(false);
          return;
        }
        await stopServer();
        await startServer();
        setStatus('✓ Saved & restarted!');
        setStatusErr(false);
      } catch (err) {
        setStatus(`✗ ${err instanceof Error ? err.message : String(err)}`);
        setStatusErr(true);
      } finally {
        setBusy(false);
      }
    },
    [busy, drafts],
  );

  const handleReload = useCallback(() => {
    if (busy) return;
    if (dirty) {
      const now = Date.now();
      if (now > pendingReloadRef.current) {
        pendingReloadRef.current = now + 5000;
        setStatus('⚠ Unsaved changes — repeat within 5s to discard');
        setStatusErr(true);
        return;
      }
    }
    pendingReloadRef.current = 0;
    void loadFromServer();
  }, [busy, dirty, loadFromServer]);

  const setFieldValue = useCallback((id: string, value: string) => {
    setDrafts((prev) => ({ ...prev, [id]: value }));
  }, []);

  // Keyboard shortcuts: Ctrl+S save, Ctrl+R reveal/hide secrets
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && !event.altKey) {
        const key = event.key.toLowerCase();
        if (key === 's') {
          event.preventDefault();
          void handleSave(false);
        } else if (key === 'r') {
          event.preventDefault();
          setRevealSecret((prev) => !prev);
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [handleSave]);

  const hintText = fieldHint(focusedField, revealSecret);

  return (
    <div className="flex h-full min-h-0 flex-col bg-[#282a36] p-2">
      <section className="flex min-h-0 flex-1 flex-col border border-[#44475a] bg-[#282a36]">
        {/* Top Border Bar */}
        <div className="flex h-7 shrink-0 items-center justify-between gap-2 border-b border-[#44475a] px-2 select-none">
          <div className="flex min-w-0 items-center gap-2">
            {dirty ? (
              <span className="shrink-0 bg-[#44475a] px-2 py-0.5 text-[11px] font-medium text-[#ffb86c]">
                * Unsaved changes
              </span>
            ) : (
              <span className="shrink-0 bg-[#44475a] px-2 py-0.5 text-[11px] font-medium text-[#dce4f7]">
                Config
              </span>
            )}
            {configPath && (
              <span className="truncate text-[11px] text-[#a0aed6]" title={configPath}>
                {configPath}
              </span>
            )}
          </div>

          <button
            type="button"
            onClick={() => setRevealSecret((prev) => !prev)}
            className="flex shrink-0 cursor-pointer items-center gap-1.5 bg-[#44475a] px-2 py-0.5 text-[11px] text-[#dce4f7] transition-colors hover:bg-[#6272a4] hover:text-white"
            title="Toggle reveal/hide API keys (Ctrl+R)"
          >
            {revealSecret ? (
              <>
                <EyeOff className="h-3 w-3 text-[#ffb86c]" />
                <span>Hide secrets</span>
              </>
            ) : (
              <>
                <Eye className="h-3 w-3 text-[#8be9fd]" />
                <span>Reveal secrets</span>
              </>
            )}
          </button>
        </div>

        {/* Scrollable Config Form */}
        <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
          {loadErr ? (
            <div className="text-[13px] text-[#ff5555]">config error: {loadErr}</div>
          ) : !loaded ? (
            <div className="text-[13px] text-[#a0aed6]">loading config…</div>
          ) : (
            <div className="mx-auto max-w-4xl space-y-5">
              {CONFIG_SECTIONS.map((sec) => (
                <div key={sec.section} className="space-y-2">
                  {/* Section Divider */}
                  <div className="flex items-center gap-2 text-[11px] font-semibold tracking-wider text-[#dce4f7] uppercase">
                    <span className="shrink-0">{sec.section}</span>
                    <span className="h-px flex-1 bg-[#44475a]" />
                  </div>

                  {/* Fields */}
                  <div className="space-y-1.5">
                    {sec.fields.map((field) => {
                      const id = fieldId(sec.section, field.key);
                      const value = drafts[id] ?? '';
                      const isFocused = focusedField?.key === field.key && focusedField === field;
                      const optionsContainsCurrent =
                        value === '' ||
                        REASONING_EFFORT_OPTIONS.some((o) => o === value.toLowerCase());

                      return (
                        <div
                          key={id}
                          className="grid grid-cols-1 items-center gap-1.5 sm:grid-cols-[220px_minmax(0,1fr)] sm:gap-3"
                        >
                          <label
                            htmlFor={id}
                            className={`flex items-center gap-1.5 truncate text-[12px] ${
                              isFocused ? 'text-white' : 'text-[#dce4f7]'
                            }`}
                          >
                            <span
                              className={`inline-block w-2 shrink-0 text-[#8be9fd] ${
                                isFocused ? 'opacity-100' : 'opacity-0'
                              }`}
                            >
                              ▌
                            </span>
                            <span className="truncate">{field.key}</span>
                          </label>

                          {field.kind === 'bool' ? (
                            <button
                              id={id}
                              type="button"
                              onFocus={() => setFocusedField(field)}
                              onBlur={() => setFocusedField(null)}
                              onClick={() =>
                                setFieldValue(id, value === 'true' ? 'false' : 'true')
                              }
                              onKeyDown={(e) => {
                                if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
                                  e.preventDefault();
                                  setFieldValue(id, value === 'true' ? 'false' : 'true');
                                }
                              }}
                              className={`flex w-full cursor-pointer items-center border px-2.5 py-1 text-left text-[12px] transition-colors outline-none ${
                                isFocused
                                  ? 'border-[#8be9fd] bg-[#44475a]'
                                  : 'border-[#44475a] bg-[#44475a]/65 hover:bg-[#44475a]'
                              } ${value === 'true' ? 'text-[#50fa7b]' : 'text-[#dce4f7]'}`}
                            >
                              {value === 'true' ? '[x] true' : '[ ] false'}
                            </button>
                          ) : field.kind === 'enum' ? (
                            <div
                              className={`flex items-center border transition-colors ${
                                isFocused
                                  ? 'border-[#8be9fd] bg-[#44475a]'
                                  : 'border-[#44475a] bg-[#44475a]/65'
                              }`}
                            >
                              <button
                                type="button"
                                tabIndex={-1}
                                onClick={() =>
                                  setFieldValue(id, cycleReasoningEffort(value, -1))
                                }
                                title="Previous option"
                                className={`cursor-pointer px-2 py-1 hover:bg-[#6272a4] ${
                                  isFocused ? 'text-[#8be9fd]' : 'text-[#a0aed6]'
                                }`}
                              >
                                <ChevronLeft className="h-3.5 w-3.5" />
                              </button>
                              <select
                                id={id}
                                value={value}
                                onFocus={() => setFocusedField(field)}
                                onBlur={() => setFocusedField(null)}
                                onChange={(e) => setFieldValue(id, e.target.value)}
                                onKeyDown={(e) => {
                                  if (e.key === 'ArrowLeft') {
                                    e.preventDefault();
                                    setFieldValue(id, cycleReasoningEffort(value, -1));
                                  } else if (e.key === 'ArrowRight') {
                                    e.preventDefault();
                                    setFieldValue(id, cycleReasoningEffort(value, 1));
                                  }
                                }}
                                className="min-w-0 flex-1 cursor-pointer appearance-none bg-transparent px-2 py-1 text-center text-[12px] text-white outline-none"
                              >
                                {!optionsContainsCurrent && (
                                  <option value={value} className="bg-[#282a36] text-white">
                                    {value}
                                  </option>
                                )}
                                <option value="" className="bg-[#282a36] text-[#a0aed6]">
                                  (default)
                                </option>
                                {REASONING_EFFORT_OPTIONS.map((opt) => (
                                  <option key={opt} value={opt} className="bg-[#282a36] text-white">
                                    {opt}
                                  </option>
                                ))}
                              </select>
                              <button
                                type="button"
                                tabIndex={-1}
                                onClick={() =>
                                  setFieldValue(id, cycleReasoningEffort(value, 1))
                                }
                                title="Next option"
                                className={`cursor-pointer px-2 py-1 hover:bg-[#6272a4] ${
                                  isFocused ? 'text-[#8be9fd]' : 'text-[#a0aed6]'
                                }`}
                              >
                                <ChevronRight className="h-3.5 w-3.5" />
                              </button>
                            </div>
                          ) : field.kind === 'secret' ? (
                            <div
                              className={`flex items-center border transition-colors ${
                                isFocused
                                  ? 'border-[#8be9fd] bg-[#44475a]'
                                  : 'border-[#44475a] bg-[#44475a]/65'
                              }`}
                            >
                              <input
                                id={id}
                                type={revealSecret ? 'text' : 'password'}
                                value={value}
                                onFocus={() => setFocusedField(field)}
                                onBlur={() => setFocusedField(null)}
                                onChange={(e) => setFieldValue(id, e.target.value)}
                                autoComplete="off"
                                spellCheck={false}
                                className="min-w-0 flex-1 bg-transparent px-2.5 py-1 text-[12px] text-white caret-[#8be9fd] outline-none"
                              />
                              <button
                                type="button"
                                tabIndex={-1}
                                onClick={() => setRevealSecret((prev) => !prev)}
                                title={revealSecret ? 'Hide secrets (Ctrl+R)' : 'Reveal secrets (Ctrl+R)'}
                                className="cursor-pointer px-2 py-1 text-[#a0aed6] hover:text-[#8be9fd]"
                              >
                                {revealSecret ? (
                                  <EyeOff className="h-3.5 w-3.5" />
                                ) : (
                                  <Eye className="h-3.5 w-3.5" />
                                )}
                              </button>
                            </div>
                          ) : (
                            <input
                              id={id}
                              type="text"
                              inputMode={field.kind === 'int' ? 'numeric' : undefined}
                              value={value}
                              onFocus={() => setFocusedField(field)}
                              onBlur={() => setFocusedField(null)}
                              onChange={(e) => setFieldValue(id, e.target.value)}
                              autoComplete="off"
                              spellCheck={false}
                              className={`w-full border px-2.5 py-1 text-[12px] text-white caret-[#8be9fd] transition-colors outline-none ${
                                isFocused
                                  ? 'border-[#8be9fd] bg-[#44475a]'
                                  : 'border-[#44475a] bg-[#44475a]/65'
                              }`}
                            />
                          )}
                        </div>
                      );
                    })}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Bottom Border Status & Action Bar */}
        <div className="flex h-8 shrink-0 items-center justify-between gap-2 border-t border-[#44475a] px-2 select-none">
          <div className="min-w-0 truncate text-[12px]">
            {status ? (
              <span className={statusErr ? 'text-[#ff5555]' : 'text-[#50fa7b]'}>{status}</span>
            ) : hintText ? (
              <span className="text-[#a0aed6]">{hintText}</span>
            ) : (
              <span className="text-[#a0aed6]">HOCON config editor</span>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            <button
              type="button"
              disabled={busy || !loaded}
              onClick={() => void handleSave(false)}
              className={`cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] font-medium transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-60 ${
                dirty ? 'text-[#50fa7b]' : 'text-[#a0aed6]'
              }`}
              title="Save configuration (Ctrl+S)"
            >
              Save
            </button>

            <button
              type="button"
              disabled={busy}
              onClick={handleReload}
              className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] font-medium text-[#8be9fd] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-60"
              title="Reload configuration from disk"
            >
              Reload
            </button>

            <button
              type="button"
              disabled={busy || !loaded}
              onClick={() => void handleSave(true)}
              className="cursor-pointer bg-[#44475a] px-2.5 py-0.5 text-[11px] font-medium text-[#ffb86c] transition-colors hover:bg-[#6272a4] disabled:cursor-not-allowed disabled:opacity-60"
              title="Save configuration and restart background server"
            >
              Save &amp; Restart
            </button>
          </div>
        </div>
      </section>
    </div>
  );
}

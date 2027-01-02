import { useEffect, useState } from 'react';
import { AIRawTab } from './components/AIRawTab';
import { ConfigTab } from './components/ConfigTab';
import { DashboardTab } from './components/DashboardTab';
import { ManageTab } from './components/ManageTab';
import { PromptsTab } from './components/PromptsTab';
import { useZenithEvents } from './lib/useZenithEvents';
import type { TabId, WAStatus } from './types/zenith';

const TABS: ReadonlyArray<{ id: TabId; label: string; key: string }> = [
  { id: 'dashboard', label: '[1] Dashboard', key: '1' },
  { id: 'config', label: '[2] Config', key: '2' },
  { id: 'manage', label: '[3] Manage', key: '3' },
  { id: 'prompts', label: '[4] Prompts', key: '4' },
  { id: 'airaw', label: '[5] AI Raw', key: '5' },
];

const FOOTER_HINTS: Record<TabId, string> = {
  dashboard: 'Alt+1..5 tabs  ·  Alt+F filter  ·  Ctrl+F search  ·  PgUp/PgDn scroll  ·  ↑/↓ history',
  config: 'Alt+1..5 tabs  ·  ↑/↓/Tab field  ·  Ctrl+S save  ·  Ctrl+R reveal secrets',
  manage: 'Alt+1..5 tabs  ·  Tab column  ·  ↑/↓ select  ·  / search  ·  s sort  ·  o order  ·  r refresh',
  prompts: 'Alt+1..5 tabs  ·  Tab file  ·  Ctrl+S save',
  airaw: 'Alt+1..5 tabs  ·  ↑/↓ select  ·  f filter  ·  / search  ·  e export  ·  c clear',
};

function statusBadge(status: WAStatus): { text: string; colorClass: string } {
  switch (status) {
    case 1:
      return { text: '● CONNECTED', colorClass: 'text-[var(--emerald)]' };
    case 0:
      return { text: '◌ PAIRING', colorClass: 'text-[var(--amber)]' };
    default:
      return { text: '○ DISCONNECTED', colorClass: 'text-[var(--rose)]' };
  }
}

export function App() {
  const [activeTab, setActiveTab] = useState<TabId>('dashboard');
  const zenith = useZenithEvents();

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) {
        return;
      }
      const match = TABS.find((tab) => tab.key === event.key);
      if (match) {
        event.preventDefault();
        setActiveTab(match.id);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const badge = statusBadge(zenith.status);

  return (
    <div className="flex h-screen w-screen flex-col overflow-hidden bg-[var(--bg)] text-[var(--text)]">
      {/* Top Tab Bar */}
      <header className="flex h-8 shrink-0 items-center justify-between gap-2 border-b border-[var(--surface)] bg-[var(--bg)] px-2 select-none">
        <nav className="flex items-center gap-1.5 overflow-x-auto" aria-label="Primary tabs">
          {TABS.map((tab) => {
            const isActive = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => setActiveTab(tab.id)}
                className={
                  isActive
                    ? 'cursor-pointer whitespace-nowrap bg-[var(--cyan)] px-2.5 py-0.5 text-xs font-bold text-[var(--bg)]'
                    : 'cursor-pointer whitespace-nowrap bg-[var(--surface)] px-2.5 py-0.5 text-xs font-normal text-[var(--muted)] transition-colors hover:bg-[var(--active)] hover:text-[var(--text)]'
                }
              >
                {tab.label}
              </button>
            );
          })}
        </nav>

        <div className="flex shrink-0 items-center gap-2.5 text-xs">
          <span className="font-bold tracking-wider text-[var(--muted)]">ZENITH</span>
          <span className={`font-medium ${badge.colorClass}`} title={zenith.statusDetail || undefined}>
            {badge.text}
          </span>
          <span
            className={`inline-block h-2 w-2 rounded-full ${
              zenith.sseConnected
                ? 'bg-[var(--emerald)] shadow-[0_0_6px_var(--emerald)]'
                : 'animate-pulse bg-[var(--rose)]'
            }`}
            title={zenith.sseConnected ? 'SSE stream connected' : 'SSE stream reconnecting…'}
            aria-label={zenith.sseConnected ? 'SSE connected' : 'SSE disconnected'}
          />
        </div>
      </header>

      {/* Active Tab Content */}
      <main className="min-h-0 flex-1 overflow-hidden">
        {activeTab === 'dashboard' && <DashboardTab zenith={zenith} />}
        {activeTab === 'config' && <ConfigTab />}
        {activeTab === 'manage' && <ManageTab />}
        {activeTab === 'prompts' && <PromptsTab />}
        {activeTab === 'airaw' && <AIRawTab zenith={zenith} />}
      </main>

      {/* Bottom Context-Sensitive Keybinding Footer */}
      <footer className="flex h-6 shrink-0 items-center overflow-hidden bg-[var(--surface)] px-2.5 text-[11px] whitespace-nowrap text-[var(--text)] select-none">
        {FOOTER_HINTS[activeTab]}
      </footer>
    </div>
  );
}

export default App;

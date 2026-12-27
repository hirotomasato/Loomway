// Wails binding wrappers (the runtime injects window.go.main.App).
import type {
  AccountRow, AddKeysResult, AutoPatrolState, BindResult, BindResponse, ConnectNode, ConnectRequest,
  ConnectStatus, CountryInfo, CountryProviders, DeployOptions, DeployResultUI, ExportFormat,
  HistoryEntry, ImportCounts, ExportResult, PatrolResult, PoolStats, Relay, ScanResponse, TokenInfo, ValidateResult, Winner,
} from './types';

type WailsApp = Record<string, (...args: unknown[]) => Promise<unknown>>;
const app = (window as unknown as { go?: { main?: { App?: WailsApp } } }).go?.main?.App;

async function call<T>(name: string, ...args: unknown[]): Promise<T> {
  const fn = app?.[name];
  if (!fn) throw new Error(`Missing Wails binding: ${name}`);
  return (await fn(...args)) as T;
}

export const api = {
  listAccounts: () => call<AccountRow[]>('ListAccounts'),
  addKeys: (raw: string) => call<AddKeysResult>('AddKeys', raw),
  deleteAccount: (file: string) => call<AddKeysResult>('DeleteAccount', file),
  validateAccount: (file: string) => call<ValidateResult>('ValidateAccount', file),
  listCountries: (credsFile: string) => call<CountryInfo[]>('ListCountries', credsFile),
  scanCountry: (credsFile: string, country: string, city = '') =>
    call<CountryProviders>('ScanCountry', credsFile, country, city),
  bind: (credsFile: string, country: string) => call<BindResult>('Bind', credsFile, country),
  bindWithAttempts: (credsFile: string, country: string, tries = 0) =>
    call<BindResponse>('BindWithAttempts', credsFile, country, tries),
  scanCandidates: (credsFile: string, country: string, tries = 10, includeDatacenter = false) =>
    call<ScanResponse>('ScanCandidates', credsFile, country, tries, includeDatacenter),
  useCandidate: (credsFile: string, providerId: string, country: string) =>
    call<BindResponse>('UseCandidate', credsFile, providerId, country),
  cancelBind: (credsFile: string) => call<boolean>('CancelBind', credsFile),
  poolStats: (credsFile: string, country: string) => call<PoolStats>('PoolStats', credsFile, country),
  nextName: (token: string, accountId: string, prefix: string) =>
    call<string>('NextName', token, accountId, prefix),
  winnerDetail: (credsFile: string) => call<Winner | null>('WinnerDetail', credsFile),
  patrol: (credsFile: string) => call<PatrolResult>('Patrol', credsFile),
  deploy: (opts: DeployOptions) => call<DeployResultUI>('Deploy', opts),
  verifyToken: (token: string) => call<TokenInfo>('VerifyToken', token),
  exportProxy: (credsFile: string) => call<string>('ExportProxy', credsFile),
  listRelays: () => call<Relay[]>('ListRelays'),
  exportAll: (format: ExportFormat, projects?: string[]) => call<string>('ExportAll', format, projects),
  listConnectNodes: () => call<ConnectNode[]>('ListConnectNodes'),
  connect: (req: ConnectRequest) => call<ConnectStatus>('Connect', req),
  disconnect: () => call<ConnectStatus>('Disconnect'),
  connectStatus: () => call<ConnectStatus>('ConnectStatus'),
  setAutoReconnect: (on: boolean) => call<ConnectStatus>('SetAutoReconnect', on),
  startAutoPatrol: (minutes: number) => call<AutoPatrolState>('StartAutoPatrol', minutes),
  stopAutoPatrol: () => call<AutoPatrolState>('StopAutoPatrol'),
  autoPatrolStatus: () => call<AutoPatrolState>('AutoPatrolStatus'),
  history: (limit = 100) => call<HistoryEntry[]>('History', limit),
  dataDirs: () => call<{ creds?: string; registry?: string; history?: string }>('DataDirs'),
  importCredsFile: (replace = false) => call<ImportCounts>('ImportCredsFile', replace),
  importCredsData: (b64: string, replace = false) => call<ImportCounts>('ImportCredsData', b64, replace),
  exportCreds: (withState = true, withTokens = true) =>
    call<ExportResult>('ExportCreds', withState, withTokens),
  openPath: (path: string) => call<string>('OpenPath', path),
  resetConnectStats: () => call<ConnectStatus>('ResetConnectStats'),
  openDataDir: () => call<string>('OpenDataDir'),
};

// ---------- small DOM helpers ----------

export function h(html: string): HTMLElement {
  const t = document.createElement('template');
  t.innerHTML = html.trim();
  return t.content.firstElementChild as HTMLElement;
}

export function esc(s: unknown): string {
  return String(s ?? '')
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

const ICONS: Record<string, string> = {
  ok: '<path d="M20 6 9 17l-5-5"/>',
  err: '<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3z"/><path d="M12 9v4"/><path d="M12 17h.01"/>',
  info: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
};

export function toast(msg: string, kind: 'ok' | 'err' | 'info' | 'success' | '' = ''): void {
  const k = kind === 'success' ? 'ok' : (kind || 'info');
  let wrap = document.querySelector('.toast-wrap') as HTMLElement | null;
  if (!wrap) {
    wrap = document.createElement('div');
    wrap.className = 'toast-wrap';
    document.body.appendChild(wrap);
  }
  const el = document.createElement('div');
  el.className = 'toast toast--' + k;
  el.setAttribute('role', 'status');
  el.innerHTML = `<span class="toast-ico">${ICONS[k === 'ok' ? 'ok' : k === 'err' ? 'err' : 'info'] ? `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[k === 'ok' ? 'ok' : k === 'err' ? 'err' : 'info']}</svg>` : ''}</span><span class="toast-text"></span><button class="toast-x" aria-label="Dismiss">×</button>`;
  (el.querySelector('.toast-text') as HTMLElement).textContent = msg;
  el.querySelector('.toast-x')!.addEventListener('click', () => el.remove());
  wrap.appendChild(el);
  const ttl = k === 'err' ? 5200 : 3600;
  const t = setTimeout(() => { el.classList.add('is-out'); setTimeout(() => el.remove(), 180); }, ttl);
  el.addEventListener('mouseenter', () => clearTimeout(t));
}

export async function copyText(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
    toast('Copied', 'ok');
  } catch {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand('copy'); toast('Copied', 'ok'); } catch { toast('Copy failed', 'err'); }
    document.body.removeChild(ta);
  }
}

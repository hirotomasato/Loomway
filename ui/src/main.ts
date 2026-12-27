import './style.css';
import { icon } from './icons';
import { api, esc, toast, copyText, h } from './api';
import type {
  AccountRow, Attempt, AutoPatrolState, BindResponse, Candidate, ConnectNode, ConnectStatus,
  CountryInfo, DeployResultUI, ExportFormat, HistoryEntry, PoolStats, Relay, RescanProgress,
  TokenInfo, Winner,
} from './types';

// ---------- state ----------

type Page = 'accounts' | 'countries' | 'deploy' | 'relays' | 'patrol' | 'connect' | 'settings';

interface Banner { text: string; kind: 'ok' | 'err' | 'info' }

interface State {
  page: Page;
  accounts: AccountRow[];
  countries: CountryInfo[];
  countriesLoaded: boolean;
  countriesLoading: boolean;
  selectedAccount: string;
  selectedCountry: string;
  token: string;
  tokenInfo: TokenInfo | null;
  patrolResults: Record<string, string>;
  relays: Relay[];
  autoPatrol: AutoPatrolState | null;
  patrolHistory: HistoryEntry[];
  dataDirs: { creds?: string; registry?: string; history?: string } | null;
  banner: Banner | null;
  busy: string;
  action: string;
  progress: { done: number; total: number } | null;
}

const state: State = {
  page: 'accounts',
  accounts: [],
  countries: [],
  countriesLoaded: false,
  countriesLoading: false,
  selectedAccount: '',
  selectedCountry: '',
  token: '',
  tokenInfo: null,
  patrolResults: {},
  relays: [],
  autoPatrol: null,
  patrolHistory: [],
  dataDirs: null,
  banner: null,
  busy: '',
  action: '',
  progress: null,
};

function setBusy(el: HTMLElement | null, on: boolean): void {
  if (!el) return;
  el.classList.toggle('is-busy', on);
  if ('disabled' in el) (el as HTMLButtonElement).disabled = on;
}

function beginAction(text: string): void {
  state.action = text;
  updateActionBar();
}

function progressAction(done: number, total: number, text: string): void {
  state.action = text;
  state.progress = { done, total };
  updateActionBar();
}

function endAction(): void {
  state.action = '';
  state.progress = null;
  updateActionBar();
}

function updateActionBar(): void {
  const el = document.getElementById('actionBar');
  if (!el) return;
  if (!state.action) { el.innerHTML = ''; el.style.display = 'none'; return; }
  el.style.display = '';
  const cnt = state.progress ? `<span class="mono">${state.progress.done}/${state.progress.total}</span>` : '';
  el.innerHTML = `<span class="spin"></span>${cnt}<span>${esc(state.action)}</span>`;
}

function banner(text: string, kind: Banner['kind'] = 'ok'): void {
  state.banner = { text, kind };
  setTimeout(() => { if (state.banner && state.banner.text === text) { state.banner = null; } }, 6000);
}

const root = document.getElementById('app')!;

// ---------- shell ----------

function shell(content: string): string {
  const nAccounts = state.accounts.length;
  const nPinned = state.accounts.filter((a) => a.status === 'PINNED').length;
  return `
  <div class="app">
    <aside class="sidebar">
      <div class="sidebar-head">
        <span class="logo-mark">${icon('logo', 18)}</span>
        <div>
          <div class="logo-text">Loom<span>way</span></div>
          <div class="logo-sub">Desktop</div>
        </div>
      </div>
      <nav class="nav">
        ${navItem('accounts', 'users', 'Accounts', nAccounts)}
        ${navItem('countries', 'globe', 'Countries', state.countriesLoaded ? state.countries.length : '')}
        ${navItem('deploy', 'rocket', 'Deploy', '')}
        ${navItem('relays', 'link', 'Relays', state.relays.length || '')}
        ${navItem('patrol', 'radar', 'Patrol', '')}
        ${navItem('connect', 'shield', 'Connect', '')}
        ${navItem('settings', 'settings', 'Settings', '')}
      </nav>
      <div class="sidebar-foot">
        <strong>${nPinned}/${nAccounts}</strong> accounts pinned
      </div>
    </aside>
    <div class="main">
      <header class="topbar">
        <h1>${pageTitle()}</h1>
        <div class="spacer"></div>
        <div id="actionBar" class="action-chip"></div>
        ${state.tokenInfo ? `<span class="chip chip--mint">${icon('shield', 12)} ${esc(state.tokenInfo.accounts[0]?.name || 'token ok')}</span>` : `<span class="chip">${icon('lock', 12)} no token</span>`}
      </header>
      <div class="content">${state.banner ? `<div class="banner banner--${state.banner.kind}">${icon(state.banner.kind === 'ok' ? 'check' : state.banner.kind === 'err' ? 'alert' : 'info', 15)}<span>${esc(state.banner.text)}</span><button class="banner-x" data-banner-x>${icon('x', 13)}</button></div>` : ''}${content}</div>
    </div>
  </div>`;
}

function navItem(page: Page, iconName: string, label: string, count: number | string = ''): string {
  const active = state.page === page ? ' is-active' : '';
  return `<button class="nav-item${active}" data-nav="${page}" type="button">
    ${icon(iconName, 17)}<span>${label}</span>${count !== '' ? `<span class="nav-count">${esc(count)}</span>` : ''}
  </button>`;
}

function pageTitle(): string {
  return { accounts: 'Accounts', countries: 'Countries', deploy: 'Deploy relay', relays: 'Relays', patrol: 'Patrol', connect: 'Connect', settings: 'Settings' }[state.page];
}

// ---------- render ----------

function render(): void {
  let content = '';
  switch (state.page) {
    case 'accounts': content = accountsView(); break;
    case 'countries': content = countriesView(); break;
    case 'deploy': content = deployView(); break;
    case 'relays': content = relaysView(); break;
    case 'patrol': content = patrolView(); break;
    case 'connect': content = connectView(); break;
    case 'settings': content = settingsView(); break;
  }
  root.innerHTML = shell(content);
  updateActionBar();
  bindShell();
  bindPage();
}

function bindShell(): void {
  root.querySelector<HTMLElement>('[data-banner-x]')?.addEventListener('click', () => { state.banner = null; render(); });
  root.querySelectorAll<HTMLElement>('[data-nav]').forEach((el) => {
    el.addEventListener('click', () => {
      state.page = el.dataset.nav as Page;
      render();
      if (state.page === 'countries' && !state.countriesLoaded && !state.countriesLoading) {
        void loadCountries();
      }
      if (state.page === 'relays' && !state.relays.length) {
        void loadRelays();
      }
      if (state.page === 'connect' && !conn.nodes.length) {
        void refreshConnect();
      }
      if (state.page === 'patrol' && !state.autoPatrol) {
        void loadPatrolExtras();
      }
    });
  });
}

// ---------- account status helpers ----------

function statusDot(st: string): string {
  if (st === 'HEALTHY' || st === 'PINNED') return 'up';
  if (st === 'DRIFTED') return 'warn';
  if (st === 'DOWN' || st === 'NO_WINNER') return 'down';
  return 'idle';
}

function statusBadge(a: AccountRow): string {
  const st = state.patrolResults[a.file] || a.status;
  const dot = statusDot(st);
  const cls = dot === 'up' ? 'badge-pill--mint' : dot === 'warn' ? 'badge-pill--warn' : dot === 'down' ? 'badge-pill--bad' : '';
  return `<span class="badge-pill ${cls}"><span class="status-dot status-dot--${dot}" style="margin:0"></span>${esc(st)}</span>`;
}

// ---------- accounts view ----------

function accountsView(): string {
  const rows = state.accounts;
  const pinned = rows.filter((a) => a.status === 'PINNED').length;
  const stats = `
    <div class="stats">
      <div class="stat"><div class="stat-label">${icon('users', 12)} Accounts</div><div class="stat-value">${rows.length}</div></div>
      <div class="stat stat--mint"><div class="stat-label">${icon('zap', 12)} Pinned</div><div class="stat-value">${pinned}</div></div>
      <div class="stat stat--good"><div class="stat-label">${icon('signal', 12)} Healthy</div><div class="stat-value">${countHealthy()}<small> / ${Object.keys(state.patrolResults).length || 0}</small></div></div>
      <div class="stat"><div class="stat-label">${icon('globe', 12)} Countries</div><div class="stat-value">${new Set(rows.map((a) => a.country).filter(Boolean)).size}</div></div>
    </div>`;

  const table = rows.length
    ? `<div class="table-wrap"><table class="table">
        <thead><tr><th>Account</th><th>Country</th><th>Exit IP</th><th>Tier</th><th>ISP</th><th>Status</th><th></th></tr></thead>
        <tbody>${rows.map(accountRow).join('')}</tbody>
      </table></div>`
    : `<div class="table-wrap"><div class="empty">${icon('users', 28)}<div>No accounts yet.</div><div class="hint">Use "Add keys" to import URnetwork keys.</div></div></div>`;

  return `
    <div class="page-head">
      <div>
        <h2>Accounts</h2>
        <p>Each account holds one active exit. Open a row for its exit, pool and rescan log.</p>
      </div>
      <div class="page-actions">
        <button class="btn" data-act="refresh">${icon('refresh', 15)} Refresh</button>
        <button class="btn" data-act="import-bundle">${icon('upload', 15)} Import bundle</button>
        <button class="btn btn--go" data-act="add-keys">${icon('plus', 15)} Add keys</button>
      </div>
    </div>
    ${stats}
    ${table}`;
}

function accountRow(a: AccountRow): string {
  const tier = a.tier ? `<span class="tier tier--${esc(a.tier)}">${esc(a.tier)}</span>` : '<span class="dim">-</span>';
  return `<tr class="is-clickable" data-account="${esc(a.file)}">
    <td><strong>${esc(a.label)}</strong></td>
    <td class="mono">${esc(a.country || '-')}</td>
    <td class="mono">${esc(a.exit_ip || '-')}</td>
    <td>${tier}</td>
    <td class="small">${esc(a.isp || '-')}</td>
    <td class="status-cell">${statusBadge(a)}</td>
    <td><div class="row-actions">
      <button class="btn btn--icon btn--ghost" data-rescan="${esc(a.file)}" title="Rescan">${icon('refresh', 14)}</button>
      <button class="btn btn--icon btn--ghost" data-patrol="${esc(a.file)}" title="Patrol">${icon('radar', 14)}</button>
      <button class="btn btn--icon btn--ghost" data-detail="${esc(a.file)}" title="Detail">${icon('chevronRight', 14)}</button>
      <button class="btn btn--icon btn--ghost" data-delete="${esc(a.file)}" title="Delete account">${icon('trash', 14)}</button>
    </div></td>
  </tr>`;
}

function accOf(file: string): AccountRow | undefined {
  return state.accounts.find((a) => a.file === file);
}

function countHealthy(): number {
  return Object.values(state.patrolResults).filter((s) => s === 'HEALTHY').length;
}

function bindPage(): void {
  switch (state.page) {
    case 'accounts': bindAccounts(); break;
    case 'countries': bindCountries(); break;
    case 'deploy': bindDeploy(); break;
    case 'relays': bindRelays(); break;
    case 'patrol': bindPatrol(); break;
    case 'connect': bindConnect(); break;
    case 'settings': bindSettings(); void loadDataDirs(); break;
  }
}

function bindAccounts(): void {
  root.querySelector<HTMLElement>('[data-act="refresh"]')?.addEventListener('click', async (e) => {
    const b = e.currentTarget as HTMLElement;
    setBusy(b, true);
    await refreshAccounts();
    setBusy(root.querySelector<HTMLElement>('[data-act="refresh"]'), false);
  });
  root.querySelector<HTMLElement>('[data-act="add-keys"]')?.addEventListener('click', openAddKeys);
  root.querySelector<HTMLElement>('[data-act="import-bundle"]')?.addEventListener('click', openImportBundle);
  root.querySelectorAll<HTMLElement>('[data-account]').forEach((tr) => {
    tr.addEventListener('click', (e) => {
      const t = e.target as HTMLElement;
      if (t.closest('button')) return;
      openDrawer(tr.dataset.account!);
    });
  });
  root.querySelectorAll<HTMLElement>('[data-rescan]').forEach((b) => {
    b.addEventListener('click', (e) => { e.stopPropagation(); openRescan(b.dataset.rescan!); });
  });
  root.querySelectorAll<HTMLElement>('[data-patrol]').forEach((b) => {
    b.addEventListener('click', async (e) => {
      e.stopPropagation();
      const file = b.dataset.patrol!;
      setBusy(b, true);
      beginAction(`Checking ${accOf(file)?.label || 'account'}…`);
      try {
        const r = await api.patrol(file);
        state.patrolResults[file] = r.status;
        const ok = r.status === 'HEALTHY';
        toast(`${r.status}${r.observed_ip ? ' · ' + r.observed_ip : ''}`, ok ? 'ok' : 'err');
        if (!ok) banner(`${accOf(file)?.label || file}: ${r.status}${r.observed_ip ? ' · ' + r.observed_ip : ''}`, 'err');
      } catch (err) { toast(String(err), 'err'); }
      endAction();
      setBusy(b, false);
      render();
    });
  });
  root.querySelectorAll<HTMLElement>('[data-detail]').forEach((b) => {
    b.addEventListener('click', (e) => { e.stopPropagation(); openDrawer(b.dataset.detail!); });
  });
  root.querySelectorAll<HTMLElement>('[data-delete]').forEach((b) => {
    b.addEventListener('click', (e) => { e.stopPropagation(); openDeleteConfirm(b.dataset.delete!); });
  });
}

function openDeleteConfirm(file: string): void {
  const acc = state.accounts.find((a) => a.file === file);
  const m = h(`<div class="overlay">
    <div class="modal">
      <div class="modal-head"><h3>${icon('trash', 16)} Delete account</h3>
        <button class="btn btn--icon btn--ghost" data-close>${icon('x', 15)}</button></div>
      <p class="note note--warn">Delete creds file <span class="mono">${esc(file)}</span>${acc ? ' (' + esc(acc.label) + ')' : ''}? The URnetwork key is removed from this machine. A deployed relay keeps running until you delete it in Cloudflare.</p>
      <div class="page-actions">
        <button class="btn btn--danger" id="btnDeleteGo">${icon('trash', 15)} Delete</button>
        <button class="btn" id="btnDeleteCancel">Cancel</button>
      </div>
    </div>
  </div>`);
  document.body.appendChild(m);
  m.addEventListener('click', (e) => { if (e.target === m) m.remove(); });
  m.querySelector('[data-close]')!.addEventListener('click', () => m.remove());
  m.querySelector('#btnDeleteCancel')!.addEventListener('click', () => m.remove());
  m.querySelector('#btnDeleteGo')!.addEventListener('click', async () => {
    const btn = m.querySelector<HTMLButtonElement>('#btnDeleteGo')!;
    setBusy(btn, true);
    try {
      const res = await api.deleteAccount(file);
      if (res.error) { toast(res.error, 'err'); setBusy(btn, false); return; }
      banner(`Account deleted: ${acc?.label || file}`, 'ok');
      toast('Account deleted', 'ok');
      m.remove();
      await refreshAccounts();
    } catch (err) {
      toast(String(err), 'err');
      setBusy(btn, false);
    }
  });
}

async function refreshAccounts(): Promise<void> {
  state.accounts = await api.listAccounts();
  render();
}

// ---------- add keys modal ----------

function openAddKeys(): void {
  const m = h(`<div class="overlay">
    <div class="modal modal--wide">
      <div class="modal-head"><h3>${icon('plus', 16)} Add URnetwork keys</h3>
        <button class="btn btn--icon btn--ghost" data-close>${icon('x', 15)}</button></div>
      <p class="note">One key per line. Optional label: <span class="mono">label|urn_...</span>. Each key is saved to its own creds file in ~/.ur (mode 600 on Linux/macOS).</p>
      <div class="field">
        <textarea id="addKeysInput" placeholder="us5|urn_...&#10;urn_...&#10;au6|urn_..."></textarea>
      </div>
      <div class="page-actions">
        <button class="btn btn--go" id="btnAddKeysGo">${icon('check', 15)} Import keys</button>
      </div>
      <div id="addKeysResult" style="margin-top:10px"></div>
    </div>
  </div>`);
  document.body.appendChild(m);
  (m.querySelector('#addKeysInput') as HTMLTextAreaElement).focus();
  m.addEventListener('click', (e) => { if (e.target === m) m.remove(); });
  m.querySelector('[data-close]')!.addEventListener('click', () => m.remove());
  m.querySelector('#btnAddKeysGo')!.addEventListener('click', async () => {
    const raw = (m.querySelector('#addKeysInput') as HTMLTextAreaElement).value;
    const btn = m.querySelector('#btnAddKeysGo') as HTMLButtonElement;
    const out = m.querySelector('#addKeysResult') as HTMLElement;
    setBusy(btn, true);
    beginAction('Importing keys…');
    out.innerHTML = `<p class="busyline"><i></i>Importing keys…</p>`;
    try {
      const res = await api.addKeys(raw);
      if (res.error) {
        out.innerHTML = `<p class="note note--err">${esc(res.error)}</p>`;
        return;
      }
      const failed = res.failed || [];
      const fails = (res.failures || []).map((x) => `<div class="small dim">${esc(x)}</div>`).join('');
      out.innerHTML = res.added > 0
        ? `<p class="note note--ok">Added <strong>${res.added}</strong> key${res.added === 1 ? '' : 's'}${failed.length ? `, ${failed.length} failed` : ''}.<div class="small dim">Saved in ${esc(res.dir || '')}</div>${fails}</p>`
        : `<p class="note note--err">Nothing imported (${failed.length} failed).${fails}</p>`;
      if (res.added > 0) {
        banner(`${res.added} key${res.added === 1 ? '' : 's'} imported${failed.length ? `, ${failed.length} failed` : ''} · saved in ${res.dir || '~/.ur'}`, 'ok');
        toast(`Imported ${res.added} key${res.added === 1 ? '' : 's'}`, 'ok');
        await refreshAccounts();
      } else {
        toast('Nothing imported', 'err');
      }
    } catch (err) {
      out.innerHTML = `<p class="note note--err">Import failed: ${esc(String(err))}</p>`;
      toast('Import failed: ' + String(err), 'err');
    } finally {
      endAction();
      setBusy(btn, false);
    }
  });
}

// ---------- account drawer (winner / pool / log) ----------

let drawerEl: HTMLElement | null = null;
let drawerFile = '';
let drawerTab: 'winner' | 'pool' | 'log' = 'winner';
let drawerPool: PoolStats | null = null;
let drawerAttempts: Attempt[] = [];

function closeDrawer(): void {
  drawerEl?.remove();
  drawerEl = null;
  document.querySelector('.drawer-overlay')?.remove();
}

async function openDrawer(file: string): Promise<void> {
  closeDrawer();
  drawerFile = file;
  drawerTab = 'winner';
  drawerPool = null;
  drawerAttempts = [];
  const ov = h(`<div class="drawer-overlay"></div>`);
  document.body.appendChild(ov);
  ov.addEventListener('click', closeDrawer);
  drawerEl = h(`<aside class="drawer" id="drawer"></aside>`);
  document.body.appendChild(drawerEl);
  await renderDrawer();
}

async function renderDrawer(): Promise<void> {
  if (!drawerEl) return;
  const acc = state.accounts.find((a) => a.file === drawerFile);
  drawerEl.innerHTML = `
    <div class="drawer-head">
      <div style="min-width:0">
        <h3>${esc(acc?.label || drawerFile)}</h3>
        <div class="sub">${esc(acc?.country || '-')} · ${esc(acc?.exit_ip || 'no exit')}</div>
      </div>
      <button class="btn btn--icon btn--ghost" id="drawerClose">${icon('x', 15)}</button>
    </div>
    <div class="drawer-tabs">
      <button class="drawer-tab${drawerTab === 'winner' ? ' is-active' : ''}" data-tab="winner">Winner</button>
      <button class="drawer-tab${drawerTab === 'pool' ? ' is-active' : ''}" data-tab="pool">Pool</button>
      <button class="drawer-tab${drawerTab === 'log' ? ' is-active' : ''}" data-tab="log">Rescan log</button>
    </div>
    <div class="drawer-body" id="drawerBody"><div class="loading-row"><i></i>Loading…</div></div>`;
  drawerEl.querySelector('#drawerClose')!.addEventListener('click', closeDrawer);
  drawerEl.querySelectorAll<HTMLElement>('.drawer-tab').forEach((b) => {
    b.addEventListener('click', () => { drawerTab = b.dataset.tab as 'winner' | 'pool' | 'log'; void renderDrawer(); });
  });
  const body = drawerEl.querySelector('#drawerBody')!;
  if (drawerTab === 'winner') {
    const w = await api.winnerDetail(drawerFile);
    body.innerHTML = w ? winnerCard(w) + actionsRow() : `<p class="note note--warn">No winner pinned for this account.</p>` + actionsRow();
    bindDrawerActions();
  } else if (drawerTab === 'pool') {
    const country = acc?.country || state.selectedCountry || 'US';
    body.innerHTML = `<div class="loading-row"><i></i>Reading provider pool for ${esc(country)}…</div>`;
    try {
      drawerPool = await api.poolStats(drawerFile, country);
      body.innerHTML = poolView(drawerPool, country);
      bindDrawerActions();
    } catch (err) {
      body.innerHTML = `<p class="note note--err">${esc(String(err))}</p>`;
    }
  } else {
    body.innerHTML = logView();
  }
}

function actionsRow(): string {
  return `<div class="page-actions" style="margin-top:14px">
    <button class="btn btn--go btn--sm" id="btnDrawerRescan">${icon('refresh', 14)} Rescan</button>
    <button class="btn btn--sm" id="btnDrawerPatrol">${icon('radar', 14)} Patrol</button>
    <button class="btn btn--sm" id="btnCopyProxy">${icon('copy', 14)} Copy proxy</button>
    <button class="btn btn--sm" id="btnCopyDetail">${icon('download', 14)} Copy detail</button>
  </div>`;
}

function bindDrawerActions(): void {
  drawerEl?.querySelector('#btnDrawerRescan')?.addEventListener('click', () => { closeDrawer(); openRescan(drawerFile); });
  drawerEl?.querySelector('#btnPoolRescan')?.addEventListener('click', () => { closeDrawer(); openRescan(drawerFile); });
  drawerEl?.querySelector('#btnDrawerPatrol')?.addEventListener('click', async () => {
    const r = await api.patrol(drawerFile);
    state.patrolResults[drawerFile] = r.status;
    toast(`${r.status}${r.observed_ip ? ' · ' + r.observed_ip : ''}`, r.status === 'HEALTHY' ? 'ok' : 'err');
    await renderDrawer();
  });
  drawerEl?.querySelector('#btnCopyProxy')?.addEventListener('click', async () => {
    const w = await api.winnerDetail(drawerFile);
    if (w) void copyText(`http://${w.auth_token}:@${w.proxy_host}:${w.http_proxy_port}`);
  });
  drawerEl?.querySelector('#btnCopyDetail')?.addEventListener('click', async () => {
    const txt = await api.exportProxy(drawerFile);
    void copyText(txt);
  });
}

function poolView(p: PoolStats, country: string): string {
  const top = p.top.length
    ? `<div class="section-label">Top fresh providers</div>
       <table class="mini-table">
         <thead><tr><th>City</th><th>Tier</th><th>Est</th><th>ID</th></tr></thead>
         <tbody>${p.top.map((x) => `<tr>
           <td>${esc((x.location as Record<string, unknown>)?.city || '-')}</td>
           <td>${x.tier}</td>
           <td>${(x.estimated_bytes_per_second / 1e6).toFixed(1)} MB/s</td>
           <td class="dim">${esc(x.client_id.slice(0, 8))}…</td>
         </tr>`).join('')}</tbody>
       </table>` : `<p class="note note--warn">No fresh providers: the whole pool is already recorded in the duplicate registry.</p>`;
  const cities = Object.entries(p.city_counts).sort((a, b) => b[1] - a[1]).slice(0, 10)
    .map(([c, n]) => `<span class="chip-sm">${esc(c)} <b>${n}</b></span>`).join('');
  return `
    <div class="pool-grid">
      <div class="pool-cell"><div class="k">Total</div><div class="v">${p.total}</div></div>
      <div class="pool-cell"><div class="k">Fresh</div><div class="v v--mint">${p.fresh}</div></div>
      <div class="pool-cell"><div class="k">Used</div><div class="v">${p.used}</div></div>
      <div class="pool-cell"><div class="k">Cities</div><div class="v">${p.cities}</div></div>
    </div>
    <div class="section-label">${esc(country)} pool by city</div>
    <div class="chip-row">${cities || '<span class="dim small">none</span>'}</div>
    ${top}
    <div class="page-actions" style="margin-top:14px">
      <button class="btn btn--go btn--sm" id="btnPoolRescan">${icon('refresh', 14)} Rescan this country</button>
    </div>`;
}

function logView(): string {
  if (!drawerAttempts.length) {
    return `<div class="empty">${icon('activity', 24)}<div>No rescan yet this session.</div><div class="hint">Press Rescan to pin a new provider; every try is listed here.</div></div>`;
  }
  return `<div class="section-label">${drawerAttempts.length} attempts</div>${attemptsTable(drawerAttempts)}`;
}

function attemptsTable(list: Attempt[]): string {
  return `<div>${list.map((a, i) => `
    <div class="attempt-row">
      <span class="attempt-idx">${i + 1}</span>
      <span class="attempt-dot attempt-dot--${a.skip ? 'skip' : esc(a.verdict)}"></span>
      <span class="attempt-ip">${esc(a.exit_ip || '-')}</span>
      <span class="attempt-verdict">${esc(a.verdict)}${a.isp ? ' · ' + esc(a.isp) : ''}${a.ippure != null ? ' · ip ' + a.ippure : ''}${a.skip ? ` · <span class="attempt-skip">${esc(a.skip)}</span>` : ''}${a.note ? ` · <span class="attempt-note">${esc(a.note)}</span>` : ''}</span>
      ${a.tier ? `<span class="attempt-tier">${esc(a.tier)}</span>` : ''}
      ${a.millis ? `<span class="attempt-ms">${Math.round(a.millis / 1000)}s</span>` : ''}
    </div>`).join('')}</div>`;
}

function candidatesTable(list: Candidate[], country: string): string {
  if (!list.length) {
    return ``;
  }
  const rows = list.map((c, i) => {
    const score = c.ippure != null ? String(c.ippure) : '-';
    const scam = c.scamalytics != null ? String(c.scamalytics) : '-';
    const verdict = `${esc(c.verdict)}${c.skip ? ` · ${esc(c.skip)}` : ''}${c.note ? `<div class="small attempt-note">${esc(c.note)}</div>` : ''}`;
    return `<tr>
      <td class="mono">${i + 1}</td>
      <td class="mono">${esc(c.exit_ip || '-')}</td>
      <td>${esc(c.city || '-')}</td>
      <td class="small">${esc(c.isp || '-')}${c.tier ? `<div class="attempt-tier">${esc(c.tier)}</div>` : ''}</td>
      <td class="mono">${esc(score)}</td>
      <td class="mono">${esc(scam)}</td>
      <td class="small">${verdict}<div class="small dim">${c.millis ? Math.round(c.millis / 1000) + 's' : ''}</div></td>
      <td><button class="btn btn--sm btn--go" data-use="${esc(c.provider_id)}" data-country="${esc(country)}">${icon('check', 12)} Use</button></td>
    </tr>`;
  }).join('');
  return `<div class="table-wrap"><table class="table candidate-table">
    <thead><tr><th>#</th><th>Exit IP</th><th>City</th><th>ISP / tier</th><th>IPPure</th><th>Scam</th><th>Verdict</th><th></th></tr></thead>
    <tbody>${rows}</tbody></table></div>`;
}

function bindCandidateButtons(el: HTMLElement, file: string, country: string): void {
  el.querySelectorAll<HTMLElement>('[data-use]').forEach((b) => {
    b.addEventListener('click', async () => {
      const pid = b.dataset.use!;
      const cc = (b.dataset.country || country).toUpperCase();
      el.querySelectorAll<HTMLButtonElement>('[data-use]').forEach((x) => (x.disabled = true));
      setBusy(b, true);
      beginAction('Pinning the selected provider…');
      try {
        const res = await api.useCandidate(file, pid, cc);
        if (res.ok && res.winner) {
          const verdict = res.attempts && res.attempts[0] ? res.attempts[0].verdict : '';
          toast(`Pinned ${res.winner.exit_ip}${verdict && verdict !== 'pass' ? ' · ' + verdict : ''}`, 'ok');
          banner(`Pinned ${res.winner.exit_ip} · ${res.winner.tier || 'no tier'}${verdict && verdict !== 'pass' ? ' · ' + verdict : ''} (${cc})`, 'ok');
          await refreshAccounts();
          document.querySelector('.overlay .modal [data-close]')?.dispatchEvent(new Event('click'));
        } else {
          toast(res.error || 'Could not pin this provider', 'err');
          el.querySelectorAll<HTMLButtonElement>('[data-use]').forEach((x) => (x.disabled = false));
        }
      } catch (err) {
        toast(String(err), 'err');
        el.querySelectorAll<HTMLButtonElement>('[data-use]').forEach((x) => (x.disabled = false));
      }
      endAction();
      setBusy(b, false);
    });
  });
}

function winnerCard(w: Winner): string {
  const s = (w.screen || {}) as Record<string, any>;
  const ipa = (s.ip_api || {}) as Record<string, unknown>;
  const ip2 = s.ip2location;
  const ipure = s.ippure;
  const scam = s.scamalytics;
  const gate = (name: string, st: string, value: string) => `
    <div class="gate" data-state="${st}">
      <span class="gate-name"><span class="gate-dot"></span>${name}</span>
      <span class="gate-value">${esc(value)}</span>
    </div>`;
  const ipApiState = ipa.status === 'success' ? (ipa.hosting || ipa.proxy ? 'fail' : 'pass') : 'miss';
  const gates = `
    <div class="gates">
      ${gate('ip-api', ipApiState, ipa.status === 'success' ? `${ipa.hosting || ipa.proxy ? 'hosting' : 'clean'} · ${String(ipa.isp || '').slice(0, 18)}` : 'not measured')}
      ${gate('IP2Loc', ip2?.ok ? (ip2.is_proxy ? 'fail' : 'pass') : 'miss', ip2?.ok ? (ip2.is_proxy ? 'proxy' : 'clean') : 'n/a')}
      ${gate('IPPure', ipure?.ok ? (ipure.is_residential === false ? 'fail' : 'pass') : 'miss', ipure?.ok ? `${ipure.fraud_score ?? '-'}${ipure.is_residential === false ? ' · not home' : ''}` : 'n/a')}
      ${gate('Scam', scam?.ok ? ((scam.blacklist_hits?.length ? 'fail' : 'pass')) : 'miss', scam?.ok ? `${scam.fraud_score ?? '-'}${scam.blacklist_hits?.length ? ' · listed' : ''}` : 'n/a')}
    </div>`;
  const rows: Array<[string, string]> = [
    ['Exit IP', w.exit_ip || '-'],
    ['Country', w.country || '-'],
    ['ISP', String(ipa.isp || '-')],
    ['City', String(ipa.city || '-')],
    ['Tier', w.tier || 'none'],
    ['Edge', `${w.proxy_host}:${w.http_proxy_port}`],
    ['Proxy URL', `http://${w.auth_token.slice(0, 8)}…@${w.proxy_host}:${w.http_proxy_port}`],
    ['Pin time', w.bound_at || '-'],
  ];
  return `
    <div class="ledger">
      ${rows.map(([k, v]) => `<div class="ledger-row"><span class="ledger-k">${esc(k)}</span><span class="ledger-v${k === 'Exit IP' ? ' ledger-v--lead' : ''}">${esc(v)}</span></div>`).join('')}
    </div>
    ${gates}`;
}

// ---------- rescan modal ----------

function openRescan(file: string): void {
  const acc = state.accounts.find((a) => a.file === file);
  const country = (acc?.country || 'US').toUpperCase();
  const m = h(`<div class="overlay">
    <div class="modal modal--wide">
      <div class="modal-head"><h3>${icon('refresh', 16)} Rescan ${esc(acc?.label || file)}</h3>
        <button class="btn btn--icon btn--ghost" data-close>${icon('x', 15)}</button></div>
      <p class="note">Pins a new provider, runs the egress check and the four gates. The old exit is released first (URnetwork free tier allows one active exit per account).</p>
      <div class="cols-3">
        <div class="field"><label>Country</label><input id="rescanCountry" type="text" value="${esc(country)}"></div>
        <div class="field"><label>Tries</label><input id="rescanTries" type="number" min="1" max="60" value="15"></div>
        <div class="field"><label>Pool preview</label><div id="rescanPool" class="hint">Reading pool…</div></div>
      </div>
      <div class="page-actions">
        <button class="btn" id="btnRescanPreview" type="button">${icon('globe', 14)} Check pool</button>
        <button class="btn btn--go" id="btnRescanGo" type="button">${icon('zap', 14)} Rescan now</button>
        <button class="btn" id="btnScanCandidates" type="button">${icon('search', 14)} Scan candidates</button>
        <label class="check"><input type="checkbox" id="scanIncludeDC"> include datacenter</label>
        <button class="btn btn--danger" id="btnRescanCancel" type="button" hidden>${icon('x', 14)} Cancel</button>
      </div>
      <div id="rescanProgress" style="margin-top:12px"></div>
      <div id="scanCandidates" style="margin-top:12px"></div>
      <div id="rescanResult" style="margin-top:14px"></div>
    </div>
  </div>`);
  document.body.appendChild(m);
  const countryInput = m.querySelector('#rescanCountry') as HTMLInputElement;
  const poolEl = m.querySelector('#rescanPool') as HTMLElement;
  const resultEl = m.querySelector('#rescanResult') as HTMLElement;
  const progEl = m.querySelector('#rescanProgress') as HTMLElement;
  const cancelBtn = m.querySelector('#btnRescanCancel') as HTMLButtonElement;
  const scanEl = m.querySelector('#scanCandidates') as HTMLElement;
  const scanBtn = m.querySelector('#btnScanCandidates') as HTMLButtonElement;
  const includeDC = m.querySelector('#scanIncludeDC') as HTMLInputElement;
  let watching = true;
  const tally: Record<string, number> = {};
  const rt = (window as unknown as { runtime?: { EventsOn?: (name: string, cb: (...a: unknown[]) => void) => (() => void) | void } }).runtime;
  const offProgress = rt?.EventsOn?.('rescan:progress', (data) => {
    if (!watching) return;
    const p = data as RescanProgress;
    if (!p || p.file !== file) return;
    if (p.step === 'done') {
      const key = p.verdict || 'done';
      tally[key] = (tally[key] || 0) + 1;
    }
    const head = p.total > 0 ? `${p.index}/${p.total}` : '';
    const secs = Math.round((p.elapsed_ms || 0) / 1000);
    const detail = p.step === 'done'
      ? `${p.verdict || 'done'}${p.exit_ip ? ' · ' + p.exit_ip : ''}`
      : p.text || p.step;
    const counts = Object.entries(tally).map(([k, n]) => `${k} ${n}`).join(' · ');
    progEl.innerHTML = `<p class="busyline" style="margin:0"><i></i><span class="mono">${esc(head)}</span> ${esc(detail)}${p.city ? ' · ' + esc(p.city) : ''} <span class="dim" id="rescanElapsed">· ${secs}s</span></p>${counts ? `<div class="attempt-tally">${esc(counts)}</div>` : ''}`;
  });
  const offScan = rt?.EventsOn?.('scan:progress', (data) => {
    if (!watching) return;
    const p = data as RescanProgress;
    if (!p || p.file !== file) return;
    const head = p.total > 0 ? `${p.index}/${p.total}` : '';
    const secs = Math.round((p.elapsed_ms || 0) / 1000);
    const detail = p.step === 'done' ? (p.verdict || 'done') : (p.text || p.step);
    progEl.innerHTML = `<p class="busyline" style="margin:0"><i></i><span class="mono">${esc(head)}</span> ${esc(detail)}${p.city ? ' · ' + esc(p.city) : ''}${p.exit_ip ? ' · ' + esc(p.exit_ip) : ''} <span class="dim" id="rescanElapsed">· ${secs}s</span></p>`;
  });
  let runStart = 0;
  const tick = setInterval(() => {
    if (!watching || !runStart) return;
    const el = document.getElementById('rescanElapsed');
    if (el) el.textContent = `· ${Math.round((Date.now() - runStart) / 1000)}s`;
  }, 1000);

  function close() {
    watching = false;
    clearInterval(tick);
    if (typeof offProgress === 'function') offProgress();
    if (typeof offScan === 'function') offScan();
    m.remove();
  }
  m.querySelector('[data-close]')!.addEventListener('click', close);
  m.addEventListener('click', (e) => { if (e.target === m) close(); });
  cancelBtn.addEventListener('click', async () => {
    try { await api.cancelBind(file); } catch { /* ignore */ }
  });

  async function preview(): Promise<void> {
    const cc = countryInput.value.trim().toUpperCase();
    if (!cc) return;
    const b = m.querySelector<HTMLButtonElement>('#btnRescanPreview');
    setBusy(b, true);
    poolEl.innerHTML = `<span class="busyline" style="margin:0"><i></i>reading pool…</span>`;
    try {
      const p = await api.poolStats(file, cc);
      poolEl.innerHTML = `<span class="chip-sm">${esc(p.country)}</span> <span class="chip-sm">total <b>${p.total}</b></span> <span class="chip-sm">fresh <b>${p.fresh}</b></span> <span class="chip-sm">used <b>${p.used}</b></span> <span class="chip-sm">cities <b>${p.cities}</b></span>`;
    } catch (err) { poolEl.innerHTML = `<span class="note note--err" style="margin:0">${esc(String(err))}</span>`; }
    setBusy(b, false);
  }
  m.querySelector('#btnRescanPreview')!.addEventListener('click', () => void preview());
  void preview();

  scanBtn.addEventListener('click', async () => {
    const cc = countryInput.value.trim().toUpperCase();
    if (!cc) return;
    const triesInput = m.querySelector('#rescanTries') as HTMLInputElement | null;
    const tries = Math.max(1, Math.min(60, Number(triesInput?.value || 10)));
    setBusy(scanBtn, true);
    cancelBtn.hidden = false;
    progEl.innerHTML = '';
    scanEl.innerHTML = '';
    runStart = Date.now();
    beginAction(`Scanning ${tries} candidates in ${cc}…`);
    try {
      const res = await api.scanCandidates(file, cc, tries, includeDC.checked);
      runStart = 0;
      cancelBtn.hidden = true;
      endAction();
      setBusy(scanBtn, false);
      if (res.error) {
        scanEl.innerHTML = `<p class="note note--err">${esc(res.error)}</p>`;
      } else {
        scanEl.innerHTML = candidatesTable(res.candidates || [], cc);
        if (!(res.candidates || []).length) {
          if ((res.filtered || 0) > 0) {
            scanEl.innerHTML = `<p class="note note--warn">${res.filtered} candidate${res.filtered === 1 ? '' : 's'} were datacenter or below the threshold and are hidden. Tick <b>include datacenter</b> to list them.</p>`;
          } else {
            scanEl.innerHTML = `<p class="note note--warn">No candidates came back. The pool may be empty or every provider was refused.</p>`;
          }
        }
        bindCandidateButtons(scanEl, file, cc);
        if (res.hosted) {
          scanEl.insertAdjacentHTML('afterbegin', `<p class="note note--warn">URnetwork refused the proxies: hosted providers need a paid plan on this account. Pick another country or an ordinary provider.</p>`);
        }
      }
    } catch (err) {
      endAction();
      setBusy(scanBtn, false);
      cancelBtn.hidden = true;
      scanEl.innerHTML = `<p class="note note--err">${esc(String(err))}</p>`;
    }
  });

  m.querySelector('#btnRescanGo')!.addEventListener('click', async () => {
    const cc = countryInput.value.trim().toUpperCase();
    if (!cc) return;
    const goBtn = m.querySelector<HTMLButtonElement>('#btnRescanGo')!;
    setBusy(goBtn, true);
    cancelBtn.hidden = false;
    progEl.innerHTML = '';
    runStart = Date.now();
    beginAction(`Pinning and screening ${cc} providers…`);
    resultEl.innerHTML = `<p class="busyline"><i></i>Pinning and screening ${esc(cc)} providers. This takes a few minutes.</p>`;
    drawerAttempts = [];
    drawerTab = 'log';
    drawerFile = file;
    try {
      const triesInput = m.querySelector('#rescanTries') as HTMLInputElement | null;
      const tries = Math.max(1, Math.min(60, Number(triesInput?.value || 15)));
      const res: BindResponse = await api.bindWithAttempts(file, cc, tries);
      drawerAttempts = res.attempts || [];
      if (res.ok && res.winner) {
        resultEl.innerHTML = `<p class="note note--ok">Pinned <strong>${esc(res.winner.exit_ip)}</strong> (${esc(res.winner.tier || 'no tier')}) after ${res.tried} tries.</p>${attemptsTable(drawerAttempts)}`;
        banner(`Pinned ${res.winner.exit_ip} · ${res.winner.tier || 'no tier'} (${cc})`, 'ok');
        toast(`Pinned ${res.winner.exit_ip}`, 'ok');
      } else {
        resultEl.innerHTML = `<p class="note note--err">${esc(res.error || 'No qualifying provider')} (${res.tried} tries)</p>${attemptsTable(drawerAttempts)}`;
        toast(res.error || 'No qualifying provider', 'err');
      }
      await refreshAccounts();
    } catch (err) {
      resultEl.innerHTML = `<p class="note note--err">${esc(String(err))}</p>`;
      toast(String(err), 'err');
    }
    cancelBtn.hidden = true;
    runStart = 0;
    endAction();
    setBusy(goBtn, false);
  });
}

// ---------- countries view ----------

function countriesView(): string {
  const list = state.countries;
  let body: string;
  if (state.countriesLoading) {
    body = `<div class="table-wrap"><div class="loading-row"><i></i>Loading countries…</div></div>`;
  } else if (list.length) {
    body = `<div class="country-grid">${list.map((c) => `
      <button class="country-card${state.selectedCountry === c.code ? ' is-selected' : ''}" data-country="${esc(c.code)}" type="button">
        <span class="country-code">${esc(c.code)}</span>
        <span class="country-name">${esc(c.name)}</span>
        <span class="country-count">${c.count} providers</span>
      </button>`).join('')}</div>`;
  } else {
    body = `<div class="table-wrap"><div class="empty">${icon('globe', 28)}<div>No countries loaded.</div>
      <p class="hint">Pick an account, then press "Load countries".</p></div></div>`;
  }
  return `
    <div class="page-head">
      <div><h2>Countries</h2><p>Provider counts per country. Pick a country to rescan the selected account.</p></div>
      <div class="page-actions">
        <select id="countryAccount">${state.accounts.map((a) => `<option value="${esc(a.file)}"${a.file === state.selectedAccount ? ' selected' : ''}>${esc(a.label)}</option>`).join('')}</select>
        <button class="btn" id="btnReloadCountries">${icon('refresh', 15)} Reload</button>
      </div>
    </div>
    ${body}`;
}

function bindCountries(): void {
  root.querySelector<HTMLElement>('#btnReloadCountries')?.addEventListener('click', async () => {
    const sel = root.querySelector<HTMLSelectElement>('#countryAccount');
    if (sel) state.selectedAccount = sel.value;
    const btn = root.querySelector<HTMLButtonElement>('#btnReloadCountries');
    setBusy(btn, true);
    await loadCountries(true);
    setBusy(root.querySelector<HTMLButtonElement>('#btnReloadCountries'), false);
  });
  root.querySelectorAll<HTMLElement>('[data-country]').forEach((el) => {
    el.addEventListener('click', () => {
      const cc = el.dataset.country!;
      state.selectedCountry = cc;
      const acc = state.selectedAccount || state.accounts[0]?.file || '';
      if (!acc) { toast('Add an account first', 'err'); return; }
      openRescanForCountry(acc, cc);
      render();
    });
  });
}

function openRescanForCountry(file: string, cc: string): void {
  openRescan(file);
  const m = document.querySelector('.overlay .modal') as HTMLElement | null;
  const inp = m?.querySelector('#rescanCountry') as HTMLInputElement | null;
  if (inp) { inp.value = cc; inp.dispatchEvent(new Event('input')); m?.querySelector('#btnRescanPreview')?.dispatchEvent(new Event('click')); }
}

async function loadCountries(force = false): Promise<void> {
  if (state.countriesLoading) return;
  if (state.countriesLoaded && !force) return;
  if (state.accounts.length === 0) await refreshAccounts();
  const creds = state.selectedAccount || state.accounts[0]?.file || '';
  if (!creds) return;
  state.countriesLoading = true;
  render();
  try {
    state.countries = await api.listCountries(creds);
    state.countriesLoaded = true;
  } catch (err) { toast(String(err), 'err'); }
  state.countriesLoading = false;
  render();
}

// ---------- deploy view ----------

function deployView(): string {
  const domains = state.tokenInfo?.zones.map((z) => z.name) || [];
  return `
    <div class="page-head">
      <div><h2>Deploy relay</h2><p>Deploy a Pages project with a VLESS worker behind a pinned exit. Custom domain required.</p></div>
    </div>
    <div class="card">
      <div class="card-title">${icon('key', 15)} Cloudflare token</div>
      <div class="field">
        <input id="cfToken" type="password" placeholder="cfat_…" value="${esc(state.token)}" autocomplete="off">
        <div class="hint">Needs Account Settings: Read, Cloudflare Pages: Edit, Workers KV: Edit, DNS: Edit (for the custom domain).</div>
      </div>
      <div class="page-actions">
        <button class="btn" id="btnVerifyToken">${icon('shield', 15)} Check token</button>
        ${state.tokenInfo ? `<span class="chip chip--good">${icon('check', 12)} ${esc(state.tokenInfo.accounts[0]?.name || 'ok')} · ${state.tokenInfo.zones.length} zone(s)</span>` : ''}
      </div>
    </div>

    <form id="deployForm" style="margin-top:14px">
      <div class="card">
        <div class="card-title">${icon('rocket', 15)} Project</div>
        <div class="cols-2">
          <div class="field">
            <label>Account (winner)</label>
            <select id="deployAccount">${state.accounts.map((a) => `<option value="${esc(a.file)}"${a.file === state.selectedAccount ? ' selected' : ''}>${esc(a.label)}${a.country ? ' · ' + esc(a.country) : ''}</option>`).join('')}</select>
          </div>
          <div class="field">
            <label>Country prefix</label>
            <input id="deployPrefix" type="text" placeholder="auto from account" value="${esc(prefixForSelected())}">
          </div>
        </div>
        <div class="cols-2">
          <div class="field">
            <label>Project name</label>
            <input id="deployProject" type="text" placeholder="auto: <prefix><n> in order">
            <div class="hint">Empty = next free number for the prefix. <span class="preview-name" id="deployNamePreview"></span></div>
          </div>
          <div class="field">
            <label>Custom domain <span class="opt">required</span></label>
            <input id="deployDomain" type="text" list="zoneList" placeholder="${esc(`${prefixForSelected() || 'au'}1.${domains[0] || 'example.com'}`)}">
            <datalist id="zoneList">${domains.map((d) => `<option value="${esc(d)}">`).join('')}</datalist>
            <div class="hint">${domains.length ? `Zones: ${domains.map(esc).join(', ')}` : 'No zone on this account: add a domain in Cloudflare first.'}</div>
          </div>
        </div>
        <div class="cols-3">
          <div class="field"><label>Node prefix</label><input id="deployNodePrefix" type="text" placeholder="AU1"></div>
          <div class="field"><label>TLS fingerprint</label>
            <select id="deployFp"><option value="chrome">chrome</option><option value="firefox">firefox</option><option value="safari">safari</option><option value="ios">ios</option><option value="android">android</option><option value="randomized">randomized</option></select>
          </div>
          <div class="field"><label>WebSocket path</label><input id="deployWs" type="text" value="/"></div>
        </div>
        <div class="page-actions">
          <button class="btn btn--go" type="submit" id="btnDeploy">${icon('rocket', 15)} Deploy relay</button>
        </div>
      </div>
    </form>
    <div id="deployResult"></div>`;
}

function prefixForSelected(): string {
  const a = state.accounts.find((x) => x.file === state.selectedAccount);
  return (a?.country || '').toLowerCase();
}

function bindDeploy(): void {
  root.querySelector<HTMLInputElement>('#cfToken')?.addEventListener('input', (e) => { state.token = (e.target as HTMLInputElement).value.trim(); });
  root.querySelector('#btnVerifyToken')?.addEventListener('click', async () => {
    if (!state.token) { toast('Paste a Cloudflare token first', 'err'); return; }
    const btn = root.querySelector<HTMLButtonElement>('#btnVerifyToken')!;
    setBusy(btn, true);
    beginAction('Checking Cloudflare token…');
    try {
      state.tokenInfo = await api.verifyToken(state.token);
      const acct = state.tokenInfo.accounts[0]?.name || 'account';
      banner(`Cloudflare token ok · ${acct} · ${state.tokenInfo.zones.length} zone${state.tokenInfo.zones.length === 1 ? '' : 's'}`, 'ok');
      toast('Token verified', 'ok');
    } catch (err) { banner(String(err), 'err'); toast(String(err), 'err'); }
    endAction();
    render();
  });
  const sel = root.querySelector<HTMLSelectElement>('#deployAccount');
  sel?.addEventListener('change', () => {
    state.selectedAccount = sel.value;
    const pf = root.querySelector<HTMLInputElement>('#deployPrefix');
    if (pf) pf.value = prefixForSelected();
    void previewName();
  });
  const pfx = root.querySelector<HTMLInputElement>('#deployPrefix');
  pfx?.addEventListener('input', () => void previewName());
  void previewName();

  function domainFor(name: string): string {
    const zones = state.tokenInfo?.zones || [];
    if (!name || !zones.length) return '';
    return `${name}.${zones[0].name}`;
  }

  async function previewName(): Promise<void> {
    const el = root.querySelector('#deployNamePreview');
    if (!el || !state.token || !state.tokenInfo) return;
    const prefix = (root.querySelector<HTMLInputElement>('#deployPrefix')?.value || '').trim().toLowerCase();
    if (!prefix) return;
    try {
      const next = await api.nextName(state.token, state.tokenInfo.default_account_id, prefix);
      el.textContent = next;
      const dom = root.querySelector<HTMLInputElement>('#deployDomain');
      if (dom && !dom.value) dom.placeholder = domainFor(next) || dom.placeholder;
    } catch { /* ignore preview errors */ }
  }

  root.querySelector<HTMLFormElement>('#deployForm')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const domain = (root.querySelector('#deployDomain') as HTMLInputElement).value.trim();
    if (!domain) { toast('Custom domain is required', 'err'); return; }
    if (state.accounts.length === 0) await refreshAccounts();
    const opts = {
      token: state.token,
      account_id: state.tokenInfo?.default_account_id || '',
      project_name: (root.querySelector('#deployProject') as HTMLInputElement).value.trim(),
      creds_file: (root.querySelector('#deployAccount') as HTMLSelectElement).value || state.accounts[0]?.file || '',
      custom_domain: domain,
      node_prefix: (root.querySelector('#deployNodePrefix') as HTMLInputElement).value.trim(),
      fingerprint: (root.querySelector('#deployFp') as HTMLSelectElement).value,
      ws_path: (root.querySelector('#deployWs') as HTMLInputElement).value.trim() || '/',
      admin_password: '',
      uuid: '',
    };
    const btn = root.querySelector<HTMLButtonElement>('#btnDeploy')!;
    setBusy(btn, true);
    beginAction('Deploying relay to Cloudflare Pages…');
    try {
      const r = await api.deploy(opts);
      renderDeployResult(r);
      if (r.ok) {
        banner(`Relay deployed · ${r.active_host || r.pages_host || r.project_name}`, 'ok');
        toast('Relay deployed', 'ok');
      } else {
        banner(r.error || 'Deploy failed', 'err');
        toast(r.error || 'Deploy failed', 'err');
      }
    } catch (err) { banner(String(err), 'err'); toast(String(err), 'err'); }
    endAction();
    setBusy(root.querySelector<HTMLButtonElement>('#btnDeploy'), false);
  });
}

function renderDeployResult(r: DeployResultUI): void {
  const box = root.querySelector('#deployResult')!;
  if (!r.ok) { box.innerHTML = `<p class="note note--err">${esc(r.error || 'Deploy failed')}</p>`; return; }
  box.innerHTML = `
    <div class="card" style="margin-top:14px">
      <div class="card-title">${icon('check', 15)} Deployed</div>
      <div class="ledger">
        <div class="ledger-row"><span class="ledger-k">Project</span><span class="ledger-v ledger-v--lead">${esc(r.project_name)}</span></div>
        <div class="ledger-row"><span class="ledger-k">Host</span><span class="ledger-v">${esc(r.active_host || r.pages_host)}</span></div>
        <div class="ledger-row"><span class="ledger-k">UUID</span><span class="ledger-v">${esc(r.uuid)}</span></div>
        <div class="ledger-row"><span class="ledger-k">Admin pwd</span><span class="ledger-v">${esc(r.admin_password)}</span></div>
        <div class="ledger-row"><span class="ledger-k">VLESS</span><span class="ledger-v">${esc(r.vless)}</span></div>
      </div>
      <div class="page-actions" style="margin-top:12px">
        <button class="btn" id="btnCopyVless">${icon('copy', 15)} Copy VLESS</button>
        <button class="btn" id="btnCopySub">${icon('link', 15)} Copy subscription</button>
      </div>
    </div>`;
  root.querySelector('#btnCopyVless')?.addEventListener('click', () => void copyText(r.vless || ''));
  root.querySelector('#btnCopySub')?.addEventListener('click', () => void copyText(r.sub_url || ''));
}

// ---------- patrol view ----------

function patrolView(): string {
  const ap = state.autoPatrol;
  const rows = state.accounts.map((a) => {
    return `<tr>
      <td><strong>${esc(a.label)}</strong></td>
      <td class="mono">${esc(a.country || '-')}</td>
      <td class="mono">${esc(a.exit_ip || '-')}</td>
      <td class="status-cell">${statusBadge(a)}</td>
      <td><div class="row-actions">
        <button class="btn btn--sm" data-patrol="${esc(a.file)}">${icon('radar', 13)} Check</button>
        <button class="btn btn--sm" data-rebind="${esc(a.file)}">${icon('refresh', 13)} Rebind</button>
      </div></td>
    </tr>`;
  }).join('');
  const hist = state.patrolHistory;
  const histRows = hist.length
    ? hist.map((h) => `<tr>
        <td class="mono small">${esc((h.time || '').replace('T', ' ').slice(0, 19))}</td>
        <td><strong>${esc(h.account)}</strong></td>
        <td class="mono">${esc(h.kind)}</td>
        <td>${esc(h.status)}</td>
        <td class="mono">${esc(h.exit_ip || '-')}${h.prev_ip && h.prev_ip !== h.exit_ip ? ' <span class="dim">← ' + esc(h.prev_ip) + '</span>' : ''}</td>
        <td>${h.tier ? `<span class="tier tier--${esc(h.tier)}">${esc(h.tier)}</span>` : '<span class="dim">-</span>'}</td>
      </tr>`).join('')
    : '';
  const autoCard = `
    <div class="card" style="margin-bottom:14px">
      <div class="card-title">${icon('activity', 15)} Auto-patrol</div>
      <div class="page-actions">
        <select id="autoPatrolMinutes" ${ap?.running ? 'disabled' : ''}>
          ${[15, 30, 60, 120, 240].map((m) => `<option value="${m}"${(ap?.interval_min || 30) === m ? ' selected' : ''}>every ${m} min</option>`).join('')}
        </select>
        ${ap?.running
          ? `<button class="btn btn--danger" id="btnAutoPatrolStop">${icon('x', 15)} Stop</button>`
          : `<button class="btn btn--go" id="btnAutoPatrolStart">${icon('activity', 15)} Start auto-patrol</button>`}
        ${ap?.running ? `<span class="chip chip--good">${icon('check', 12)} running</span>` : ''}
        ${ap?.last_run ? `<span class="chip">${icon('radar', 12)} last ${esc(ap.last_run.replace('T', ' ').slice(0, 19))}</span>` : ''}
        ${ap?.next_run && ap?.running ? `<span class="chip">${icon('lock', 12)} next ${esc(ap.next_run.replace('T', ' ').slice(0, 19))}</span>` : ''}
      </div>
      ${ap?.last_run ? `<p class="hint" style="margin-top:8px">Last pass: ${ap.checked} checked, ${ap.rebound} rebound${ap.last_status ? ', status ' + esc(ap.last_status) : ''}. Rebound accounts get their KV hot-updated when a token is saved.</p>` : ''}
    </div>`;

  return `
    <div class="page-head">
      <div><h2>Patrol</h2><p>Check each pinned exit. DOWN or DRIFTED: rebind and hot-update its KV.</p></div>
      <div class="page-actions"><button class="btn" id="btnPatrolAll">${icon('radar', 15)} Check all</button></div>
    </div>
    ${autoCard}
    <div class="table-wrap"><table class="table">
      <thead><tr><th>Account</th><th>Country</th><th>Exit IP</th><th>Status</th><th></th></tr></thead>
      <tbody>${rows}</tbody>
    </table></div>
    <div class="page-head" style="margin-top:22px"><div><h2 style="font-size:16px">History</h2><p>Recent binds and patrol checks.</p></div></div>
    ${histRows
      ? `<div class="table-wrap"><table class="table">
          <thead><tr><th>Time</th><th>Account</th><th>Kind</th><th>Status</th><th>Exit IP</th><th>Tier</th></tr></thead>
          <tbody>${histRows}</tbody></table></div>`
      : `<div class="table-wrap"><div class="empty">${icon('activity', 28)}<div>No history yet.</div><div class="hint">Run a patrol or bind an account; events are recorded here.</div></div></div>`}`;
}

function bindPatrol(): void {
  root.querySelectorAll<HTMLElement>('[data-patrol]').forEach((b) => {
    b.addEventListener('click', async () => {
      const file = b.dataset.patrol!;
      setBusy(b, true);
      beginAction(`Checking ${accOf(file)?.label || 'account'}…`);
      try {
        const r = await api.patrol(file);
        state.patrolResults[file] = r.status;
        const ok = r.status === 'HEALTHY';
        toast(`${r.status}${r.observed_ip ? ' · ' + r.observed_ip : ''}`, ok ? 'ok' : 'err');
        if (!ok) banner(`${accOf(file)?.label || file}: ${r.status}`, 'err');
      } catch (err) { toast(String(err), 'err'); }
      endAction();
      setBusy(b, false);
      void loadPatrolExtras();
      render();
    });
  });
  root.querySelectorAll<HTMLElement>('[data-rebind]').forEach((b) => {
    b.addEventListener('click', () => {
      const file = b.dataset.rebind!;
      const acc = state.accounts.find((a) => a.file === file);
      openRescan(file);
      const m = document.querySelector('.overlay .modal') as HTMLElement | null;
      const inp = m?.querySelector('#rescanCountry') as HTMLInputElement | null;
      if (inp && acc?.country) { inp.value = acc.country; m?.querySelector('#btnRescanPreview')?.dispatchEvent(new Event('click')); }
    });
  });
  root.querySelector('#btnPatrolAll')?.addEventListener('click', async () => {
    const btn = root.querySelector<HTMLButtonElement>('#btnPatrolAll')!;
    setBusy(btn, true);
    const total = state.accounts.length;
    let healthy = 0, moved = 0, dead = 0, failed = 0, done = 0;
    for (const a of state.accounts) {
      try {
        const r = await api.patrol(a.file);
        state.patrolResults[a.file] = r.status;
        if (r.status === 'HEALTHY') healthy++;
        else if (r.status === 'DRIFTED') moved++;
        else dead++;
      } catch { state.patrolResults[a.file] = 'ERROR'; failed++; }
      done++;
      progressAction(done, total, 'Checking accounts…');
      render();
    }
    endAction();
    void loadPatrolExtras();
    const summary = `${healthy} healthy${moved ? ` · ${moved} drifted` : ''}${dead ? ` · ${dead} down` : ''}${failed ? ` · ${failed} failed` : ''}`;
    banner(`Patrol finished · ${summary}`, moved + dead + failed === 0 ? 'ok' : 'err');
    toast('Patrol finished', dead + failed + moved === 0 ? 'ok' : 'err');
    setBusy(root.querySelector<HTMLButtonElement>('#btnPatrolAll'), false);
  });
  root.querySelector('#btnAutoPatrolStart')?.addEventListener('click', async () => {
    const btn = root.querySelector<HTMLButtonElement>('#btnAutoPatrolStart')!;
    const minutes = Number((root.querySelector('#autoPatrolMinutes') as HTMLSelectElement)?.value || 30);
    setBusy(btn, true);
    try {
      state.autoPatrol = await api.startAutoPatrol(minutes);
      banner(`Auto-patrol running every ${minutes} min`, 'ok');
      toast(`Auto-patrol every ${minutes} min`, 'ok');
    } catch (err) { toast(String(err), 'err'); }
    setBusy(btn, false);
    render();
  });
  root.querySelector('#btnAutoPatrolStop')?.addEventListener('click', async () => {
    const btn = root.querySelector<HTMLButtonElement>('#btnAutoPatrolStop')!;
    setBusy(btn, true);
    try {
      state.autoPatrol = await api.stopAutoPatrol();
      banner('Auto-patrol stopped', 'info');
      toast('Auto-patrol stopped', 'ok');
    } catch (err) { toast(String(err), 'err'); }
    setBusy(btn, false);
    render();
  });
}

async function loadPatrolExtras(): Promise<void> {
  try {
    state.autoPatrol = await api.autoPatrolStatus();
    state.patrolHistory = await api.history(50);
  } catch { /* ignore */ }
  if (state.page === 'patrol') render();
}

// ---------- settings view ----------

function settingsView(): string {
  const dirs = state.dataDirs;
  return `
    <div class="page-head"><div><h2>Settings</h2><p>Local paths and about.</p></div></div>
    <div class="card">
      <div class="card-title">${icon('info', 15)} Data
        <button class="btn btn--sm" id="btnOpenData" style="margin-left:auto">${icon('external', 13)} Open folder</button>
      </div>
      <div class="ledger">
        <div class="ledger-row"><span class="ledger-k">Creds dir</span><span class="ledger-v">${esc(dirs?.creds || '~/.ur/creds-*.json')}</span></div>
        <div class="ledger-row"><span class="ledger-k">Registry</span><span class="ledger-v">${esc(dirs?.registry || '~/.loomway/used.json')}</span></div>
        <div class="ledger-row"><span class="ledger-k">History</span><span class="ledger-v">${esc(dirs?.history || '~/.loomway/history.jsonl')}</span></div>
      </div>
      <p class="hint" style="margin-top:10px">One creds file per account. Keys stay on this machine.</p>
    </div>
    <div class="card" style="margin-top:14px">
      <div class="card-title">${icon('download', 15)} Backup
        <button class="btn btn--sm btn--go" id="btnExportBundle" style="margin-left:auto">${icon('download', 13)} Export bundle</button>
      </div>
      <p class="hint">A zip with every creds file, optional projects_state.json and cf_tokens.json. Written to the exports folder.</p>
      <div class="page-actions" style="margin-top:8px">
        <label class="check"><input type="checkbox" id="exportState" checked> include relays state</label>
        <label class="check"><input type="checkbox" id="exportTokens" checked> include Cloudflare tokens</label>
      </div>
      <div id="exportResult" style="margin-top:8px"></div>
    </div>
    <div class="card" style="margin-top:14px">
      <div class="card-title">${icon('shield', 15)} Security</div>
      <p class="hint">URnetwork keys and relay state stay in files under your home folder (mode 600 on Unix). Cloudflare tokens are only saved when you import or export a bundle, in ~/.ur/cf_tokens.json.</p>
    </div>`;
}

function bindSettings(): void {
  root.querySelector('#btnOpenData')?.addEventListener('click', async () => {
    try {
      const err = await api.openDataDir();
      if (err) toast(err, 'err');
    } catch (e) { toast(String(e), 'err'); }
  });
  root.querySelector('#btnExportBundle')?.addEventListener('click', async () => {
    const btn = root.querySelector('#btnExportBundle') as HTMLButtonElement;
    const out = root.querySelector('#exportResult') as HTMLElement;
    const st = (root.querySelector('#exportState') as HTMLInputElement)?.checked ?? true;
    const tk = (root.querySelector('#exportTokens') as HTMLInputElement)?.checked ?? true;
    setBusy(btn, true);
    out.innerHTML = `<p class="busyline"><i></i>Writing bundle…</p>`;
    try {
      const res = await api.exportCreds(st, tk);
      if (res.error) {
        out.innerHTML = `<p class="note note--err">${esc(res.error)}</p>`;
      } else {
        out.innerHTML = `<p class="note note--ok">${res.files} files written<div class="small mono">${esc(res.path || '')}</div></p>
          <div class="page-actions" style="margin-top:6px"><button class="btn btn--sm" id="btnOpenExport">${icon('external', 13)} Open folder</button></div>`;
        out.querySelector('#btnOpenExport')?.addEventListener('click', () => {
          void api.openPath((res.path || '').replace(/[\\/][^\\/]+$/, ''));
        });
        toast(`Bundle written (${res.files} files)`, 'ok');
      }
    } catch (e) {
      out.innerHTML = `<p class="note note--err">${esc(String(e))}</p>`;
    }
    setBusy(btn, false);
  });
}

// ---------- import bundle modal ----------

function openImportBundle(): void {
  const m = h(`<div class="overlay">
    <div class="modal">
      <div class="modal-head"><h3>${icon('upload', 16)} Import bundle</h3>
        <button class="btn btn--icon btn--ghost" data-close>${icon('x', 15)}</button></div>
      <p class="note">A <span class="mono">.zip</span> from Export bundle (creds files, optional projects_state.json and cf_tokens.json) or a single JSON file.</p>
      <label class="check"><input type="checkbox" id="importReplace"> replace existing files with the same name</label>
      <div class="page-actions" style="margin-top:12px">
        <button class="btn btn--go" id="btnImportPick">${icon('upload', 14)} Choose file…</button>
      </div>
      <div id="importResult" style="margin-top:10px"></div>
    </div>
  </div>`);
  document.body.appendChild(m);
  m.addEventListener('click', (e) => { if (e.target === m) m.remove(); });
  m.querySelector('[data-close]')!.addEventListener('click', () => m.remove());
  const btn = m.querySelector('#btnImportPick') as HTMLButtonElement;
  const out = m.querySelector('#importResult') as HTMLElement;
  btn.addEventListener('click', async () => {
    const replace = (m.querySelector('#importReplace') as HTMLInputElement).checked;
    setBusy(btn, true);
    out.innerHTML = `<p class="busyline"><i></i>Opening file…</p>`;
    try {
      const res = await api.importCredsFile(replace);
      if (res.error === 'cancelled') {
        out.innerHTML = '';
      } else if (res.error) {
        out.innerHTML = `<p class="note note--err">${esc(res.error)}</p>`;
      } else {
        const errs = (res.errors || []).map((x) => `<div class="small dim">${esc(x)}</div>`).join('');
        out.innerHTML = `<p class="note ${res.added || res.relays || res.tokens ? 'note--ok' : 'note--warn'}">
          Accounts added <b>${res.added}</b> · skipped <b>${res.skipped}</b> · failed <b>${res.failed}</b>
          ${res.relays ? `<br>Relays <b>${res.relays}</b>` : ''}${res.tokens ? `<br>Cloudflare tokens <b>${res.tokens}</b>` : ''}</p>${errs}`;
        if (res.added || res.relays) {
          toast(`Imported ${res.added} accounts${res.relays ? `, ${res.relays} relays` : ''}`, 'ok');
          await refreshAccounts();
        }
      }
    } catch (e) {
      out.innerHTML = `<p class="note note--err">${esc(String(e))}</p>`;
    }
    setBusy(btn, false);
  });
}

async function loadDataDirs(): Promise<void> {
  try {
    state.dataDirs = await api.dataDirs();
    if (state.page === 'settings') render();
  } catch { /* ignore */ }
}

// ---------- relays view ----------

async function loadRelays(): Promise<void> {
  try {
    state.relays = await api.listRelays();
  } catch (err) { toast(String(err), 'err'); }
  render();
}

function relaysView(): string {
  const rows = state.relays.map((r) => `<tr>
      <td><strong>${esc(r.project)}</strong></td>
      <td class="mono">${esc(r.host)}</td>
      <td class="mono">${esc(r.exit_ip || '-')}</td>
      <td class="mono">${esc(r.country || '-')}</td>
      <td>${r.tier ? `<span class="tier tier--${esc(r.tier)}">${esc(r.tier)}</span>` : '<span class="dim">-</span>'}</td>
      <td><div class="row-actions">
        <button class="btn btn--sm" data-copy-vless="${esc(r.project)}">${icon('copy', 13)} VLESS</button>
        <button class="btn btn--sm" data-copy-sub="${esc(r.project)}">${icon('link', 13)} sub</button>
      </div></td>
    </tr>`).join('');
  const table = state.relays.length
    ? `<div class="table-wrap"><table class="table">
        <thead><tr><th>Project</th><th>Host</th><th>Exit IP</th><th>Country</th><th>Tier</th><th></th></tr></thead>
        <tbody>${rows}</tbody></table></div>`
    : `<div class="table-wrap"><div class="empty">${icon('link', 28)}<div>No relays recorded.</div>
        <div class="hint">Deploy one from the Deploy page; the list comes from projects_state.json on this machine.</div></div></div>`;
  return `
    <div class="page-head">
      <div><h2>Relays</h2><p>Copy a node’s VLESS URI or subscription, or export the whole list.</p></div>
      <div class="page-actions">
        <button class="btn" id="btnReloadRelays">${icon('refresh', 15)} Reload</button>
        <button class="btn" data-export="vless">${icon('copy', 15)} All VLESS</button>
        <button class="btn" data-export="clash">${icon('copy', 15)} Clash</button>
        <button class="btn" data-export="singbox">${icon('copy', 15)} sing-box</button>
        <button class="btn" data-export="base64">${icon('copy', 15)} base64</button>
      </div>
    </div>
    ${table}`;
}

function vlessFor(r: Relay): string {
  return `vless://${r.uuid}@${r.host}:443?encryption=none&security=tls&sni=${r.host}&fp=chrome&type=ws&host=${r.host}&path=%2F%3Fed%3D2048#LW-${r.project.toUpperCase()}${r.exit_ip ? '-' + r.exit_ip : ''}`;
}

function bindRelays(): void {
  root.querySelector('#btnReloadRelays')?.addEventListener('click', async () => {
    const btn = root.querySelector<HTMLButtonElement>('#btnReloadRelays');
    setBusy(btn, true);
    await loadRelays();
    setBusy(root.querySelector<HTMLButtonElement>('#btnReloadRelays'), false);
  });
  root.querySelectorAll<HTMLElement>('[data-copy-vless]').forEach((b) => b.addEventListener('click', () => {
    const r = state.relays.find((x) => x.project === b.dataset.copyVless);
    if (r) void copyText(vlessFor(r));
  }));
  root.querySelectorAll<HTMLElement>('[data-copy-sub]').forEach((b) => b.addEventListener('click', () => {
    const r = state.relays.find((x) => x.project === b.dataset.copySub);
    if (r) void copyText(`https://${r.host}/sub?token=${r.uuid}`);
  }));
  root.querySelectorAll<HTMLElement>('[data-export]').forEach((b) => b.addEventListener('click', async () => {
    setBusy(b, true);
    try {
      const content = await api.exportAll(b.dataset.export as ExportFormat);
      void copyText(content);
    } catch (err) { toast(String(err), 'err'); }
    setBusy(b, false);
  }));
}

// ---------- connect view (desktop only) ----------

interface ConnectState {
  nodes: ConnectNode[];
  status: ConnectStatus;
  mode: 'tun' | 'mixed';
  nodeIdx: number;
  dns: string;
}

const conn: ConnectState = { nodes: [], status: { connected: false }, mode: 'tun', nodeIdx: 0, dns: '' };

async function refreshConnect(): Promise<void> {
  try {
    conn.nodes = await api.listConnectNodes();
    conn.status = await api.connectStatus();
  } catch (err) { toast(String(err), 'err'); }
  render();
}

function connectView(): string {
  const st = conn.status;
  const nodes = conn.nodes;
  const node = nodes[conn.nodeIdx];
  const fmtBytes = (n?: number) => {
    const v = n || 0;
    if (v < 1024) return v + ' B';
    if (v < 1048576) return (v / 1024).toFixed(1) + ' KB';
    if (v < 1073741824) return (v / 1048576).toFixed(1) + ' MB';
    return (v / 1073741824).toFixed(2) + ' GB';
  };
  const statsRow = st.connected
    ? `<div class="pool-grid" style="margin-top:12px">
         <div class="pool-cell"><div class="k">Upload</div><div class="v">${esc(fmtBytes(st.upload_bytes))}<div class="small dim">${esc(fmtBytes(st.up_rate))}/s</div></div></div>
         <div class="pool-cell"><div class="k">Download</div><div class="v">${esc(fmtBytes(st.download_bytes))}<div class="small dim">${esc(fmtBytes(st.down_rate))}/s</div></div></div>
         <div class="pool-cell"><div class="k">Health</div><div class="v ${st.healthy ? 'v--good' : 'v--bad'}">${st.healthy ? 'ok' : 'down'}</div></div>
         <div class="pool-cell"><div class="k">Reconnects</div><div class="v">${st.reconnects || 0}</div></div>
       </div>
       <div class="page-actions" style="margin-top:8px"><button class="btn btn--sm" id="btnResetStats">${icon('refresh', 13)} Reset counters</button></div>`
    : '';
  const statusCard = st.connected
    ? `<div class="note note--ok" style="display:flex;align-items:center;gap:10px">
         <span class="status-dot status-dot--up"></span>
         <div><strong>Connected</strong>${st.label ? ' · ' + esc(st.label) : ''}
         <div class="small dim">${st.mode === 'tun' ? 'TUN interface ' + esc(st.interface || '') : 'proxy ' + esc(st.mixed_addr || '')}
         · up ${esc(st.uptime || '0s')}${st.host ? ' · ' + esc(st.host) : ''}</div></div>
       </div>${statsRow}`
    : st.error
      ? `<div class="note note--err">${icon('alert', 14)} ${esc(st.error)}${/permit|permission|access denied/i.test(st.error) ? `<div class="small" style="margin-top:6px">TUN needs admin rights. Run Loomway as administrator, or switch to Proxy (SOCKS/HTTP) mode.</div>` : ''}</div>`
      : `<div class="note">${icon('info', 14)} Not connected.</div>`;
  const nodeOptions = nodes.map((n, i) => `<option value="${i}"${i === conn.nodeIdx ? ' selected' : ''}>${esc(n.label)}${n.exit_ip ? ' · ' + esc(n.exit_ip) : ''}</option>`).join('');
  const modeBtns = `
    <div class="page-actions">
      <button class="btn btn--sm${conn.mode === 'tun' ? ' btn--go' : ''}" id="btnModeTun" type="button">${icon('shield', 13)} VPN (TUN)</button>
      <button class="btn btn--sm${conn.mode === 'mixed' ? ' btn--go' : ''}" id="btnModeMixed" type="button">${icon('link', 13)} Proxy (SOCKS/HTTP)</button>
    </div>`;
  return `
    <div class="page-head">
      <div><h2>Connect</h2><p>Route this computer through a pinned relay using the embedded sing-box core.</p></div>
      <div class="page-actions"><button class="btn" id="btnConnectRefresh">${icon('refresh', 15)} Refresh</button></div>
    </div>
    <div class="card">
      <div class="card-title">${icon('wifi', 15)} Tunnel</div>
      <div class="cols-2">
        <div class="field"><label>Relay</label>
          <select id="connectNode">${nodeOptions || '<option value="0">no relays</option>'}</select>
        </div>
        <div class="field"><label>Mode</label><div>${modeBtns}</div>
          <div class="hint">${conn.mode === 'tun' ? 'TUN needs admin/root to create the interface.' : 'Mixed proxy on 127.0.0.1:2080, no admin rights needed.'}</div>
        </div>
      </div>
      <div class="cols-2">
        <div class="field"><label>DNS</label>
          <select id="connectDns">
            <option value=""${conn.dns === '' ? ' selected' : ''}>Auto (DoH via relay on TUN)</option>
            <option value="cloudflare"${conn.dns === 'cloudflare' ? ' selected' : ''}>Cloudflare · 1.1.1.1 over proxy</option>
            <option value="google"${conn.dns === 'google' ? ' selected' : ''}>Google · 8.8.8.8 over proxy</option>
            <option value="system"${conn.dns === 'system' ? ' selected' : ''}>System resolver</option>
          </select>
          <div class="hint">${conn.mode === 'tun' ? 'TUN hijacks the OS resolver to this DNS.' : 'Proxy mode: clients resolve DNS themselves.'}</div>
        </div>
        <div class="field"><label>&nbsp;</label>
          <div class="hint" style="margin-top:0">${st.dns ? 'Active: ' + esc(st.dns) : ''}</div>
        </div>
      </div>
      <div class="page-actions" style="margin-top:6px">
        <button class="btn btn--go" id="btnConnectGo" ${(!node || st.connected) ? 'disabled' : ''}>${icon('power', 15)} Connect</button>
        <button class="btn btn--danger" id="btnConnectStop" ${st.connected ? '' : 'disabled'}>${icon('x', 15)} Disconnect</button>
        ${st.connected && st.mixed_addr ? `<button class="btn" id="btnCopyMixed">${icon('copy', 15)} Copy proxy</button>` : ''}
        <button class="btn btn--sm${st.auto_reconnect ? ' btn--go' : ''}" id="btnAutoReconnect">${icon('activity', 13)} Auto-reconnect ${st.auto_reconnect ? 'on' : 'off'}</button>
      </div>
    </div>
    <div class="card" style="margin-top:14px">${statusCard}</div>`;
}

function bindConnect(): void {
  root.querySelector('#btnConnectRefresh')?.addEventListener('click', async () => {
    const btn = root.querySelector<HTMLButtonElement>('#btnConnectRefresh');
    setBusy(btn, true);
    await refreshConnect();
    setBusy(root.querySelector<HTMLButtonElement>('#btnConnectRefresh'), false);
  });
  root.querySelector('#btnModeTun')?.addEventListener('click', () => { conn.mode = 'tun'; render(); });
  root.querySelector('#btnModeMixed')?.addEventListener('click', () => { conn.mode = 'mixed'; render(); });
  const sel = root.querySelector<HTMLSelectElement>('#connectNode');
  sel?.addEventListener('change', () => { conn.nodeIdx = Number(sel.value) || 0; render(); });
  const dnsSel = root.querySelector<HTMLSelectElement>('#connectDns');
  dnsSel?.addEventListener('change', () => { conn.dns = dnsSel.value; });
  root.querySelector('#btnConnectGo')?.addEventListener('click', async () => {
    const n = conn.nodes[conn.nodeIdx];
    if (!n) { toast('No relays to connect to', 'err'); return; }
    const goBtn = root.querySelector<HTMLButtonElement>('#btnConnectGo');
    setBusy(goBtn, true);
    beginAction('Starting tunnel…');
    try {
      const st = await api.connect({ host: n.host, uuid: n.uuid, path: n.path, label: n.label, mode: conn.mode, dns: conn.dns || undefined });
      conn.status = st;
      if (st.connected) {
        const where = st.mixed_addr ? ' · ' + st.mixed_addr : st.interface ? ' · ' + st.interface : '';
        toast(`Connected${where}`, 'ok');
        banner(`Connected${n.label ? ' · ' + n.label : ''}${where}`, 'ok');
      } else {
        toast(st.error || 'Connect failed', 'err');
        banner(st.error || 'Connect failed', 'err');
      }
    } catch (err) { toast(String(err), 'err'); banner(String(err), 'err'); }
    endAction();
    render();
  });
  root.querySelector('#btnCopyMixed')?.addEventListener('click', () => { if (conn.status.mixed_addr) void copyText('http://' + conn.status.mixed_addr); });
  root.querySelector('#btnResetStats')?.addEventListener('click', async () => {
    const btn = root.querySelector<HTMLButtonElement>('#btnResetStats');
    setBusy(btn, true);
    try {
      conn.status = await api.resetConnectStats();
      toast('Counters reset', 'ok');
    } catch (err) { toast(String(err), 'err'); }
    setBusy(btn, false);
    render();
  });
  root.querySelector('#btnAutoReconnect')?.addEventListener('click', async () => {
    const btn = root.querySelector<HTMLButtonElement>('#btnAutoReconnect');
    setBusy(btn, true);
    try {
      conn.status = await api.setAutoReconnect(!conn.status.auto_reconnect);
      toast(`Auto-reconnect ${conn.status.auto_reconnect ? 'enabled' : 'disabled'}`, 'ok');
    } catch (err) { toast(String(err), 'err'); }
    setBusy(btn, false);
    render();
  });
  root.querySelector('#btnConnectStop')?.addEventListener('click', async () => {
    const btn = root.querySelector<HTMLButtonElement>('#btnConnectStop');
    setBusy(btn, true);
    beginAction('Disconnecting…');
    try {
      conn.status = await api.disconnect();
      banner('Disconnected', 'info');
      toast('Disconnected', 'ok');
    } catch (err) { toast(String(err), 'err'); }
    endAction();
    setBusy(btn, false);
    render();
  });
}

// Poll the tunnel status while connected, so uptime/state stays fresh.
setInterval(async () => {
  if (state.page !== 'connect' || !conn.status.connected) return;
  try {
    const st = await api.connectStatus();
    if (st.connected !== conn.status.connected || st.uptime !== conn.status.uptime) {
      conn.status = st;
      if (state.page === 'connect') render();
    }
  } catch { /* ignore */ }
}, 5000);

// ---------- boot ----------

async function boot(): Promise<void> {
  await refreshAccounts();
  if (state.accounts.length) state.selectedAccount = state.accounts[0].file;
  render();
}

void boot();

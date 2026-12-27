// Mirrors the Go structs bound by Wails.

export interface AccountRow {
  label: string;
  file: string;
  country: string;
  exit_ip: string;
  tier: string;
  isp: string;
  status: string;
}

export interface AddKeysResult {
  added: number;
  failed: string[];
  total: number;
  dir?: string;
  error?: string;
  failures?: string[];
}

export interface ValidateResult {
  ok: boolean;
  clients: number;
  error?: string;
}

export interface CountryInfo {
  code: string;
  name: string;
  count: number;
}

export interface Provider {
  client_id: string;
  tier: number;
  estimated_bytes_per_second: number;
  location: Record<string, unknown>;
  source_city?: string;
}

export interface CountryProviders {
  country: string;
  locations: Array<Record<string, unknown>>;
  providers: Provider[];
}

export interface GateResult {
  ok: boolean;
  fraud_score?: number;
  is_proxy?: boolean;
  is_residential?: boolean;
  is_broadcast?: boolean;
  ip?: string;
  country_code?: string;
  isp?: string;
  blacklist_hits?: string[];
  note?: string;
}

export interface Screen {
  verdict: string;
  exit_ip?: string;
  tier?: string | null;
  tier_rank?: number | null;
  egress_tests?: string[];
  ip_api?: Record<string, unknown>;
  ippure?: GateResult;
  scamalytics?: GateResult;
  ip2location?: GateResult;
}

export interface Winner {
  provider_client_id: string;
  proxy_client_id: string;
  country: string;
  proxy_host: string;
  http_proxy_port: number;
  https_proxy_port: number;
  auth_token: string;
  bound_at: string;
  exit_ip: string;
  tier?: string | null;
  screen?: Screen;
}

export interface BindResult {
  ok: boolean;
  winner?: Winner;
  error?: string;
  tried: number;
}

export interface PatrolResult {
  status: string;
  observed_ip?: string;
  winner_ip?: string;
}

export interface TokenInfo {
  ok: boolean;
  token_status: string;
  accounts: Array<{ id: string; name: string }>;
  default_account_id: string;
  has_dns_permission: boolean;
  zones: Array<{ id: string; name: string; status: string }>;
  existing_projects_count: number;
}

export interface DeployOptions {
  token: string;
  account_id: string;
  project_name: string;
  creds_file: string;
  custom_domain: string;
  node_prefix: string;
  fingerprint: string;
  ws_path: string;
  admin_password: string;
  uuid: string;
}

export interface DeployResultUI {
  ok: boolean;
  error?: string;
  project_name?: string;
  pages_host?: string;
  active_host?: string;
  uuid?: string;
  admin_password?: string;
  vless?: string;
  sub_url?: string;
  custom_domain_result?: unknown;
}

export interface Attempt {
  provider_id: string;
  city?: string;
  exit_ip?: string;
  verdict: string;
  tier?: string;
  isp?: string;
  ippure?: number;
  scamalytics?: number;
  used_ip?: boolean;
  skip?: string;
  note?: string;
  millis?: number;
}

export interface Candidate {
  provider_id: string;
  city?: string;
  exit_ip?: string;
  isp?: string;
  tier?: string;
  ippure?: number;
  scamalytics?: number;
  verdict: string;
  skip?: string;
  note?: string;
  millis?: number;
}

export interface ScanResponse {
  candidates: Candidate[];
  tried: number;
  filtered?: number;
  error?: string;
  hosted?: boolean;
}

export interface RescanProgress {
  file: string;
  index: number;
  total: number;
  step: string;
  text?: string;
  city?: string;
  exit_ip?: string;
  verdict?: string;
  elapsed_ms?: number;
}

export interface BindResponse {
  ok: boolean;
  winner?: Winner;
  error?: string;
  tried: number;
  attempts: Attempt[];
}

export interface PoolStats {
  country: string;
  total: number;
  fresh: number;
  used: number;
  cities: number;
  city_counts: Record<string, number>;
  top: Provider[];
}

export interface Relay {
  project: string;
  host: string;
  uuid: string;
  exit_ip?: string;
  tier?: string;
  country?: string;
  account_id?: string;
  kv?: string;
}

export type ExportFormat = 'vless' | 'clash' | 'singbox' | 'base64';

export interface ConnectNode {
  label: string;
  host: string;
  uuid: string;
  path: string;
  country?: string;
  tier?: string;
  exit_ip?: string;
}

export interface ConnectRequest {
  host: string;
  uuid: string;
  path?: string;
  fingerprint?: string;
  label?: string;
  mode?: 'tun' | 'mixed';
  mixed_port?: number;
  tun_name?: string;
  mtu?: number;
  dns?: string;
}

export interface ConnectStatus {
  connected: boolean;
  mode?: string;
  host?: string;
  label?: string;
  started_at?: string;
  uptime?: string;
  mixed_addr?: string;
  interface?: string;
  error?: string;
  upload_bytes?: number;
  download_bytes?: number;
  up_rate?: number;
  down_rate?: number;
  auto_reconnect?: boolean;
  reconnects?: number;
  healthy?: boolean;
  last_check?: string;
  dns?: string;
}

export interface AutoPatrolState {
  running: boolean;
  interval_min: number;
  last_run?: string;
  next_run?: string;
  checked: number;
  rebound: number;
  last_status?: string;
}

export interface HistoryEntry {
  time: string;
  account: string;
  kind: string;
  status: string;
  exit_ip?: string;
  prev_ip?: string;
  observed?: string;
  tier?: string;
  note?: string;
}

export interface ImportCounts {
  added: number;
  skipped: number;
  failed: number;
  relays: number;
  tokens: number;
  dir: string;
  errors: string[];
  error?: string;
}

export interface ExportResult {
  path?: string;
  files: number;
  error?: string;
}

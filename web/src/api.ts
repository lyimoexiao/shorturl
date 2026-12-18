import axios from 'axios'

export const api = axios.create({ baseURL: '/api', withCredentials: true })

export interface User {
  id: number
  username: string
  role: string
  active: boolean
  created_at: string
}

export interface Rule {
  type: 'geo' | 'ua' | 'ref' | 'plugin'
  mode?: 'allow' | 'deny'
  pattern?: string
  country_code?: string
  plugin_id?: string
  config?: Record<string, unknown>
  target_url?: string
  priority?: number
}

export type RoutingMode = 'single' | 'round_robin' | 'failover'

export interface RedirectTarget {
  type?: 'url' | 'plugin'
  url?: string
  plugin_id?: string
  config?: Record<string, unknown>
  weight?: number
}

export interface Link {
  id: number
  code: string
  domain: string
  short_url: string
  destination_url: string
  routing_mode: RoutingMode
  targets: RedirectTarget[]
  probe_enabled: boolean
  probe_interval_seconds: number
  probe_status_codes: number[]
  cache_ttl_seconds: number
  owner_id: number
  active: boolean
  created_at: string
  expires_at?: string
  rules: Rule[]
}

export type ClientIPSource = 'auto' | 'remote' | 'cf_connecting_ip' | 'x_real_ip' | 'x_forwarded_for' | 'custom'

export interface SystemSettings {
  server_url: string
  cache_ttl_seconds: number
  cache_max_entries: number
  cleanup_interval_hours: number
  default_probe_interval_seconds: number
  probe_timeout_ms: number
  default_probe_status_codes: number[]
  default_code_length: number
  password_min_length: number
  access_log_enabled: boolean
  access_log_sample_rate: number
  client_ip_source: ClientIPSource
  client_ip_header: string
  session_sliding_ttl: boolean
  stats_top_links_limit: number
  session_ttl_hours: number
  access_retention_days: number
  audit_retention_days: number
}

export interface APIKey {
  id: number
  name: string
  prefix: string
  created_at: string
  last_used_at?: string
  revoked_at?: string
}

export interface Session {
  id: string
  user_id: number
  username: string
  role: string
  ip?: string
  user_agent?: string
  created_at: string
  expires_at: string
  current: boolean
}

export interface Passkey {
  id: number
  name: string
  sign_count: number
  aaguid?: string
  backup_eligible: boolean
  backup_state: boolean
  created_at: string
  last_used_at?: string
}

export interface AccessLog {
  id: number
  link_id: number
  code: string
  domain?: string
  status: number
  target_url?: string
  ip?: string
  country_code?: string
  country_name?: string
  province?: string
  city?: string
  county?: string
  user_agent?: string
  referer?: string
  user_id?: number
  created_at: string
}

export interface IPAttribution {
  ip: string
  country_code?: string
  country_name?: string
  province?: string
  city?: string
  county?: string
  asn?: number
  asn_organization?: string
  isp?: string
}

export interface AccessLogFilters {
  code?: string
  status?: number
  ip?: string
  country_code?: string
  province?: string
  city?: string
  county?: string
  user_agent?: string
  referer?: string
  start_time?: string
  end_time?: string
}

export interface AuditLog {
  id: number
  user_id?: number
  username?: string
  action: string
  resource_type: string
  resource_id?: string
  detail_json?: string
  ip?: string
  created_at: string
}

export interface AuditLogFilters {
  user_id?: number
  action?: string
  resource_type?: string
  resource_id?: string
  ip?: string
  start_time?: string
  end_time?: string
}

export interface PaginatedResponse<T> {
  items: T[]
  total: number
  page: number
  page_size: number
}

export interface CacheEntryStatus {
  key: string
  expires_at: string
  ttl_remaining_seconds: number
}

export interface CacheStatus {
  ttl_seconds: number
  max_entries: number
  entries: number
  hits: number
  misses: number
  sets: number
  deletes: number
  expired: number
  evictions: number
  hit_rate: number
  keys: CacheEntryStatus[]
}

export interface ClearCacheResult {
  status: string
  cleared: number
}

export interface ClearLogsResult {
  status: string
  deleted: number
}

export interface PluginFieldOption {
  label: string
  value: string
}

export interface PluginField {
  key: string
  label: string
  type: 'string' | 'number' | 'integer' | 'boolean' | 'select' | 'list'
  format?: string
  required?: boolean
  default?: string | number | boolean | null | Array<Record<string, unknown>>
  description?: string
  placeholder?: string
  min?: number
  max?: number
  pattern?: string
  options?: PluginFieldOption[]
  secret?: boolean
  rows?: number
  item_fields?: PluginField[]
  item_key_field?: string
  min_items?: number
  max_items?: number
}

export interface PluginLimits {
  timeout_ms: number
  memory_mb: number
  max_http_response_bytes?: number
  max_var_bytes?: number
}

export interface PluginView {
  id: string
  name: string
  version: string
  api_version: string
  description?: string
  runtime: string
  extensions: string[]
  permissions: string[]
  allowed_host_fields?: string[]
  allow_private_network_field?: string
  config_fields: PluginField[]
  target_fields: PluginField[]
  secret_fields: string[]
  secret_configured: Record<string, boolean>
  limits: PluginLimits
  config: Record<string, unknown>
  member_usable: boolean
  enabled: boolean
  status: string
  last_error?: string
  tested_at?: string
  installed_at: string
  updated_at: string
  config_revision: number
}

export interface AvailablePlugin {
  id: string
  name: string
  version: string
  description?: string
  extensions: string[]
  target_fields: PluginField[]
  rule_fields: PluginField[]
}

export interface PluginTestStep {
  name: string
  ok: boolean
  message?: string
  duration_ms: number
}

export interface PluginTestResult {
  ok: boolean
  steps: PluginTestStep[]
  tested_at?: string
}

export interface PluginPage {
  plugin_id: string
  plugin_name: string
  key: string
  title: string
  route: string
  menu: boolean
  description?: string
  frame_url: string
}

export interface BrowseRequest {
  source?: string
  path?: string
  page?: number
  page_size?: number
}

export interface BrowseSource {
  id: string
  label: string
}

export interface BrowseEntry {
  name: string
  path: string
  is_dir: boolean
  selectable: boolean
  size?: number
  modified?: string
}

export interface BrowseResult {
  sources: BrowseSource[]
  source: string
  path: string
  parent?: string
  entries: BrowseEntry[]
  total: number
  page: number
  page_size: number
}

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
  type: 'geo' | 'ua' | 'ref'
  mode?: 'allow' | 'deny'
  pattern?: string
  country_code?: string
  target_url?: string
  priority?: number
}

export type RoutingMode = 'single' | 'round_robin' | 'failover'

export interface RedirectTarget {
  url: string
  weight?: number
}

export interface Link {
  id: number
  code: string
  short_url: string
  destination_url: string
  routing_mode: RoutingMode
  targets: RedirectTarget[]
  probe_enabled: boolean
  probe_interval_seconds: number
  probe_status_codes: number[]
  owner_id: number
  active: boolean
  created_at: string
  expires_at?: string
  rules: Rule[]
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

export interface AccessLog {
  id: number
  link_id: number
  code: string
  status: number
  target_url?: string
  ip?: string
  country_code?: string
  user_agent?: string
  referer?: string
  user_id?: number
  created_at: string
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

export interface CacheEntryStatus {
  key: string
  expires_at: string
  ttl_remaining_seconds: number
}

export interface CacheStatus {
  ttl_seconds: number
  entries: number
  hits: number
  misses: number
  sets: number
  deletes: number
  expired: number
  hit_rate: number
  keys: CacheEntryStatus[]
}

export interface ClearCacheResult {
  status: string
  cleared: number
}

import { reactive, ref } from 'vue'
import { defineStore } from 'pinia'
import { api, type APIKey, type ClientIPSource, type Link, type SystemSettings, type User } from '../api'

const clientIPSources: ClientIPSource[] = ['auto', 'remote', 'cf_connecting_ip', 'x_real_ip', 'x_forwarded_for', 'custom']

export function defaultSystemSettings(): SystemSettings {
  return {
    server_url: '',
    cache_ttl_seconds: 300,
    cache_max_entries: 10000,
    cleanup_interval_hours: 6,
    default_probe_interval_seconds: 30,
    probe_timeout_ms: 2000,
    default_probe_status_codes: [],
    default_code_length: 7,
    password_min_length: 8,
    access_log_enabled: true,
    access_log_sample_rate: 100,
    client_ip_source: 'auto',
    client_ip_header: '',
    session_sliding_ttl: false,
    stats_top_links_limit: 10,
    session_ttl_hours: 24,
    access_retention_days: 90,
    audit_retention_days: 365
  }
}

function parseNumber(value: string | undefined, fallback: number) {
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : fallback
}

function parseBoolean(value: string | undefined, fallback: boolean) {
  if (value === 'true') return true
  if (value === 'false') return false
  return fallback
}

function parseStatusCodeList(value: string | undefined) {
  if (!value) return []
  const codes = value
    .split(',')
    .map(item => Number(item.trim()))
    .filter(code => Number.isInteger(code) && code >= 100 && code <= 599)
  return [...new Set(codes)].sort((left, right) => left - right)
}

export function parseSystemSettings(raw: Record<string, string>): SystemSettings {
  const defaults = defaultSystemSettings()
  const clientIPSource = raw.client_ip_source as ClientIPSource
  return {
    server_url: raw.server_url ?? defaults.server_url,
    cache_ttl_seconds: parseNumber(raw.cache_ttl_seconds, defaults.cache_ttl_seconds),
    cache_max_entries: parseNumber(raw.cache_max_entries, defaults.cache_max_entries),
    cleanup_interval_hours: parseNumber(raw.cleanup_interval_hours, defaults.cleanup_interval_hours),
    default_probe_interval_seconds: parseNumber(raw.default_probe_interval_seconds, defaults.default_probe_interval_seconds),
    probe_timeout_ms: parseNumber(raw.probe_timeout_ms, defaults.probe_timeout_ms),
    default_probe_status_codes: parseStatusCodeList(raw.default_probe_status_codes),
    default_code_length: parseNumber(raw.default_code_length, defaults.default_code_length),
    password_min_length: parseNumber(raw.password_min_length, defaults.password_min_length),
    access_log_enabled: parseBoolean(raw.access_log_enabled, defaults.access_log_enabled),
    access_log_sample_rate: parseNumber(raw.access_log_sample_rate, defaults.access_log_sample_rate),
    client_ip_source: clientIPSources.includes(clientIPSource) ? clientIPSource : defaults.client_ip_source,
    client_ip_header: raw.client_ip_header ?? defaults.client_ip_header,
    session_sliding_ttl: parseBoolean(raw.session_sliding_ttl, defaults.session_sliding_ttl),
    stats_top_links_limit: parseNumber(raw.stats_top_links_limit, defaults.stats_top_links_limit),
    session_ttl_hours: parseNumber(raw.session_ttl_hours, defaults.session_ttl_hours),
    access_retention_days: parseNumber(raw.access_retention_days, defaults.access_retention_days),
    audit_retention_days: parseNumber(raw.audit_retention_days, defaults.audit_retention_days)
  }
}

export const useAdminStore = defineStore('admin', () => {
  const loading = ref(false)
  const links = ref<Link[]>([])
  const users = ref<User[]>([])
  const apiKeys = ref<APIKey[]>([])
  const stats = reactive({ total_visits: 0, unique_visitors: 0, top_links: [] as { code: string; count: number }[] })
  const settings = reactive<SystemSettings>(defaultSystemSettings())

  async function loadSettings() {
    const response = await api.get<Record<string, string>>('/settings')
    Object.assign(settings, parseSystemSettings(response.data))
  }

  async function loadAll(isAdmin: boolean) {
    loading.value = true
    try {
      const [linkResponse, statsResponse, keyResponse] = await Promise.all([
        api.get<Link[]>('/links'),
        api.get('/stats'),
        api.get<APIKey[]>('/api-keys')
      ])
      links.value = linkResponse.data
      Object.assign(stats, statsResponse.data)
      apiKeys.value = keyResponse.data
      if (isAdmin) {
        const [userResponse] = await Promise.all([
          api.get<User[]>('/users'),
          loadSettings()
        ])
        users.value = userResponse.data
      }
    } finally {
      loading.value = false
    }
  }

  async function refresh() {
    await loadAll(false)
  }

  return { loading, links, users, apiKeys, stats, settings, loadSettings, loadAll, refresh }
})

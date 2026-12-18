import { reactive, ref } from 'vue'
import { defineStore } from 'pinia'
import { api, type APIKey, type Link, type User } from '../api'

export const useAdminStore = defineStore('admin', () => {
  const loading = ref(false)
  const links = ref<Link[]>([])
  const users = ref<User[]>([])
  const apiKeys = ref<APIKey[]>([])
  const accessLogs = ref<Record<string, unknown>[]>([])
  const auditLogs = ref<Record<string, unknown>[]>([])
  const stats = reactive({ total_visits: 0, unique_visitors: 0, top_links: [] as { code: string; count: number }[] })
  const settings = reactive({ access_retention_days: 90, audit_retention_days: 365, session_ttl_hours: 24 })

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
        const [userResponse, settingsResponse] = await Promise.all([
          api.get<User[]>('/users'),
          api.get<Record<string, string>>('/settings')
        ])
        users.value = userResponse.data
        settings.access_retention_days = Number(settingsResponse.data.access_retention_days)
        settings.audit_retention_days = Number(settingsResponse.data.audit_retention_days)
        settings.session_ttl_hours = Number(settingsResponse.data.session_ttl_hours)
      }
      await loadAccessLogs()
    } finally {
      loading.value = false
    }
  }

  async function loadAccessLogs() {
    const response = await api.get<Record<string, unknown>[]>('/access-logs')
    accessLogs.value = response.data
  }

  async function loadAuditLogs() {
    const response = await api.get<Record<string, unknown>[]>('/audit-logs')
    auditLogs.value = response.data
  }

  async function refresh() {
    await loadAll(false)
  }

  return { loading, links, users, apiKeys, accessLogs, auditLogs, stats, settings, loadAll, loadAccessLogs, loadAuditLogs, refresh }
})

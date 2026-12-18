<script setup lang="ts">
import { Delete } from '@element-plus/icons-vue'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import { api, type ClearLogsResult, type ClientIPSource, type SystemSettings } from '../api'
import { useAdminStore } from '../stores/admin'

interface SettingsFormModel extends Omit<SystemSettings, 'default_probe_status_codes'> {
  default_probe_status_codes: Array<number | string>
}

const admin = useAdminStore()
const saving = ref(false)
const clearingAccessLogs = ref(false)
const clearingAuditLogs = ref(false)
const formRef = ref<FormInstance>()
const form = reactive<SettingsFormModel>(toFormModel(admin.settings))

const standardStatusCodeOptions = [
  { value: 200, label: '200 OK' },
  { value: 201, label: '201 Created' },
  { value: 202, label: '202 Accepted' },
  { value: 204, label: '204 No Content' },
  { value: 301, label: '301 Moved Permanently' },
  { value: 302, label: '302 Found' },
  { value: 303, label: '303 See Other' },
  { value: 307, label: '307 Temporary Redirect' },
  { value: 308, label: '308 Permanent Redirect' }
]
const clientIPSourceOptions: Array<{ value: ClientIPSource; label: string }> = [
  { value: 'auto', label: '自动识别（代理头优先）' },
  { value: 'cf_connecting_ip', label: 'Cloudflare · CF-Connecting-IP' },
  { value: 'x_real_ip', label: '反向代理 · X-Real-IP' },
  { value: 'x_forwarded_for', label: '反向代理 · X-Forwarded-For' },
  { value: 'custom', label: '自定义请求头' },
  { value: 'remote', label: '仅直连地址（不读取代理头）' }
]
const clientIPSourceDescriptions: Record<ClientIPSource, string> = {
  auto: '依次读取 CF-Connecting-IP、X-Real-IP、X-Forwarded-For 的第一项，不存在时回退到直连地址。',
  remote: '始终使用 TCP 直连地址，适用于服务直接暴露、没有可信反向代理的场景。',
  cf_connecting_ip: '仅信任 Cloudflare 注入的 CF-Connecting-IP 请求头。',
  x_real_ip: '仅信任反向代理注入的 X-Real-IP 请求头。',
  x_forwarded_for: '信任 X-Forwarded-For 的第一项，仅在可信反向代理之后使用。',
  custom: '读取自定义请求头的第一项作为客户端 IP。'
}
const headerNameChars = "!#$%&'*+-.^_`|~0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

function rangeRule(label: string, min: number, max: number) {
  return {
    validator: (_rule: unknown, value: unknown, callback: (error?: Error) => void) => {
      if (typeof value !== 'number' || !Number.isFinite(value)) {
        callback(new Error(`请输入${label}`))
        return
      }
      if (value < min || value > max) {
        callback(new Error(`${label}需在 ${min}-${max} 之间`))
        return
      }
      callback()
    },
    trigger: ['blur', 'change']
  }
}

function validateServerURL(_rule: unknown, value: string, callback: (error?: Error) => void) {
  const normalized = value?.trim() || ''
  if (!normalized) {
    callback()
    return
  }
  if (normalized.length > 512) {
    callback(new Error('外部访问地址不能超过 512 个字符'))
    return
  }
  try {
    const parsed = new URL(normalized)
    if (
      (parsed.protocol !== 'http:' && parsed.protocol !== 'https:')
      || !parsed.host
      || parsed.username
      || parsed.password
      || parsed.search
      || parsed.hash
    ) {
      callback(new Error('请输入不含查询参数、锚点或认证信息的 http/https 地址'))
      return
    }
    callback()
  } catch {
    callback(new Error('请输入有效的 http 或 https 地址'))
  }
}

function validateProbeStatusCodes(_rule: unknown, value: unknown, callback: (error?: Error) => void) {
  const codes = Array.isArray(value) ? value : []
  if (codes.length > 30) {
    callback(new Error('最多配置 30 个正常状态码'))
    return
  }
  const invalid = codes.some((code) => {
    const number = Number(String(code).trim())
    return !Number.isInteger(number) || number < 100 || number > 599
  })
  if (invalid) {
    callback(new Error('正常状态码必须是 100-599 的整数'))
    return
  }
  callback()
}

function validateClientIPHeader(_rule: unknown, value: string, callback: (error?: Error) => void) {
  const header = (value || '').trim()
  if (!header) {
    if (form.client_ip_source === 'custom') callback(new Error('请输入自定义客户端 IP 请求头'))
    else callback()
    return
  }
  if (!isValidHeaderName(header)) {
    callback(new Error('请求头名称需为合法 HTTP Header 名，且不超过 64 个字符'))
    return
  }
  callback()
}

function isValidHeaderName(value: string) {
  return value.length > 0 && value.length <= 64 && [...value].every(char => headerNameChars.includes(char))
}

const rules: FormRules = {
  server_url: [{ validator: validateServerURL, trigger: 'blur' }],
  default_code_length: [rangeRule('自动短码长度', 4, 16)],
  stats_top_links_limit: [rangeRule('热门短链数量', 5, 50)],
  cache_ttl_seconds: [rangeRule('默认缓存 TTL', 30, 86400)],
  cache_max_entries: [rangeRule('缓存最大条目数', 0, 1000000)],
  cleanup_interval_hours: [rangeRule('清理任务间隔', 1, 168)],
  default_probe_interval_seconds: [rangeRule('默认探测间隔', 1, 3600)],
  probe_timeout_ms: [rangeRule('探测超时时间', 500, 10000)],
  default_probe_status_codes: [{ validator: validateProbeStatusCodes, trigger: 'change' }],
  access_log_sample_rate: [rangeRule('访问记录采样率', 1, 100)],
  client_ip_source: [{ required: true, message: '请选择客户端 IP 来源', trigger: 'change' }],
  client_ip_header: [{ validator: validateClientIPHeader, trigger: ['blur', 'change'] }],
  session_ttl_hours: [rangeRule('登录会话时长', 1, 720)],
  password_min_length: [rangeRule('密码最小长度', 8, 64)],
  access_retention_days: [rangeRule('访问记录保留天数', 1, 3650)],
  audit_retention_days: [rangeRule('审计日志保留天数', 1, 3650)]
}

const statusCodeOptions = computed(() => {
  const extras = form.default_probe_status_codes
    .map(code => Number(String(code).trim()))
    .filter(code => Number.isInteger(code) && code >= 100 && code <= 599 && !standardStatusCodeOptions.some(option => option.value === code))
  return [
    ...standardStatusCodeOptions,
    ...Array.from(new Set(extras)).sort((left, right) => left - right).map(code => ({ value: code, label: String(code) }))
  ]
})
const clientIPDescription = computed(() => {
  if (form.client_ip_source === 'custom') {
    const header = form.client_ip_header.trim()
    return header
      ? `读取请求头 ${header} 的第一项作为客户端 IP，不存在时回退到直连地址。`
      : '填写自定义请求头名称后生效，多个值取第一项，不存在时回退到直连地址。'
  }
  return clientIPSourceDescriptions[form.client_ip_source] || ''
})

watch(
  () => admin.settings,
  value => {
    Object.assign(form, toFormModel(value))
  },
  { deep: true, immediate: true }
)

function toFormModel(settings: SystemSettings): SettingsFormModel {
  return {
    server_url: settings.server_url,
    cache_ttl_seconds: settings.cache_ttl_seconds,
    cache_max_entries: settings.cache_max_entries,
    cleanup_interval_hours: settings.cleanup_interval_hours,
    default_probe_interval_seconds: settings.default_probe_interval_seconds,
    probe_timeout_ms: settings.probe_timeout_ms,
    default_probe_status_codes: [...settings.default_probe_status_codes],
    default_code_length: settings.default_code_length,
    password_min_length: settings.password_min_length,
    access_log_enabled: settings.access_log_enabled,
    access_log_sample_rate: settings.access_log_sample_rate,
    client_ip_source: settings.client_ip_source,
    client_ip_header: settings.client_ip_header,
    session_sliding_ttl: settings.session_sliding_ttl,
    stats_top_links_limit: settings.stats_top_links_limit,
    session_ttl_hours: settings.session_ttl_hours,
    access_retention_days: settings.access_retention_days,
    audit_retention_days: settings.audit_retention_days
  }
}

function normalizedStatusCodeList() {
  const codes = form.default_probe_status_codes
    .map(code => Number(String(code).trim()))
    .filter(code => Number.isInteger(code) && code >= 100 && code <= 599)
  return Array.from(new Set(codes)).sort((left, right) => left - right)
}

function serializeSettings(): Record<string, string> {
  return {
    server_url: form.server_url.trim(),
    cache_ttl_seconds: String(form.cache_ttl_seconds),
    cache_max_entries: String(form.cache_max_entries),
    cleanup_interval_hours: String(form.cleanup_interval_hours),
    default_probe_interval_seconds: String(form.default_probe_interval_seconds),
    probe_timeout_ms: String(form.probe_timeout_ms),
    default_probe_status_codes: normalizedStatusCodeList().join(','),
    default_code_length: String(form.default_code_length),
    password_min_length: String(form.password_min_length),
    access_log_enabled: String(form.access_log_enabled),
    access_log_sample_rate: String(form.access_log_sample_rate),
    client_ip_source: form.client_ip_source,
    client_ip_header: form.client_ip_header.trim(),
    session_sliding_ttl: String(form.session_sliding_ttl),
    stats_top_links_limit: String(form.stats_top_links_limit),
    session_ttl_hours: String(form.session_ttl_hours),
    access_retention_days: String(form.access_retention_days),
    audit_retention_days: String(form.audit_retention_days)
  }
}

async function save() {
  if (!await formRef.value?.validate().catch(() => false)) return
  saving.value = true
  try {
    await api.put('/settings', serializeSettings())
    await admin.loadSettings()
    ElMessage.success('系统设置已保存并立即生效')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '保存设置失败')
  } finally {
    saving.value = false
  }
}

async function confirmClear(title: string, message: string) {
  try {
    await ElMessageBox.confirm(message, title, {
      type: 'warning',
      confirmButtonText: '清理',
      cancelButtonText: '取消'
    })
  } catch {
    return false
  }
  return true
}

async function clearAccessLogs() {
  if (!await confirmClear(
    '清理访问记录',
    '将永久删除全部访问记录，且不可恢复；操作审计不会受影响。确认继续吗？'
  )) return
  clearingAccessLogs.value = true
  try {
    const response = await api.delete<ClearLogsResult>('/access-logs')
    ElMessage.success(`已清理 ${response.data.deleted} 条访问记录`)
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '清理访问记录失败')
  } finally {
    clearingAccessLogs.value = false
  }
}

async function clearAuditLogs() {
  if (!await confirmClear(
    '清理操作审计',
    '将永久删除全部操作审计记录，且不可恢复；本次清理操作本身会保留一条审计记录。确认继续吗？'
  )) return
  clearingAuditLogs.value = true
  try {
    const response = await api.delete<ClearLogsResult>('/audit-logs')
    ElMessage.success(`已清理 ${response.data.deleted} 条操作审计记录`)
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '清理操作审计失败')
  } finally {
    clearingAuditLogs.value = false
  }
}

onMounted(async () => {
  try {
    await admin.loadSettings()
  } catch {
    ElMessage.error('加载系统设置失败')
  }
})
</script>

<template>
  <div class="page-view">
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" status-icon class="settings-form">
      <el-card shadow="never" class="settings-section">
        <template #header>
          <div class="settings-section-header">
            <div>
              <strong>基础与短链</strong>
              <el-text type="info" size="small">外部访问地址以及新建短链时使用的默认参数</el-text>
            </div>
          </div>
        </template>
        <el-row :gutter="20">
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="外部访问地址" prop="server_url">
              <div class="settings-field-stack">
                <el-input v-model="form.server_url" placeholder="例如 https://s.example.com" clearable />
                <el-text type="info" size="small">用于生成短链地址；留空时使用 SERVER_URL 环境变量或当前请求的 Host</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="自动短码长度" prop="default_code_length">
              <div class="settings-field-stack">
                <el-input-number v-model="form.default_code_length" :min="4" :max="16" controls-position="right" />
                <el-text type="info" size="small">未填写自定义短码时按此长度随机生成（4-16 位）</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="总览热门短链数量" prop="stats_top_links_limit">
              <div class="settings-field-stack">
                <el-input-number v-model="form.stats_top_links_limit" :min="5" :max="50" controls-position="right" />
                <el-text type="info" size="small">统计接口返回的热门短链条数（5-50）</el-text>
              </div>
            </el-form-item>
          </el-col>
        </el-row>
      </el-card>

      <el-card shadow="never" class="settings-section">
        <template #header>
          <div class="settings-section-header">
            <div>
              <strong>缓存与清理</strong>
              <el-text type="info" size="small">控制短链缓存有效期、容量上限、后台清理任务周期，并支持手动清理日志</el-text>
            </div>
          </div>
        </template>
        <el-row :gutter="20">
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="默认缓存 TTL（秒）" prop="cache_ttl_seconds">
              <div class="settings-field-stack">
                <el-input-number v-model="form.cache_ttl_seconds" :min="30" :max="86400" :step="30" controls-position="right" />
                <el-text type="info" size="small">短链未单独配置缓存 TTL 时使用（30-86400 秒）</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="缓存最大条目数" prop="cache_max_entries">
              <div class="settings-field-stack">
                <el-input-number v-model="form.cache_max_entries" :min="0" :max="1000000" :step="100" controls-position="right" />
                <el-text type="info" size="small">0 表示不限制；超出上限时优先清理过期条目，再淘汰最久未使用的条目</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="清理任务间隔（小时）" prop="cleanup_interval_hours">
              <div class="settings-field-stack">
                <el-input-number v-model="form.cleanup_interval_hours" :min="1" :max="168" controls-position="right" />
                <el-text type="info" size="small">定期清理过期的访问记录、审计日志和登录会话（1-168 小时）</el-text>
              </div>
            </el-form-item>
          </el-col>
        </el-row>
        <div class="settings-cleanup-actions">
          <div class="settings-cleanup-copy">
            <strong>手动清理</strong>
            <el-text type="info" size="small">立即永久删除全部访问记录或操作审计，清理后不可恢复</el-text>
          </div>
          <el-space wrap>
            <el-button
              type="danger"
              plain
              :icon="Delete"
              :loading="clearingAccessLogs"
              :disabled="clearingAccessLogs || clearingAuditLogs"
              @click="clearAccessLogs"
            >
              清理访问记录
            </el-button>
            <el-button
              type="danger"
              plain
              :icon="Delete"
              :loading="clearingAuditLogs"
              :disabled="clearingAccessLogs || clearingAuditLogs"
              @click="clearAuditLogs"
            >
              清理操作审计
            </el-button>
          </el-space>
        </div>
      </el-card>

      <el-card shadow="never" class="settings-section">
        <template #header>
          <div class="settings-section-header">
            <div>
              <strong>健康探测默认值</strong>
              <el-text type="info" size="small">新建多目标短链未单独配置时使用；修改后会重置已有探测健康状态</el-text>
            </div>
          </div>
        </template>
        <el-row :gutter="20">
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="默认探测间隔（秒）" prop="default_probe_interval_seconds">
              <div class="settings-field-stack">
                <el-input-number v-model="form.default_probe_interval_seconds" :min="1" :max="3600" controls-position="right" />
                <el-text type="info" size="small">主备探测和负载均衡存活探测的默认间隔（1-3600 秒）</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="探测超时时间（毫秒）" prop="probe_timeout_ms">
              <div class="settings-field-stack">
                <el-input-number v-model="form.probe_timeout_ms" :min="500" :max="10000" :step="100" controls-position="right" />
                <el-text type="info" size="small">单次健康探测请求的最大等待时间（500-10000 毫秒）</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="默认正常状态码" prop="default_probe_status_codes">
              <div class="settings-field-stack">
                <el-select
                  v-model="form.default_probe_status_codes"
                  multiple
                  filterable
                  allow-create
                  default-first-option
                  :reserve-keyword="false"
                  :multiple-limit="30"
                  collapse-tags
                  collapse-tags-tooltip
                  placeholder="留空默认 200-399 均视为正常"
                >
                  <el-option v-for="option in statusCodeOptions" :key="option.value" :label="option.label" :value="option.value" />
                </el-select>
                <el-text type="info" size="small">可直接输入 100-599 的状态码后回车添加，单链可单独覆盖</el-text>
              </div>
            </el-form-item>
          </el-col>
        </el-row>
      </el-card>

      <el-card shadow="never" class="settings-section">
        <template #header>
          <div class="settings-section-header">
            <div>
              <strong>访问、会话与安全</strong>
              <el-text type="info" size="small">访问记录采样、客户端 IP 识别、会话策略、密码长度与日志保留时间</el-text>
            </div>
          </div>
        </template>
        <el-row :gutter="20">
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="访问记录">
              <div class="settings-field-stack">
                <div class="settings-switch-row">
                  <el-switch v-model="form.access_log_enabled" active-text="开启" inactive-text="关闭" />
                </div>
                <el-text type="info" size="small">关闭后短链仍正常跳转，但不再写入新的访问记录</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="访问记录采样率（%）" prop="access_log_sample_rate">
              <div class="settings-field-stack">
                <el-input-number v-model="form.access_log_sample_rate" :min="1" :max="100" :disabled="!form.access_log_enabled" controls-position="right" />
                <el-text type="info" size="small">100 表示全量记录；高流量场景可降低采样比例（1-100）</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="客户端 IP 来源" prop="client_ip_source">
              <div class="settings-field-stack">
                <el-select v-model="form.client_ip_source">
                  <el-option v-for="option in clientIPSourceOptions" :key="option.value" :label="option.label" :value="option.value" />
                </el-select>
                <el-text type="info" size="small">{{ clientIPDescription }}</el-text>
                <el-text type="warning" size="small">仅在服务位于可信反向代理之后时选择代理头，否则客户端可以伪造 IP。</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="自定义请求头" prop="client_ip_header">
              <div class="settings-field-stack">
                <el-input
                  v-model="form.client_ip_header"
                  :disabled="form.client_ip_source !== 'custom'"
                  placeholder="例如 X-Client-IP"
                  clearable
                />
                <el-text type="info" size="small">仅在选择“自定义请求头”时生效；多个值取第一项，不存在时回退到直连地址</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="登录会话时长（小时）" prop="session_ttl_hours">
              <div class="settings-field-stack">
                <el-input-number v-model="form.session_ttl_hours" :min="1" :max="720" controls-position="right" />
                <el-text type="info" size="small">新登录会话的有效期；保存后新的登录立即使用新时长（1-720 小时）</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="会话滑动续期">
              <div class="settings-field-stack">
                <div class="settings-switch-row">
                  <el-switch v-model="form.session_sliding_ttl" active-text="开启" inactive-text="关闭" />
                </div>
                <el-text type="info" size="small">开启后，访问后台时会话剩余有效期不足一半将自动续期并刷新 Cookie</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="密码最小长度" prop="password_min_length">
              <div class="settings-field-stack">
                <el-input-number v-model="form.password_min_length" :min="8" :max="64" controls-position="right" />
                <el-text type="info" size="small">新建用户和修改密码时要求的最小长度（8-64 位）</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="访问记录保留天数" prop="access_retention_days">
              <div class="settings-field-stack">
                <el-input-number v-model="form.access_retention_days" :min="1" :max="3650" controls-position="right" />
                <el-text type="info" size="small">超过期限的访问记录会在清理任务中删除（1-3650 天）</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col :xs="24" :md="12" :lg="8">
            <el-form-item label="审计日志保留天数" prop="audit_retention_days">
              <div class="settings-field-stack">
                <el-input-number v-model="form.audit_retention_days" :min="1" :max="3650" controls-position="right" />
                <el-text type="info" size="small">超过期限的操作审计会在清理任务中删除（1-3650 天）</el-text>
              </div>
            </el-form-item>
          </el-col>
        </el-row>
      </el-card>

      <div class="settings-actions">
        <el-text type="info" size="small">保存后立即生效并写入操作审计；环境变量仅作为首次初始化的默认值</el-text>
        <el-button type="primary" :loading="saving" @click="save">保存设置</el-button>
      </div>
    </el-form>
  </div>
</template>

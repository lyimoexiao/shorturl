<script setup lang="ts">
import { ArrowDown, ArrowUp, RefreshLeft, Search } from '@element-plus/icons-vue'
import { isAxiosError } from 'axios'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ElCollapseTransition, ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { api, type AccessLog, type AccessLogFilters, type AuditLog, type AuditLogFilters, type PaginatedResponse } from '../api'
import { useAdminStore } from '../stores/admin'
import IPLookupDialog from './IPLookupDialog.vue'
import TablePagination from './TablePagination.vue'

const props = defineProps<{ kind: 'access' | 'audit' }>()

type LogRow = AccessLog | AuditLog
interface AccessLogFilterForm {
  code: string
  status?: number
  ip: string
  country_code: string
  province: string
  city: string
  county: string
  user_agent: string
  referer: string
  timeRange: string[]
}
interface AuditLogFilterForm {
  user_id?: number
  action: string
  resource_type: string
  resource_id: string
  ip: string
  timeRange: string[]
}

const admin = useAdminStore()
const rows = ref<LogRow[]>([])
const total = ref(0)
const currentPage = ref(1)
const pageSize = ref(20)
const loading = ref(false)
const detailVisible = ref(false)
const activeAudit = ref<AuditLog | null>(null)
const auditDetailText = computed(() => formatAuditDetail(activeAudit.value?.detail_json))
const ipLookupVisible = ref(false)
const ipLookupAddress = ref('')
const filterFormRef = ref<FormInstance>()
const accessFilterForm = reactive<AccessLogFilterForm>(emptyAccessLogFilterForm())
const auditFilterForm = reactive<AuditLogFilterForm>(emptyAuditLogFilterForm())
const appliedAccessFilters = ref<AccessLogFilters>({})
const appliedAuditFilters = ref<AuditLogFilters>({})
const accessFiltersExpanded = ref(true)
const auditFiltersExpanded = ref(true)
const filtersExpanded = computed({
  get: () => props.kind === 'access' ? accessFiltersExpanded.value : auditFiltersExpanded.value,
  set: (value: boolean) => {
    if (props.kind === 'access')
      accessFiltersExpanded.value = value
    else
      auditFiltersExpanded.value = value
  },
})
const activeAppliedFilters = computed(() => props.kind === 'access' ? appliedAccessFilters.value : appliedAuditFilters.value)
const filterToggleText = computed(() => {
  if (filtersExpanded.value)
    return '收起筛选'
  const filters = activeAppliedFilters.value
  const hasTimeRange = Boolean(filters.start_time && filters.end_time)
  const count = Object.entries(filters).filter(([key, value]) => {
    if (!value)
      return false
    return !(hasTimeRange && key === 'end_time')
  }).length
  return count > 0 ? `展开筛选 (${count})` : '展开筛选'
})
const statusOptions = [
  { value: 200, label: '200 拦截页面' },
  { value: 302, label: '302 跳转成功' },
  { value: 403, label: '403 规则拒绝' },
  { value: 503, label: '503 解析失败' },
]
function statusTagType(status: number) {
  if (status === 302) return 'success'
  if (status === 200) return 'warning'
  return 'danger'
}
const auditActionOptions = [
  { value: 'create', label: 'create · 创建' },
  { value: 'update', label: 'update · 更新' },
  { value: 'delete', label: 'delete · 删除' },
  { value: 'revoke', label: 'revoke · 撤销' },
  { value: 'login', label: 'login · 登录' },
  { value: 'logout', label: 'logout · 退出' },
  { value: 'install', label: 'install · 安装' },
  { value: 'upgrade', label: 'upgrade · 升级' },
  { value: 'test', label: 'test · 测试' },
  { value: 'clear', label: 'clear · 清除' },
  { value: 'clear_cache', label: 'clear_cache · 清除缓存' },
]
const auditResourceTypeOptions = [
  { value: 'link', label: 'link · 短链' },
  { value: 'user', label: 'user · 用户' },
  { value: 'api_key', label: 'api_key · API Key' },
  { value: 'session', label: 'session · 会话' },
  { value: 'plugin', label: 'plugin · 插件' },
  { value: 'cache', label: 'cache · 缓存' },
  { value: 'settings', label: 'settings · 设置' },
]
const accessFilterRules: FormRules = {
  code: [{
    validator: (_rule, value: string, callback) => {
      const code = value?.trim() || ''
      if (!code || /^[\w-]{2,64}$/.test(code))
        callback()
      else
        callback(new Error('请输入 2-64 位完整短码'))
    },
    trigger: ['blur', 'change'],
  }],
  ip: [{ max: 64, message: 'IP 不能超过 64 个字符', trigger: 'blur' }],
  country_code: [{
    validator: (_rule, value: string, callback) => {
      const countryCode = value?.trim() || ''
      if (!countryCode || /^[a-z]{2}$/i.test(countryCode))
        callback()
      else
        callback(new Error('请输入两位国家或地区代码'))
    },
    trigger: ['blur', 'change'],
  }],
  province: [{ max: 128, message: '省/直辖市不能超过 128 个字符', trigger: 'blur' }],
  city: [{ max: 128, message: '城市不能超过 128 个字符', trigger: 'blur' }],
  county: [{ max: 128, message: '区县不能超过 128 个字符', trigger: 'blur' }],
  user_agent: [{ max: 512, message: 'User-Agent 不能超过 512 个字符', trigger: 'blur' }],
  referer: [{ max: 2048, message: 'Referer 不能超过 2048 个字符', trigger: 'blur' }],
}
const auditFilterRules: FormRules = {
  action: [{ max: 64, message: '动作不能超过 64 个字符', trigger: ['blur', 'change'] }],
  resource_type: [{ max: 64, message: '资源类型不能超过 64 个字符', trigger: ['blur', 'change'] }],
  resource_id: [{ max: 128, message: '资源 ID 不能超过 128 个字符', trigger: 'blur' }],
  ip: [{ max: 64, message: 'IP 不能超过 64 个字符', trigger: 'blur' }],
}
const shortCodeOptions = computed(() => {
  const codes = new Set(admin.links.map(link => link.code))
  if (props.kind === 'access') {
    for (const row of rows.value) {
      if ('code' in row && row.code)
        codes.add(row.code)
    }
  }
  return [...codes].sort((left, right) => left.localeCompare(right))
})
const auditUserOptions = computed(() => {
  const users = new Map<number, string>()
  for (const user of admin.users)
    users.set(user.id, user.username)
  if (props.kind === 'audit') {
    for (const row of rows.value) {
      if ('action' in row && row.user_id && !users.has(row.user_id))
        users.set(row.user_id, `已删除用户 #${row.user_id}`)
    }
  }
  if (typeof auditFilterForm.user_id === 'number' && !users.has(auditFilterForm.user_id))
    users.set(auditFilterForm.user_id, `用户 #${auditFilterForm.user_id}`)
  return [...users.entries()]
    .map(([value, label]) => ({ value, label }))
    .sort((left, right) => left.label.localeCompare(right.label))
})
const tableHeight = computed(() => filtersExpanded.value ? 'calc(100vh - 520px)' : 'calc(100vh - 270px)')
let requestSequence = 0
let activeController: AbortController | null = null
let syncPageFromResponse = false

watch(() => props.kind, () => {
  detailVisible.value = false
  activeAudit.value = null
  ipLookupVisible.value = false
  rows.value = []
  total.value = 0
  cancelPendingRequest()
  if (currentPage.value === 1)
    void loadRows()
  else
    currentPage.value = 1
})
watch([currentPage, pageSize], ([page, size], [, previousSize]) => {
  if (size !== previousSize && page !== 1) {
    currentPage.value = 1
    return
  }
  if (syncPageFromResponse) {
    syncPageFromResponse = false
    return
  }
  void loadRows()
})

onMounted(() => {
  void loadRows()
})
onBeforeUnmount(cancelPendingRequest)

function cancelPendingRequest() {
  requestSequence += 1
  activeController?.abort()
  activeController = null
}

function emptyAccessLogFilterForm(): AccessLogFilterForm {
  return {
    code: '',
    status: undefined,
    ip: '',
    country_code: '',
    province: '',
    city: '',
    county: '',
    user_agent: '',
    referer: '',
    timeRange: [],
  }
}

function emptyAuditLogFilterForm(): AuditLogFilterForm {
  return {
    user_id: undefined,
    action: '',
    resource_type: '',
    resource_id: '',
    ip: '',
    timeRange: [],
  }
}

function buildAccessLogFilters(): AccessLogFilters {
  const filters: AccessLogFilters = {}
  const code = (accessFilterForm.code || '').trim()
  const ip = (accessFilterForm.ip || '').trim()
  const countryCode = (accessFilterForm.country_code || '').trim().toUpperCase()
  const province = (accessFilterForm.province || '').trim()
  const city = (accessFilterForm.city || '').trim()
  const county = (accessFilterForm.county || '').trim()
  const userAgent = (accessFilterForm.user_agent || '').trim()
  const referer = (accessFilterForm.referer || '').trim()
  accessFilterForm.code = code
  accessFilterForm.ip = ip
  accessFilterForm.country_code = countryCode
  accessFilterForm.province = province
  accessFilterForm.city = city
  accessFilterForm.county = county
  accessFilterForm.user_agent = userAgent
  accessFilterForm.referer = referer
  if (code)
    filters.code = code
  if (typeof accessFilterForm.status === 'number')
    filters.status = accessFilterForm.status
  if (ip)
    filters.ip = ip
  if (countryCode)
    filters.country_code = countryCode
  if (province)
    filters.province = province
  if (city)
    filters.city = city
  if (county)
    filters.county = county
  if (userAgent)
    filters.user_agent = userAgent
  if (referer)
    filters.referer = referer
  if (Array.isArray(accessFilterForm.timeRange) && accessFilterForm.timeRange.length === 2) {
    const [startTime, endTime] = accessFilterForm.timeRange
    if (startTime && endTime) {
      filters.start_time = startTime
      filters.end_time = endTime
    }
  }
  return filters
}

function buildAuditLogFilters(): AuditLogFilters {
  const filters: AuditLogFilters = {}
  const action = (auditFilterForm.action || '').trim()
  const resourceType = (auditFilterForm.resource_type || '').trim()
  const resourceID = (auditFilterForm.resource_id || '').trim()
  const ip = (auditFilterForm.ip || '').trim()
  auditFilterForm.action = action
  auditFilterForm.resource_type = resourceType
  auditFilterForm.resource_id = resourceID
  auditFilterForm.ip = ip
  if (typeof auditFilterForm.user_id === 'number')
    filters.user_id = auditFilterForm.user_id
  if (action)
    filters.action = action
  if (resourceType)
    filters.resource_type = resourceType
  if (resourceID)
    filters.resource_id = resourceID
  if (ip)
    filters.ip = ip
  if (Array.isArray(auditFilterForm.timeRange) && auditFilterForm.timeRange.length === 2) {
    const [startTime, endTime] = auditFilterForm.timeRange
    if (startTime && endTime) {
      filters.start_time = startTime
      filters.end_time = endTime
    }
  }
  return filters
}

function refreshFirstPage() {
  if (currentPage.value === 1)
    void loadRows()
  else
    currentPage.value = 1
}

async function applyFilters() {
  if (!filterFormRef.value)
    return
  const valid = await filterFormRef.value.validate().catch(() => false)
  if (!valid)
    return
  if (props.kind === 'access')
    appliedAccessFilters.value = buildAccessLogFilters()
  else
    appliedAuditFilters.value = buildAuditLogFilters()
  refreshFirstPage()
}

function resetFilters() {
  if (props.kind === 'access') {
    Object.assign(accessFilterForm, emptyAccessLogFilterForm())
    appliedAccessFilters.value = {}
  } else {
    Object.assign(auditFilterForm, emptyAuditLogFilterForm())
    appliedAuditFilters.value = {}
  }
  filterFormRef.value?.clearValidate()
  refreshFirstPage()
}

async function loadRows() {
  const sequence = ++requestSequence
  activeController?.abort()
  const controller = new AbortController()
  activeController = controller
  loading.value = true
  try {
    const endpoint = props.kind === 'access' ? '/access-logs' : '/audit-logs'
    const response = await api.get<PaginatedResponse<LogRow>>(endpoint, {
      params: {
        page: currentPage.value,
        page_size: pageSize.value,
        ...activeAppliedFilters.value,
      },
      signal: controller.signal,
    })
    if (sequence !== requestSequence)
      return
    const page = response.data
    rows.value = page.items
    total.value = page.total
    if (page.page !== currentPage.value) {
      syncPageFromResponse = true
      currentPage.value = page.page
    }
  } catch (error) {
    if (sequence !== requestSequence)
      return
    rows.value = []
    total.value = 0
    const message = isAxiosError<{ error?: string }>(error) ? error.response?.data?.error : ''
    ElMessage.error(message || (props.kind === 'access' ? '加载访问记录失败' : '加载审计日志失败'))
  } finally {
    if (sequence === requestSequence) {
      loading.value = false
      if (activeController === controller)
        activeController = null
    }
  }
}

function formatDateTime(value?: string) {
  return value ? new Date(value).toLocaleString('zh-CN') : '-'
}

function formatLocation(log: AccessLog) {
  const country = (log.country_name || log.country_code || '').trim()
  const regionParts = [log.province, log.city, log.county].map(value => (value || '').trim()).filter(Boolean)
  const region = regionParts.filter((part, index) => index === 0 || part !== regionParts[index - 1]).join(' / ')
  if (country && region) return `${country} · ${region}`
  return country || region || '-'
}

function rowNumber(index: number) {
  return total.value - ((currentPage.value - 1) * pageSize.value + index)
}

function auditUser(log?: AuditLog | null) {
  if (!log) return '-'
  if (log.username) return log.username
  if (log.user_id) return `已删除用户 #${log.user_id}`
  return '系统'
}

function formatAuditDetail(value?: string) {
  if (!value) return ''
  try {
    return JSON.stringify(JSON.parse(value), null, 2)
  } catch {
    return value
  }
}

function openAuditDetail(log: AuditLog) {
  activeAudit.value = log
  detailVisible.value = true
}

function openIPLookup(ip?: string) {
  if (!ip)
    return
  ipLookupAddress.value = ip
  ipLookupVisible.value = true
}
</script>

<template>
  <el-card shadow="never">
    <template #header>
      <div class="card-header">
        <el-text type="info" size="small">{{ kind === 'access' ? '按访问时间倒序展示' : '按操作时间倒序展示' }}</el-text>
        <el-space :size="8" align="center">
          <el-button
            link
            type="primary"
            :icon="filtersExpanded ? ArrowUp : ArrowDown"
            :aria-expanded="filtersExpanded"
            @click="filtersExpanded = !filtersExpanded"
          >
            {{ filterToggleText }}
          </el-button>
        </el-space>
      </div>
    </template>
    <ElCollapseTransition>
      <div v-show="filtersExpanded">
        <el-form
          :key="kind"
          ref="filterFormRef"
          :model="kind === 'access' ? accessFilterForm : auditFilterForm"
          :rules="kind === 'access' ? accessFilterRules : auditFilterRules"
          class="log-filter-form"
          label-position="top"
          @submit.prevent="applyFilters"
        >
          <el-row v-if="kind === 'access'" :gutter="12">
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="短码" prop="code">
                <el-select
                  v-model="accessFilterForm.code"
                  filterable
                  clearable
                  allow-create
                  default-first-option
                  :reserve-keyword="false"
                  placeholder="选择或输入后回车"
                >
                  <el-option v-for="code in shortCodeOptions" :key="code" :label="code" :value="code" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="状态" prop="status">
                <el-select v-model="accessFilterForm.status" clearable placeholder="全部状态">
                  <el-option v-for="option in statusOptions" :key="option.value" :label="option.label" :value="option.value" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="IP" prop="ip">
                <el-input v-model="accessFilterForm.ip" clearable placeholder="包含匹配" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="国家地区" prop="country_code">
                <el-input v-model="accessFilterForm.country_code" clearable maxlength="2" placeholder="ISO 代码，如 CN" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="省/直辖市" prop="province">
                <el-input v-model="accessFilterForm.province" clearable maxlength="128" placeholder="如：浙江省" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="城市" prop="city">
                <el-input v-model="accessFilterForm.city" clearable maxlength="128" placeholder="如：杭州市" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="区县" prop="county">
                <el-input v-model="accessFilterForm.county" clearable maxlength="128" placeholder="如：西湖区" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="User-Agent" prop="user_agent">
                <el-input v-model="accessFilterForm.user_agent" clearable placeholder="包含匹配" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="Referer" prop="referer">
                <el-input v-model="accessFilterForm.referer" clearable placeholder="包含匹配" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="24" :lg="12">
              <el-form-item label="访问时间" prop="timeRange">
                <el-date-picker
                  v-model="accessFilterForm.timeRange"
                  type="datetimerange"
                  value-format="YYYY-MM-DDTHH:mm:ssZ"
                  range-separator="至"
                  start-placeholder="开始时间"
                  end-placeholder="结束时间"
                  unlink-panels
                />
              </el-form-item>
            </el-col>
          </el-row>
          <el-row v-else :gutter="12">
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="操作用户" prop="user_id">
                <el-select v-model="auditFilterForm.user_id" filterable clearable placeholder="全部用户">
                  <el-option v-for="user in auditUserOptions" :key="user.value" :label="user.label" :value="user.value" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="动作" prop="action">
                <el-select
                  v-model="auditFilterForm.action"
                  filterable
                  clearable
                  allow-create
                  default-first-option
                  :reserve-keyword="false"
                  placeholder="选择或输入后回车"
                >
                  <el-option v-for="option in auditActionOptions" :key="option.value" :label="option.label" :value="option.value" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="资源类型" prop="resource_type">
                <el-select
                  v-model="auditFilterForm.resource_type"
                  filterable
                  clearable
                  allow-create
                  default-first-option
                  :reserve-keyword="false"
                  placeholder="选择或输入后回车"
                >
                  <el-option v-for="option in auditResourceTypeOptions" :key="option.value" :label="option.label" :value="option.value" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="资源 ID" prop="resource_id">
                <el-input v-model="auditFilterForm.resource_id" clearable placeholder="包含匹配" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12" :lg="6">
              <el-form-item label="IP" prop="ip">
                <el-input v-model="auditFilterForm.ip" clearable placeholder="包含匹配" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="24" :lg="12">
              <el-form-item label="操作时间" prop="timeRange">
                <el-date-picker
                  v-model="auditFilterForm.timeRange"
                  type="datetimerange"
                  value-format="YYYY-MM-DDTHH:mm:ssZ"
                  range-separator="至"
                  start-placeholder="开始时间"
                  end-placeholder="结束时间"
                  unlink-panels
                />
              </el-form-item>
            </el-col>
          </el-row>
          <div class="log-filter-actions">
            <el-button type="primary" native-type="submit" :icon="Search" :loading="loading">查询</el-button>
            <el-button :icon="RefreshLeft" @click="resetFilters">重置</el-button>
          </div>
        </el-form>
      </div>
    </ElCollapseTransition>
    <el-table v-loading="loading" :data="rows" stripe :height="tableHeight">
      <el-table-column label="序号" width="70" align="center">
        <template #default="scope">{{ rowNumber(scope.$index) }}</template>
      </el-table-column>
      <template v-if="kind === 'access'">
        <el-table-column label="短码" width="150">
          <template #default="scope">
            <div>{{ scope.row.code }}</div>
            <el-text v-if="scope.row.domain" size="small" type="info">{{ scope.row.domain }}</el-text>
          </template>
        </el-table-column>
        <el-table-column prop="status" label="状态" width="72">
          <template #default="scope">
            <el-tag :type="statusTagType(scope.row.status)" size="small">{{ scope.row.status }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" width="144">
          <template #default="scope">
            <el-button v-if="scope.row.ip" link type="primary" @click="openIPLookup(scope.row.ip)">{{ scope.row.ip }}</el-button>
            <el-text v-else type="info">-</el-text>
          </template>
        </el-table-column>
        <el-table-column label="国家地区" min-width="250" show-overflow-tooltip>
          <template #default="scope">{{ formatLocation(scope.row) }}</template>
        </el-table-column>
        <el-table-column prop="user_agent" label="User-Agent" min-width="150" show-overflow-tooltip />
        <el-table-column prop="referer" label="Referer" min-width="130" show-overflow-tooltip />
        <el-table-column prop="created_at" label="时间" width="168">
          <template #default="scope">{{ formatDateTime(scope.row.created_at) }}</template>
        </el-table-column>
      </template>
      <template v-else>
        <el-table-column label="操作用户" min-width="130" show-overflow-tooltip>
          <template #default="scope">{{ auditUser(scope.row) }}</template>
        </el-table-column>
        <el-table-column prop="action" label="动作" width="100" />
        <el-table-column prop="resource_type" label="资源类型" width="120" />
        <el-table-column prop="resource_id" label="资源 ID" width="150" show-overflow-tooltip>
          <template #default="scope">{{ scope.row.resource_id || '-' }}</template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" width="140">
          <template #default="scope">
            <el-button v-if="scope.row.ip" link type="primary" @click="openIPLookup(scope.row.ip)">{{ scope.row.ip }}</el-button>
            <el-text v-else type="info">-</el-text>
          </template>
        </el-table-column>
        <el-table-column prop="created_at" label="时间" width="180">
          <template #default="scope">{{ formatDateTime(scope.row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="110" fixed="right">
          <template #default="scope">
            <el-button link type="primary" @click="openAuditDetail(scope.row)">查看详情</el-button>
          </template>
        </el-table-column>
      </template>
      <template #empty><el-empty :description="kind === 'access' ? '暂无访问记录' : '暂无审计日志'" /></template>
    </el-table>
    <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="total" />
  </el-card>

  <el-dialog v-model="detailVisible" title="操作详情" width="680px" destroy-on-close>
    <el-descriptions v-if="activeAudit" :column="2" :label-width="100" border>
      <el-descriptions-item label="操作用户">{{ auditUser(activeAudit) }}</el-descriptions-item>
      <el-descriptions-item label="操作动作">{{ activeAudit.action || '-' }}</el-descriptions-item>
      <el-descriptions-item label="资源类型">{{ activeAudit.resource_type || '-' }}</el-descriptions-item>
      <el-descriptions-item label="资源 ID">{{ activeAudit.resource_id || '-' }}</el-descriptions-item>
      <el-descriptions-item label="来源 IP">{{ activeAudit.ip || '-' }}</el-descriptions-item>
      <el-descriptions-item label="操作时间">{{ formatDateTime(activeAudit.created_at) }}</el-descriptions-item>
      <el-descriptions-item label="操作详情" :span="2">
        <pre v-if="auditDetailText" class="audit-detail-code">{{ auditDetailText }}</pre>
        <el-text v-else type="info">无附加详情</el-text>
      </el-descriptions-item>
    </el-descriptions>
    <template #footer>
      <el-button @click="detailVisible = false">关闭</el-button>
    </template>
  </el-dialog>

  <IPLookupDialog v-model="ipLookupVisible" :ip="ipLookupAddress" />
</template>

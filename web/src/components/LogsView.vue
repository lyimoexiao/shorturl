<script setup lang="ts">
import { RefreshLeft, Search } from '@element-plus/icons-vue'
import { isAxiosError } from 'axios'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { api, type AccessLog, type AccessLogFilters, type AuditLog, type PaginatedResponse } from '../api'
import { useAdminStore } from '../stores/admin'
import TablePagination from './TablePagination.vue'

const props = defineProps<{ kind: 'access' | 'audit' }>()

type LogRow = AccessLog | AuditLog
interface AccessLogFilterForm {
  code: string
  status?: number
  ip: string
  country_code: string
  user_agent: string
  referer: string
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
const filterFormRef = ref<FormInstance>()
const filterForm = reactive<AccessLogFilterForm>(emptyAccessLogFilterForm())
const appliedFilters = ref<AccessLogFilters>({})
const statusOptions = [
  { value: 302, label: '302 跳转成功' },
  { value: 403, label: '403 规则拒绝' },
  { value: 503, label: '503 解析失败' },
]
const filterRules: FormRules = {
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
  user_agent: [{ max: 512, message: 'User-Agent 不能超过 512 个字符', trigger: 'blur' }],
  referer: [{ max: 2048, message: 'Referer 不能超过 2048 个字符', trigger: 'blur' }],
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
const tableHeight = computed(() => props.kind === 'access' ? 'calc(100vh - 520px)' : 'calc(100vh - 270px)')
let requestSequence = 0
let activeController: AbortController | null = null
let syncPageFromResponse = false

watch(() => props.kind, () => {
  detailVisible.value = false
  activeAudit.value = null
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
    user_agent: '',
    referer: '',
    timeRange: [],
  }
}

function buildAccessLogFilters(): AccessLogFilters {
  const filters: AccessLogFilters = {}
  const code = (filterForm.code || '').trim()
  const ip = (filterForm.ip || '').trim()
  const countryCode = (filterForm.country_code || '').trim().toUpperCase()
  const userAgent = (filterForm.user_agent || '').trim()
  const referer = (filterForm.referer || '').trim()
  filterForm.code = code
  filterForm.ip = ip
  filterForm.country_code = countryCode
  filterForm.user_agent = userAgent
  filterForm.referer = referer
  if (code)
    filters.code = code
  if (typeof filterForm.status === 'number')
    filters.status = filterForm.status
  if (ip)
    filters.ip = ip
  if (countryCode)
    filters.country_code = countryCode
  if (userAgent)
    filters.user_agent = userAgent
  if (referer)
    filters.referer = referer
  if (Array.isArray(filterForm.timeRange) && filterForm.timeRange.length === 2) {
    const [startTime, endTime] = filterForm.timeRange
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
  appliedFilters.value = buildAccessLogFilters()
  refreshFirstPage()
}

function resetFilters() {
  Object.assign(filterForm, emptyAccessLogFilterForm())
  filterFormRef.value?.clearValidate()
  appliedFilters.value = {}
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
        ...(props.kind === 'access' ? appliedFilters.value : {}),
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
</script>

<template>
  <el-card shadow="never">
    <template #header>
      <div class="card-header">
        <el-text type="info" size="small">{{ kind === 'access' ? '按访问时间倒序展示' : '按操作时间倒序展示' }}</el-text>
        <el-tag size="small" type="info" effect="plain">共 {{ total }} 条</el-tag>
      </div>
    </template>
    <el-form
      v-if="kind === 'access'"
      ref="filterFormRef"
      :model="filterForm"
      :rules="filterRules"
      class="log-filter-form"
      label-position="top"
      @submit.prevent="applyFilters"
    >
      <el-row :gutter="12">
        <el-col :xs="24" :sm="12" :lg="6">
          <el-form-item label="短码" prop="code">
            <el-select
              v-model="filterForm.code"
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
            <el-select v-model="filterForm.status" clearable placeholder="全部状态">
              <el-option v-for="option in statusOptions" :key="option.value" :label="option.label" :value="option.value" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12" :lg="6">
          <el-form-item label="IP" prop="ip">
            <el-input v-model="filterForm.ip" clearable placeholder="包含匹配" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12" :lg="6">
          <el-form-item label="国家/地区" prop="country_code">
            <el-input v-model="filterForm.country_code" clearable maxlength="2" placeholder="如 CN" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12" :lg="6">
          <el-form-item label="User-Agent" prop="user_agent">
            <el-input v-model="filterForm.user_agent" clearable placeholder="包含匹配" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12" :lg="6">
          <el-form-item label="Referer" prop="referer">
            <el-input v-model="filterForm.referer" clearable placeholder="包含匹配" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="24" :lg="12">
          <el-form-item label="访问时间" prop="timeRange">
            <el-date-picker
              v-model="filterForm.timeRange"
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
    <el-table v-loading="loading" :data="rows" stripe :height="tableHeight">
      <el-table-column label="序号" width="70" align="center">
        <template #default="scope">{{ rowNumber(scope.$index) }}</template>
      </el-table-column>
      <template v-if="kind === 'access'">
        <el-table-column prop="code" label="短码" width="110" />
        <el-table-column prop="status" label="状态" width="80">
          <template #default="scope">
            <el-tag :type="scope.row.status === 302 ? 'success' : 'danger'" size="small">{{ scope.row.status }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" width="150" />
        <el-table-column prop="country_code" label="国家" width="80" />
        <el-table-column prop="user_agent" label="User-Agent" min-width="220" show-overflow-tooltip />
        <el-table-column prop="referer" label="Referer" min-width="180" show-overflow-tooltip />
        <el-table-column prop="created_at" label="时间" width="180">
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
          <template #default="scope">{{ scope.row.ip || '-' }}</template>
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
</template>

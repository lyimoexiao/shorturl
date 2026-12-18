<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import type { AuditLog } from '../api'
import { useAdminStore } from '../stores/admin'
import TablePagination from './TablePagination.vue'

const props = defineProps<{ kind: 'access' | 'audit' }>()
const admin = useAdminStore()
const rows = computed(() => props.kind === 'access' ? admin.accessLogs : admin.auditLogs)
const currentPage = ref(1)
const pageSize = ref(20)
const pagedRows = computed(() => rows.value.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))
const detailVisible = ref(false)
const activeAudit = ref<AuditLog | null>(null)
const auditDetailText = computed(() => formatAuditDetail(activeAudit.value?.detail_json))

watch(() => [props.kind, rows.value.length], () => { currentPage.value = 1 })
watch(() => props.kind, () => {
  detailVisible.value = false
  activeAudit.value = null
})

onMounted(async () => {
  if (props.kind === 'access') await admin.loadAccessLogs()
  else await admin.loadAuditLogs()
})

function formatDateTime(value?: string) {
  return value ? new Date(value).toLocaleString('zh-CN') : '-'
}

function rowNumber(index: number) {
  return rows.value.length - ((currentPage.value - 1) * pageSize.value + index)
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
        <el-tag size="small" type="info" effect="plain">最近 500 条</el-tag>
      </div>
    </template>
    <el-table :data="pagedRows" stripe height="calc(100vh - 270px)">
      <el-table-column label="序号" width="70" align="center">
        <template #default="scope">{{ rowNumber(scope.$index) }}</template>
      </el-table-column>
      <template v-if="kind === 'access'">
        <el-table-column prop="code" label="短码" width="110" fixed />
        <el-table-column prop="status" label="状态" width="80">
          <template #default="scope">
            <el-tag :type="scope.row.status === 302 ? 'success' : 'danger'" size="small">{{ scope.row.status }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" width="150" />
        <el-table-column prop="country_code" label="国家" width="80" />
        <el-table-column prop="user_agent" label="User-Agent" min-width="240" show-overflow-tooltip />
        <el-table-column prop="referer" label="Referer" min-width="200" show-overflow-tooltip />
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
    <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="rows.length" />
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

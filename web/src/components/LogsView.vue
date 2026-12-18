<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useAdminStore } from '../stores/admin'
import TablePagination from './TablePagination.vue'

const props = defineProps<{ kind: 'access' | 'audit' }>()
const admin = useAdminStore()
const rows = computed(() => props.kind === 'access' ? admin.accessLogs : admin.auditLogs)
const currentPage = ref(1)
const pageSize = ref(20)
const pagedRows = computed(() => rows.value.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))

watch(() => [props.kind, rows.value.length], () => { currentPage.value = 1 })

onMounted(async () => {
  if (props.kind === 'access') await admin.loadAccessLogs()
  else await admin.loadAuditLogs()
})
</script>

<template>
  <el-card shadow="never">
    <template #header><div class="card-header"><span>{{ kind === 'access' ? '访问记录' : '操作审计' }}</span><el-tag size="small" type="info" effect="plain">最近 500 条</el-tag></div></template>
    <el-table :data="pagedRows" stripe height="calc(100vh - 270px)">
      <template v-if="kind === 'access'"><el-table-column prop="code" label="短码" width="110" fixed /><el-table-column prop="status" label="状态" width="80"><template #default="scope"><el-tag :type="scope.row.status === 302 ? 'success' : 'danger'" size="small">{{ scope.row.status }}</el-tag></template></el-table-column><el-table-column prop="ip" label="IP" width="150" /><el-table-column prop="country_code" label="国家" width="80" /><el-table-column prop="user_agent" label="User-Agent" min-width="240" show-overflow-tooltip /><el-table-column prop="referer" label="Referer" min-width="200" show-overflow-tooltip /><el-table-column prop="created_at" label="时间" width="180"><template #default="scope">{{ new Date(scope.row.created_at).toLocaleString('zh-CN') }}</template></el-table-column></template>
      <template v-else><el-table-column prop="action" label="动作" width="110" /><el-table-column prop="resource_type" label="资源类型" width="130" /><el-table-column prop="resource_id" label="资源 ID" width="150" /><el-table-column prop="ip" label="IP" width="150" /><el-table-column prop="detail_json" label="详情" min-width="260" show-overflow-tooltip /><el-table-column prop="created_at" label="时间" width="180"><template #default="scope">{{ new Date(scope.row.created_at).toLocaleString('zh-CN') }}</template></el-table-column></template>
      <template #empty><el-empty :description="kind === 'access' ? '暂无访问记录' : '暂无审计日志'" /></template>
    </el-table>
    <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="rows.length" />
  </el-card>
</template>

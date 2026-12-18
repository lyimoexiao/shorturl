<script setup lang="ts">
import { Refresh } from '@element-plus/icons-vue'
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, type Session } from '../api'
import IPLookupDialog from './IPLookupDialog.vue'
import TablePagination from './TablePagination.vue'

const sessions = ref<Session[]>([])
const loading = ref(false)
const currentPage = ref(1)
const pageSize = ref(10)
const ipLookupVisible = ref(false)
const ipLookupAddress = ref('')
const pagedSessions = computed(() => sessions.value.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))

watch(() => sessions.value.length, () => { currentPage.value = 1 })

async function loadSessions() {
  loading.value = true
  try {
    const response = await api.get<Session[]>('/sessions')
    sessions.value = response.data
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '加载会话失败')
  } finally {
    loading.value = false
  }
}

async function revokeSession(item: Session) {
  try {
    await ElMessageBox.confirm(`确认强制注销用户 ${item.username} 的该会话吗？`, '强制注销会话', { type: 'warning', confirmButtonText: '强制注销', cancelButtonText: '取消' })
  } catch {
    return
  }
  try {
    await api.delete('/sessions/' + item.id)
    await loadSessions()
    ElMessage.success('会话已注销')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '注销会话失败')
  }
}

function openIPLookup(ip?: string) {
  if (!ip)
    return
  ipLookupAddress.value = ip
  ipLookupVisible.value = true
}

onMounted(loadSessions)
</script>

<template>
  <el-card shadow="never">
    <template #header><div class="card-header"><el-text type="info" size="small">查看当前有效会话，管理员可强制注销其他用户的登录</el-text><el-button :icon="Refresh" :loading="loading" @click="loadSessions">刷新</el-button></div></template>
    <el-table :data="pagedSessions" v-loading="loading" stripe>
      <el-table-column label="用户" min-width="150"><template #default="scope"><el-space><span>{{ scope.row.username }}</span><el-tag size="small" effect="plain">{{ scope.row.role === 'admin' ? '管理员' : '成员' }}</el-tag></el-space></template></el-table-column>
      <el-table-column prop="ip" label="IP" width="150"><template #default="scope"><el-button v-if="scope.row.ip" link type="primary" @click="openIPLookup(scope.row.ip)">{{ scope.row.ip }}</el-button><el-text v-else type="info">-</el-text></template></el-table-column>
      <el-table-column prop="user_agent" label="客户端" min-width="240" show-overflow-tooltip><template #default="scope">{{ scope.row.user_agent || '-' }}</template></el-table-column>
      <el-table-column prop="created_at" label="登录时间" width="180"><template #default="scope">{{ new Date(scope.row.created_at).toLocaleString('zh-CN') }}</template></el-table-column>
      <el-table-column prop="expires_at" label="过期时间" width="180"><template #default="scope">{{ new Date(scope.row.expires_at).toLocaleString('zh-CN') }}</template></el-table-column>
      <el-table-column label="状态" width="110"><template #default="scope"><el-tag :type="scope.row.current ? 'success' : 'info'" size="small" effect="plain">{{ scope.row.current ? '当前会话' : '有效' }}</el-tag></template></el-table-column>
      <el-table-column label="操作" width="120" fixed="right"><template #default="scope"><el-text v-if="scope.row.current" type="info" size="small">当前登录</el-text><el-button v-else link type="danger" @click="revokeSession(scope.row)">强制注销</el-button></template></el-table-column>
      <template #empty><el-empty description="暂无有效会话" /></template>
    </el-table>
    <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="sessions.length" />
  </el-card>
  <IPLookupDialog v-model="ipLookupVisible" :ip="ipLookupAddress" />
</template>

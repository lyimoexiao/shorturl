<script setup lang="ts">
import { Delete, Refresh } from '@element-plus/icons-vue'
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, type CacheStatus, type ClearCacheResult } from '../api'
import TablePagination from './TablePagination.vue'

const status = ref<CacheStatus>({
  ttl_seconds: 0,
  entries: 0,
  hits: 0,
  misses: 0,
  sets: 0,
  deletes: 0,
  expired: 0,
  hit_rate: 0,
  keys: []
})
const loading = ref(false)
const clearing = ref(false)
const currentPage = ref(1)
const pageSize = ref(10)
const pagedKeys = computed(() => status.value.keys.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))
const hitRatePercent = computed(() => (status.value.hit_rate * 100).toFixed(1) + '%')

watch(() => status.value.keys.length, () => { currentPage.value = 1 })

function entryCode(key: string) {
  return key.startsWith('link:') ? key.slice(5) : key
}

async function loadStatus() {
  loading.value = true
  try {
    const response = await api.get<CacheStatus>('/cache')
    status.value = response.data
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '加载缓存状态失败')
  } finally {
    loading.value = false
  }
}

async function clearCache() {
  try {
    await ElMessageBox.confirm('清除后所有短链缓存将被移除，后续访问会重新从数据库加载，确认继续吗？', '清除缓存', { type: 'warning', confirmButtonText: '清除', cancelButtonText: '取消' })
  } catch {
    return
  }
  clearing.value = true
  try {
    const response = await api.delete<ClearCacheResult>('/cache')
    await loadStatus()
    ElMessage.success(`已清除 ${response.data.cleared} 条缓存`)
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '清除缓存失败')
  } finally {
    clearing.value = false
  }
}

onMounted(loadStatus)
</script>

<template>
  <div class="page-view">
    <el-row :gutter="16" class="metric-row">
      <el-col :span="6"><el-card shadow="never"><el-statistic title="缓存条目" :value="status.entries" /><el-text type="info" size="small">TTL {{ status.ttl_seconds }} 秒</el-text></el-card></el-col>
      <el-col :span="6"><el-card shadow="never"><el-statistic title="命中次数" :value="status.hits" /><el-text type="info" size="small">写入 {{ status.sets }} 次</el-text></el-card></el-col>
      <el-col :span="6"><el-card shadow="never"><el-statistic title="未命中次数" :value="status.misses" /><el-text type="info" size="small">过期 {{ status.expired }} 条</el-text></el-card></el-col>
      <el-col :span="6"><el-card shadow="never"><el-statistic title="缓存命中率" :value="hitRatePercent" /><el-text type="info" size="small">主动删除 {{ status.deletes }} 条</el-text></el-card></el-col>
    </el-row>

    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <div><strong>内存缓存</strong><el-text type="info" size="small">当前已缓存的短链解析结果及剩余有效期</el-text></div>
          <el-space>
            <el-button :icon="Refresh" :loading="loading" @click="loadStatus">刷新</el-button>
            <el-button type="danger" plain :icon="Delete" :loading="clearing" @click="clearCache">清除缓存</el-button>
          </el-space>
        </div>
      </template>
      <el-table :data="pagedKeys" v-loading="loading" stripe>
        <el-table-column label="短码" width="180"><template #default="scope"><el-tag effect="plain">{{ entryCode(scope.row.key) }}</el-tag></template></el-table-column>
        <el-table-column prop="key" label="缓存键" min-width="220"><template #default="scope"><el-text tag="code">{{ scope.row.key }}</el-text></template></el-table-column>
        <el-table-column label="过期时间" width="190"><template #default="scope">{{ new Date(scope.row.expires_at).toLocaleString('zh-CN') }}</template></el-table-column>
        <el-table-column label="剩余时间" width="120"><template #default="scope">{{ scope.row.ttl_remaining_seconds }} 秒</template></el-table-column>
        <template #empty><el-empty description="当前没有缓存条目" :image-size="64" /></template>
      </el-table>
      <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="status.keys.length" />
    </el-card>
  </div>
</template>

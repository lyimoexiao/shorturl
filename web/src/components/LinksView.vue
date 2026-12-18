<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useAdminStore } from '../stores/admin'
import { api, type AvailablePlugin, type Link, type RedirectTarget } from '../api'
import LinkFormDialog from './LinkFormDialog.vue'
import TablePagination from './TablePagination.vue'

const admin = useAdminStore()
const dialogVisible = ref(false)
const editingLink = ref<Link>()
const currentPage = ref(1)
const pageSize = ref(10)
const pagedLinks = computed(() => admin.links.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))
const switchingIds = reactive(new Set<number>())
const pluginNames = ref<Record<string, string>>({})

watch(() => admin.links.length, () => { currentPage.value = 1 })
onMounted(loadPluginNames)

async function loadPluginNames() {
  try {
    const response = await api.get<AvailablePlugin[]>('/plugins/available')
    pluginNames.value = Object.fromEntries(response.data.map(plugin => [plugin.id, plugin.name]))
  } catch {
    pluginNames.value = {}
  }
}

function openCreate() {
  editingLink.value = undefined
  dialogVisible.value = true
}

function openEdit(link: Link) {
  editingLink.value = link
  dialogVisible.value = true
}

function buildUpdatePayload(link: Link, active: boolean) {
  const sourceTargets: RedirectTarget[] = link.targets?.length
    ? link.targets
    : [{ type: 'url', url: link.destination_url, weight: 1 }]
  const targets = sourceTargets.map((target): RedirectTarget => ({
    type: target.type === 'plugin' ? 'plugin' : 'url',
    ...(target.type === 'plugin'
      ? { plugin_id: target.plugin_id, config: { ...(target.config || {}) } }
      : { url: target.url || '' }),
    weight: target.weight && target.weight > 0 ? target.weight : 1
  }))
  const primaryURL = targets.find(target => target.type === 'url')?.url || ''
  return {
    code: link.code,
    destination_url: primaryURL,
    routing_mode: link.routing_mode,
    targets,
    probe_enabled: link.probe_enabled,
    probe_interval_seconds: link.probe_interval_seconds || 30,
    probe_status_codes: link.probe_status_codes || [],
    cache_ttl_seconds: link.cache_ttl_seconds || 0,
    expires_at: link.expires_at || null,
    active,
    rules: (link.rules || []).map(rule => ({ ...rule }))
  }
}

function targetSummary(target: RedirectTarget) {
  if (target.type === 'plugin') {
    const name = pluginNames.value[target.plugin_id || ''] || target.plugin_id || '未知插件'
    const path = typeof target.config?.path === 'string' ? target.config.path : ''
    return path ? `${name} · ${path}` : `插件目标 · ${name}`
  }
  return target.url || ''
}

function primaryTargetSummary(link: Link) {
  const target = link.targets?.[0]
  return target ? targetSummary(target) : link.destination_url || '-'
}

async function toggleActive(link: Link, active: boolean) {
  if (switchingIds.has(link.id)) return
  switchingIds.add(link.id)
  try {
    const response = await api.put<Link>('/links/' + link.id, buildUpdatePayload(link, active))
    const index = admin.links.findIndex(item => item.id === link.id)
    if (index !== -1) admin.links[index] = response.data
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '切换短链状态失败')
  } finally {
    switchingIds.delete(link.id)
  }
}

async function remove(link: Link) {
  try {
    await ElMessageBox.confirm('删除后短链将立即失效，确认删除吗？', '删除短链', { type: 'warning' })
  } catch {
    return
  }
  try {
    await api.delete('/links/' + link.id)
    await admin.refresh()
    ElMessage.success('短链已删除')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '删除短链失败')
  }
}
</script>

<template>
  <div class="page-view">
    <el-card shadow="never">
      <template #header><div class="card-header"><el-text type="info" size="small">支持多目标负载均衡、主备探测及 GeoIP、UA、Referer 规则</el-text><el-button type="primary" @click="openCreate">新建短链</el-button></div></template>
      <el-table :data="pagedLinks" v-loading="admin.loading" stripe>
        <el-table-column label="短码" width="170">
          <template #default="scope">
            <el-space :size="6" wrap>
              <el-link :href="scope.row.short_url" target="_blank" type="primary">{{ scope.row.code }}</el-link>
              <el-tag v-if="scope.row.domain" size="small" type="info" effect="plain">{{ scope.row.domain }}</el-tag>
            </el-space>
          </template>
        </el-table-column>
        <el-table-column label="主目标地址" min-width="260" show-overflow-tooltip><template #default="scope">{{ primaryTargetSummary(scope.row) }}</template></el-table-column>
        <el-table-column label="分发" width="140"><template #default="scope"><el-tag v-if="scope.row.routing_mode === 'round_robin'" size="small" type="success" effect="plain">{{ scope.row.probe_enabled ? '负载均衡探测' : '负载均衡' }} ×{{ scope.row.targets.length }}</el-tag><el-tag v-else-if="scope.row.routing_mode === 'failover'" size="small" type="warning" effect="plain">主备探测 ×{{ scope.row.targets.length }}</el-tag><el-tag v-else size="small" effect="plain">单目标</el-tag></template></el-table-column>
        <el-table-column label="规则" width="90"><template #default="scope"><el-tag size="small" effect="plain">{{ scope.row.rules.length }} 条</el-tag></template></el-table-column>
        <el-table-column label="状态" width="100"><template #default="scope"><el-switch :model-value="scope.row.active" :loading="switchingIds.has(scope.row.id)" :width="56" inline-prompt active-text="启用" inactive-text="停用" @change="value => toggleActive(scope.row, Boolean(value))" /></template></el-table-column>
        <el-table-column prop="created_at" label="创建时间" width="180"><template #default="scope">{{ new Date(scope.row.created_at).toLocaleString('zh-CN') }}</template></el-table-column>
        <el-table-column label="操作" width="150" fixed="right"><template #default="scope"><el-space><el-button link type="primary" @click="openEdit(scope.row)">编辑</el-button><el-button link type="danger" @click="remove(scope.row)">删除</el-button></el-space></template></el-table-column>
        <template #empty><el-empty description="暂无短链" /></template>
      </el-table>
      <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="admin.links.length" />
    </el-card>
    <LinkFormDialog v-model="dialogVisible" :link="editingLink" @saved="editingLink = undefined" />
  </div>
</template>

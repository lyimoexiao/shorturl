<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import { api, type APIKey } from '../api'
import { useAdminStore } from '../stores/admin'
import TablePagination from './TablePagination.vue'

const admin = useAdminStore()
const saving = ref(false)
const createVisible = ref(false)
const keyResultVisible = ref(false)
const newlyCreatedKey = ref('')
const formRef = ref<FormInstance>()
const form = reactive({ name: '' })
const rules: FormRules = { name: [{ required: true, message: '请输入密钥名称', trigger: 'blur' }] }
const currentPage = ref(1)
const pageSize = ref(10)
const pagedKeys = computed(() => admin.apiKeys.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))

watch(() => admin.apiKeys.length, () => { currentPage.value = 1 })

function openCreate() {
  form.name = ''
  createVisible.value = true
}

async function createKey() {
  if (!await formRef.value?.validate().catch(() => false)) return
  saving.value = true
  try {
    const response = await api.post('/api-keys', form)
    newlyCreatedKey.value = response.data.key
    form.name = ''
    createVisible.value = false
    keyResultVisible.value = true
    await admin.refresh()
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '创建 API Key 失败')
  } finally {
    saving.value = false
  }
}

async function revoke(key: APIKey) {
  try {
    await ElMessageBox.confirm('撤销后该密钥立即失效，确认继续吗？', '撤销 API Key', { type: 'warning' })
  } catch {
    return
  }
  try {
    await api.post('/api-keys/' + key.id + '/revoke')
    await admin.refresh()
    ElMessage.success('API Key 已撤销')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '撤销 API Key 失败')
  }
}

async function remove(key: APIKey) {
  try {
    await ElMessageBox.confirm('删除后该密钥记录无法恢复，确认删除吗？', '删除 API Key', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' })
  } catch {
    return
  }
  try {
    await api.delete('/api-keys/' + key.id)
    await admin.refresh()
    ElMessage.success('API Key 已删除')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '删除 API Key 失败')
  }
}
</script>

<template>
  <div class="page-view">
    <el-card shadow="never">
      <template #header><div class="card-header"><div><strong>API Key 管理</strong><el-text type="info" size="small">用于脚本和自动化服务访问 API</el-text></div><el-button type="primary" @click="openCreate">新增 API Key</el-button></div></template>
      <el-table :data="pagedKeys" v-loading="admin.loading" stripe><el-table-column prop="name" label="名称" /><el-table-column prop="prefix" label="前缀" width="140"><template #default="scope"><el-text tag="code">{{ scope.row.prefix }}…</el-text></template></el-table-column><el-table-column prop="created_at" label="创建时间"><template #default="scope">{{ new Date(scope.row.created_at).toLocaleString('zh-CN') }}</template></el-table-column><el-table-column prop="last_used_at" label="最后使用"><template #default="scope">{{ scope.row.last_used_at ? new Date(scope.row.last_used_at).toLocaleString('zh-CN') : '-' }}</template></el-table-column><el-table-column label="状态" width="100"><template #default="scope"><el-tag :type="scope.row.revoked_at ? 'info' : 'success'" size="small">{{ scope.row.revoked_at ? '已撤销' : '有效' }}</el-tag></template></el-table-column><el-table-column label="操作" width="110"><template #default="scope"><el-button v-if="!scope.row.revoked_at" link type="warning" @click="revoke(scope.row)">撤销</el-button><el-button v-else link type="danger" @click="remove(scope.row)">删除</el-button></template></el-table-column><template #empty><el-empty description="暂无 API Key" /></template></el-table>
      <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="admin.apiKeys.length" />
    </el-card>
    <el-dialog v-model="createVisible" title="新增 API Key" width="460px" destroy-on-close>
      <el-form ref="formRef" :model="form" :rules="rules" label-position="top" status-icon @submit.prevent="createKey">
        <el-form-item label="密钥名称" prop="name"><el-input v-model="form.name" placeholder="例如：CI 发布服务" autocomplete="off" /></el-form-item>
      </el-form>
      <template #footer><el-button @click="createVisible = false">取消</el-button><el-button type="primary" :loading="saving" @click="createKey">创建密钥</el-button></template>
    </el-dialog>
    <el-dialog v-model="keyResultVisible" title="API Key 创建成功" width="560px" @closed="newlyCreatedKey = ''">
      <el-alert title="密钥只会显示一次，请立即复制保存" type="warning" show-icon :closable="false"><template #default><el-text tag="code" style="display: block; margin-top: 8px; word-break: break-all; white-space: normal">{{ newlyCreatedKey }}</el-text></template></el-alert>
      <template #footer><el-button type="primary" @click="keyResultVisible = false">我已保存</el-button></template>
    </el-dialog>
  </div>
</template>

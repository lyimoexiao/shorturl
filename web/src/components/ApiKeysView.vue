<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import { api, type APIKey } from '../api'
import { useAdminStore } from '../stores/admin'
import TablePagination from './TablePagination.vue'

const admin = useAdminStore()
const newlyCreatedKey = ref('')
const formRef = ref<FormInstance>()
const form = reactive({ name: '' })
const rules: FormRules = { name: [{ required: true, message: '请输入密钥名称', trigger: 'blur' }] }
const currentPage = ref(1)
const pageSize = ref(10)
const pagedKeys = computed(() => admin.apiKeys.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))

watch(() => admin.apiKeys.length, () => { currentPage.value = 1 })

async function createKey() {
  if (!await formRef.value?.validate().catch(() => false)) return
  const response = await api.post('/api-keys', form)
  newlyCreatedKey.value = response.data.key
  form.name = ''
  await admin.refresh()
}

async function revoke(key: APIKey) {
  await ElMessageBox.confirm('撤销后该密钥立即失效，确认继续吗？', '撤销 API Key', { type: 'warning' })
  await api.delete('/api-keys/' + key.id)
  await admin.refresh()
  ElMessage.success('API Key 已撤销')
}
</script>

<template>
  <div class="page-view">
    <el-card shadow="never" class="section-card"><template #header><span>创建 API Key</span></template><el-form ref="formRef" :model="form" :rules="rules" inline @submit.prevent="createKey"><el-form-item label="名称" prop="name"><el-input v-model="form.name" placeholder="例如：CI 发布服务" /></el-form-item><el-form-item><el-button type="primary" @click="createKey">创建密钥</el-button></el-form-item></el-form><el-alert v-if="newlyCreatedKey" title="新密钥只会显示一次，请立即复制保存" type="warning" show-icon closable @close="newlyCreatedKey = ''"><template #default><el-text>{{ newlyCreatedKey }}</el-text></template></el-alert></el-card>
    <el-card shadow="never"><template #header><span>密钥列表</span></template><el-table :data="pagedKeys" stripe><el-table-column prop="name" label="名称" /><el-table-column prop="prefix" label="前缀" width="140"><template #default="scope"><el-text tag="code">{{ scope.row.prefix }}…</el-text></template></el-table-column><el-table-column prop="created_at" label="创建时间"><template #default="scope">{{ new Date(scope.row.created_at).toLocaleString('zh-CN') }}</template></el-table-column><el-table-column prop="last_used_at" label="最后使用"><template #default="scope">{{ scope.row.last_used_at ? new Date(scope.row.last_used_at).toLocaleString('zh-CN') : '-' }}</template></el-table-column><el-table-column label="状态" width="100"><template #default="scope"><el-tag :type="scope.row.revoked_at ? 'info' : 'success'" size="small">{{ scope.row.revoked_at ? '已撤销' : '有效' }}</el-tag></template></el-table-column><el-table-column label="操作" width="100"><template #default="scope"><el-button v-if="!scope.row.revoked_at" link type="danger" @click="revoke(scope.row)">撤销</el-button></template></el-table-column><template #empty><el-empty description="暂无 API Key" /></template></el-table><TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="admin.apiKeys.length" /></el-card>
  </div>
</template>

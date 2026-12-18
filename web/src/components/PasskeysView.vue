<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import { api, type Passkey } from '../api'
import { createPasskeyCredential, resolvePasskeyError, type PasskeyCreationOptionsJSON, type PasskeyOptionsResponse } from '../webauthn'
import TablePagination from './TablePagination.vue'

const passkeys = ref<Passkey[]>([])
const loading = ref(false)
const saving = ref(false)
const createVisible = ref(false)
const createFormRef = ref<FormInstance>()
const createForm = reactive({ name: '' })
const createRules: FormRules = {
  name: [
    { required: true, message: '请输入 Passkey 名称', trigger: 'blur' },
    { max: 100, message: '名称不能超过 100 个字符', trigger: 'blur' }
  ]
}
const currentPage = ref(1)
const pageSize = ref(10)
const pagedPasskeys = computed(() => passkeys.value.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))

watch(() => passkeys.value.length, () => { currentPage.value = 1 })

function formatTime(value?: string) {
  return value ? new Date(value).toLocaleString('zh-CN') : '-'
}

function rowNumber(index: number) {
  return (currentPage.value - 1) * pageSize.value + index + 1
}

function syncLabel(passkey: Passkey) {
  if (passkey.backup_state)
    return '已同步'
  if (passkey.backup_eligible)
    return '可同步'
  return '仅本设备'
}

async function loadPasskeys() {
  loading.value = true
  try {
    const response = await api.get<Passkey[]>('/auth/passkeys')
    passkeys.value = response.data
  } catch (error: unknown) {
    ElMessage.error(resolvePasskeyError(error, '加载 Passkey 失败'))
  } finally {
    loading.value = false
  }
}

function openCreate() {
  createForm.name = ''
  createVisible.value = true
}

async function createPasskey() {
  try {
    await createFormRef.value?.validate()
  } catch {
    return
  }
  saving.value = true
  try {
    const optionsResponse = await api.post<PasskeyOptionsResponse<PasskeyCreationOptionsJSON>>('/auth/passkeys/register/options')
    const credential = await createPasskeyCredential(optionsResponse.data.options)
    await api.post(`/auth/passkeys/register/verify?challenge_id=${encodeURIComponent(optionsResponse.data.challenge_id)}`, {
      name: createForm.name.trim(),
      credential
    })
    createVisible.value = false
    await loadPasskeys()
    ElMessage.success('Passkey 已添加')
  } catch (error: unknown) {
    ElMessage.error(resolvePasskeyError(error, '添加 Passkey 失败'))
  } finally {
    saving.value = false
  }
}

async function deletePasskey(passkey: Passkey) {
  try {
    await ElMessageBox.confirm(`删除 Passkey「${passkey.name}」后将无法用于登录，确认继续吗？`, '删除 Passkey', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消'
    })
  } catch {
    return
  }
  try {
    await api.delete('/auth/passkeys/' + passkey.id)
    await loadPasskeys()
    ElMessage.success('Passkey 已删除')
  } catch (error: unknown) {
    ElMessage.error(resolvePasskeyError(error, '删除 Passkey 失败'))
  }
}

onMounted(loadPasskeys)
</script>

<template>
  <div class="page-view">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <el-text type="info" size="small">管理当前账号用于免密登录的 Passkey 凭据</el-text>
          <el-button type="primary" @click="openCreate">添加 Passkey</el-button>
        </div>
      </template>
      <el-table :data="pagedPasskeys" v-loading="loading" stripe>
        <el-table-column label="序号" width="80">
          <template #default="scope">{{ rowNumber(scope.$index) }}</template>
        </el-table-column>
        <el-table-column prop="name" label="名称" min-width="200" show-overflow-tooltip />
        <el-table-column label="同步状态" width="120">
          <template #default="scope">
            <el-tag :type="scope.row.backup_state ? 'success' : scope.row.backup_eligible ? 'primary' : 'info'" size="small" effect="plain">
              {{ syncLabel(scope.row) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="created_at" label="创建时间" width="190">
          <template #default="scope">{{ formatTime(scope.row.created_at) }}</template>
        </el-table-column>
        <el-table-column prop="last_used_at" label="最近使用" width="190">
          <template #default="scope">{{ formatTime(scope.row.last_used_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="110" fixed="right">
          <template #default="scope">
            <el-button link type="danger" @click="deletePasskey(scope.row)">删除</el-button>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty description="暂无 Passkey，添加后即可免密登录" />
        </template>
      </el-table>
      <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="passkeys.length" />
    </el-card>

    <el-dialog v-model="createVisible" title="添加 Passkey" width="480px" destroy-on-close>
      <el-form ref="createFormRef" :model="createForm" :rules="createRules" label-position="top" status-icon @submit.prevent="createPasskey">
        <el-form-item label="Passkey 名称" prop="name">
          <el-input v-model="createForm.name" placeholder="例如 MacBook Touch ID" maxlength="100" show-word-limit clearable />
        </el-form-item>
        <el-text type="info" size="small">点击“继续”后，浏览器会调用系统或密码管理器创建 Passkey，需要完成指纹、面容或 PIN 验证。</el-text>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="createPasskey">继续</el-button>
      </template>
    </el-dialog>
  </div>
</template>

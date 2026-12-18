<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import { api, type User } from '../api'
import { useAdminStore } from '../stores/admin'
import { useSessionStore } from '../stores/session'
import TablePagination from './TablePagination.vue'

const admin = useAdminStore()
const session = useSessionStore()
const saving = ref(false)
const createVisible = ref(false)
const editVisible = ref(false)
const editingUser = ref<User>()
const createFormRef = ref<FormInstance>()
const editFormRef = ref<FormInstance>()
const createForm = reactive({ username: '', password: '', role: 'member' })
const editForm = reactive({ password: '', role: 'member', active: true })
const minPasswordLength = computed(() => Math.max(8, admin.settings.password_min_length || 8))
const createRules = computed<FormRules>(() => ({
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [
    { required: true, message: '请输入初始密码', trigger: 'blur' },
    { min: minPasswordLength.value, message: `密码至少 ${minPasswordLength.value} 位`, trigger: 'blur' }
  ],
  role: [{ required: true, message: '请选择角色', trigger: 'change' }]
}))
const editRules = computed<FormRules>(() => ({
  password: [{
    validator: (_rule, value: string, callback) => {
      if (value && value.length < minPasswordLength.value) callback(new Error(`密码至少 ${minPasswordLength.value} 位`))
      else callback()
    },
    trigger: 'blur'
  }],
  role: [{ required: true, message: '请选择角色', trigger: 'change' }]
}))
const currentPage = ref(1)
const pageSize = ref(10)
const pagedUsers = computed(() => admin.users.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))

watch(() => admin.users.length, () => { currentPage.value = 1 })

function openCreate() {
  Object.assign(createForm, { username: '', password: '', role: 'member' })
  createVisible.value = true
}

function openEdit(user: User) {
  editingUser.value = user
  Object.assign(editForm, { password: '', role: user.role, active: user.active })
  editVisible.value = true
}

async function createUser() {
  try {
    await createFormRef.value?.validate()
  } catch {
    return
  }
  saving.value = true
  try {
    await api.post('/users', createForm)
    createVisible.value = false
    await admin.loadAll(true)
    ElMessage.success('用户已创建')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '创建用户失败')
  } finally {
    saving.value = false
  }
}

async function updateUser() {
  if (!editingUser.value) return
  try {
    await editFormRef.value?.validate()
  } catch {
    return
  }
  saving.value = true
  try {
    await api.put('/users/' + editingUser.value.id, {
      password: editForm.password || undefined,
      role: editForm.role,
      active: editForm.active
    })
    editVisible.value = false
    await admin.loadAll(true)
    ElMessage.success('用户信息已更新')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '更新用户失败')
  } finally {
    saving.value = false
  }
}

async function deleteUser(user: User) {
  try {
    await ElMessageBox.confirm('删除用户会同时删除其短链、API Key 和登录会话，确认继续吗？', '删除用户', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' })
  } catch {
    return
  }
  try {
    await api.delete('/users/' + user.id)
    await admin.loadAll(true)
    ElMessage.success('用户已删除')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '删除用户失败')
  }
}
</script>

<template>
  <div class="page-view">
    <el-card shadow="never">
      <template #header><div class="card-header"><el-text type="info" size="small">管理成员、角色和登录状态</el-text><el-button type="primary" @click="openCreate">新增用户</el-button></div></template>
      <el-table :data="pagedUsers" stripe>
        <el-table-column prop="username" label="用户名" min-width="180" />
        <el-table-column prop="role" label="角色" width="120"><template #default="scope"><el-tag effect="plain">{{ scope.row.role }}</el-tag></template></el-table-column>
        <el-table-column label="状态" width="100"><template #default="scope"><el-tag :type="scope.row.active ? 'success' : 'info'" size="small">{{ scope.row.active ? '正常' : '停用' }}</el-tag></template></el-table-column>
        <el-table-column prop="created_at" label="创建时间" width="190"><template #default="scope">{{ new Date(scope.row.created_at).toLocaleString('zh-CN') }}</template></el-table-column>
        <el-table-column label="操作" width="180" fixed="right"><template #default="scope"><el-space><el-button link type="primary" @click="openEdit(scope.row)">编辑</el-button><el-button link type="danger" :disabled="scope.row.id === session.user?.id" @click="deleteUser(scope.row)">删除</el-button></el-space></template></el-table-column>
        <template #empty><el-empty description="暂无用户" /></template>
      </el-table>
      <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="admin.users.length" />
    </el-card>

    <el-dialog v-model="createVisible" title="新增用户" width="480px" destroy-on-close>
      <el-form ref="createFormRef" :model="createForm" :rules="createRules" label-position="top" status-icon>
        <el-form-item label="用户名" prop="username"><el-input v-model="createForm.username" autocomplete="off" /></el-form-item>
        <el-form-item label="初始密码" prop="password"><el-input v-model="createForm.password" type="password" show-password :placeholder="`至少 ${minPasswordLength} 位`" autocomplete="new-password" /></el-form-item>
        <el-form-item label="角色" prop="role"><el-select v-model="createForm.role" style="width: 100%"><el-option label="成员" value="member" /><el-option label="管理员" value="admin" /></el-select></el-form-item>
      </el-form>
      <template #footer><el-button @click="createVisible = false">取消</el-button><el-button type="primary" :loading="saving" @click="createUser">创建用户</el-button></template>
    </el-dialog>

    <el-dialog v-model="editVisible" title="编辑用户" width="480px" destroy-on-close>
      <el-form ref="editFormRef" :model="editForm" :rules="editRules" label-position="top" status-icon>
        <el-form-item label="用户名"><el-input :model-value="editingUser?.username" disabled /></el-form-item>
        <el-form-item label="新密码" prop="password"><el-input v-model="editForm.password" type="password" show-password autocomplete="new-password" :placeholder="`留空表示不修改，至少 ${minPasswordLength} 位`" /></el-form-item>
        <el-form-item label="角色" prop="role"><el-select v-model="editForm.role" style="width: 100%"><el-option label="成员" value="member" /><el-option label="管理员" value="admin" /></el-select></el-form-item>
        <el-form-item label="账号状态"><el-switch v-model="editForm.active" active-text="启用" inactive-text="停用" /></el-form-item>
      </el-form>
      <template #footer><el-button @click="editVisible = false">取消</el-button><el-button type="primary" :loading="saving" @click="updateUser">保存修改</el-button></template>
    </el-dialog>
  </div>
</template>

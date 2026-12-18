<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { api } from '../api'
import { useAdminStore } from '../stores/admin'
import TablePagination from './TablePagination.vue'

const admin = useAdminStore()
const form = reactive({ username: '', password: '', role: 'member' })
const formRef = ref<FormInstance>()
const rules: FormRules = {
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [
    { required: true, message: '请输入初始密码', trigger: 'blur' },
    { min: 8, message: '密码至少 8 位', trigger: 'blur' }
  ],
  role: [{ required: true, message: '请选择角色', trigger: 'change' }]
}
const currentPage = ref(1)
const pageSize = ref(10)
const pagedUsers = computed(() => admin.users.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))

watch(() => admin.users.length, () => { currentPage.value = 1 })

async function createUser() {
  if (!await formRef.value?.validate().catch(() => false)) return
  try {
    await api.post('/users', form)
    Object.assign(form, { username: '', password: '', role: 'member' })
    await admin.loadAll(true)
    ElMessage.success('用户已创建')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '创建用户失败')
  }
}
</script>

<template>
  <div class="page-view">
    <el-card shadow="never" class="section-card">
      <template #header><span>新增用户</span></template>
      <el-form ref="formRef" :model="form" :rules="rules" inline @submit.prevent="createUser"><el-form-item label="用户名" prop="username"><el-input v-model="form.username" placeholder="用户名" /></el-form-item><el-form-item label="初始密码" prop="password"><el-input v-model="form.password" type="password" show-password placeholder="至少 8 位" /></el-form-item><el-form-item label="角色" prop="role"><el-select v-model="form.role" style="width: 140px"><el-option label="成员" value="member" /><el-option label="管理员" value="admin" /></el-select></el-form-item><el-form-item><el-button type="primary" @click="createUser">创建用户</el-button></el-form-item></el-form>
    </el-card>
    <el-card shadow="never"><template #header><span>用户列表</span></template><el-table :data="pagedUsers" stripe><el-table-column prop="username" label="用户名" /><el-table-column prop="role" label="角色" width="120"><template #default="scope"><el-tag effect="plain">{{ scope.row.role }}</el-tag></template></el-table-column><el-table-column label="状态" width="100"><template #default="scope"><el-tag :type="scope.row.active ? 'success' : 'info'" size="small">{{ scope.row.active ? '正常' : '停用' }}</el-tag></template></el-table-column><el-table-column prop="created_at" label="创建时间"><template #default="scope">{{ new Date(scope.row.created_at).toLocaleString('zh-CN') }}</template></el-table-column><template #empty><el-empty description="暂无用户" /></template></el-table><TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="admin.users.length" /></el-card>
  </div>
</template>

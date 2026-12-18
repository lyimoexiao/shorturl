<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { useRouter } from 'vue-router'
import { useSessionStore } from '../stores/session'

const session = useSessionStore()
const router = useRouter()
const form = reactive({ username: 'admin', password: '' })
const formRef = ref<FormInstance>()
const rules: FormRules = {
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }]
}

async function submit() {
  if (!await formRef.value?.validate().catch(() => false)) return
  try {
    await session.login(form.username, form.password)
    await router.push({ name: 'overview' })
  } catch {
    ElMessage.error('用户名或密码错误')
  }
}
</script>

<template>
  <main class="login-page">
    <el-card class="login-card" shadow="never">
      <div class="login-brand"><span class="brand-mark">SU</span><span><strong>ShortURL</strong><small>Control Plane</small></span></div>
      <el-divider />
      <el-text type="info" size="small">SHORTURL CONTROL PLANE</el-text>
      <h1>短链管理后台</h1>
      <p class="login-description">集中管理短链、访问规则与审计数据</p>
      <el-form ref="formRef" :model="form" :rules="rules" label-position="top" status-icon scroll-to-error @submit.prevent="submit">
        <el-form-item label="用户名" prop="username"><el-input v-model="form.username" autocomplete="username" /></el-form-item>
        <el-form-item label="密码" prop="password"><el-input v-model="form.password" type="password" show-password autocomplete="current-password" @keyup.enter="submit" /></el-form-item>
        <el-button type="primary" native-type="submit" :loading="session.loading" class="login-submit">登录后台</el-button>
      </el-form>
    </el-card>
  </main>
</template>

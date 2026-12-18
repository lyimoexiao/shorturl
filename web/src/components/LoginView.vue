<script setup lang="ts">
import { Key, Link, Lock, Moon, Sunny, User } from '@element-plus/icons-vue'
import { computed, reactive, ref } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { useRouter } from 'vue-router'
import { useSessionStore } from '../stores/session'
import { useThemeStore } from '../stores/theme'
import { resolvePasskeyError } from '../webauthn'

const session = useSessionStore()
const theme = useThemeStore()
const router = useRouter()
const form = reactive({ username: 'admin', password: '' })
const formRef = ref<FormInstance>()
const themeToggleLabel = computed(() => theme.isDark ? '切换至亮色模式' : '切换至暗色模式')
const rules: FormRules = {
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }]
}

async function submit() {
  if (session.loading) return
  if (!await formRef.value?.validate().catch(() => false)) return
  try {
    await session.login(form.username, form.password)
    await router.push({ name: 'overview' })
  } catch (error: any) {
    const message = error?.response?.data?.error
    ElMessage.error(message === 'invalid credentials' ? '用户名或密码错误' : message || '登录失败，请稍后重试')
  }
}

async function passkeyLogin() {
  if (session.loading || session.passkeyLoading) return
  try {
    await session.loginWithPasskey()
    await router.push({ name: 'overview' })
    ElMessage.success('Passkey 登录成功')
  } catch (error) {
    ElMessage.error(resolvePasskeyError(error, 'Passkey 登录失败，请重试'))
  }
}
</script>

<template>
  <main class="login-page">
    <div class="login-toolbar">
      <el-tooltip :content="themeToggleLabel" placement="bottom">
        <el-button
          circle
          :icon="theme.isDark ? Sunny : Moon"
          :aria-label="themeToggleLabel"
          @click="theme.toggle()"
        />
      </el-tooltip>
    </div>
    <el-card class="login-card" shadow="always">
      <template #header>
        <div class="login-header">
          <el-avatar :size="44" :icon="Link" class="login-logo" />
          <div class="login-title">
            <h1>ShortURL</h1>
            <el-text type="info" size="small">短链管理后台</el-text>
          </div>
        </div>
      </template>
      <el-form ref="formRef" :model="form" :rules="rules" label-position="top" size="large" status-icon scroll-to-error @submit.prevent="submit">
        <el-form-item label="用户名" prop="username">
          <el-input v-model="form.username" :prefix-icon="User" placeholder="请输入用户名" clearable autocomplete="username" />
        </el-form-item>
        <el-form-item label="密码" prop="password">
          <el-input v-model="form.password" :prefix-icon="Lock" type="password" show-password placeholder="请输入密码" autocomplete="current-password" />
        </el-form-item>
        <el-form-item class="login-actions">
          <el-button type="primary" native-type="submit" :loading="session.loading" :disabled="session.passkeyLoading" class="login-submit">登录</el-button>
        </el-form-item>
        <el-divider class="login-divider">或</el-divider>
        <el-form-item class="login-actions">
          <el-button :icon="Key" :loading="session.passkeyLoading" :disabled="session.loading" class="login-submit" @click="passkeyLogin">使用 Passkey 登录</el-button>
        </el-form-item>
      </el-form>
    </el-card>
  </main>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { api } from '../api'
import { useAdminStore } from '../stores/admin'

const admin = useAdminStore()
const saving = ref(false)
const formRef = ref<FormInstance>()
const form = reactive({
  access_retention_days: admin.settings.access_retention_days,
  audit_retention_days: admin.settings.audit_retention_days,
  session_ttl_hours: admin.settings.session_ttl_hours
})
const rules: FormRules = {
  access_retention_days: [{ required: true, message: '请输入访问记录保留天数', trigger: 'change' }],
  audit_retention_days: [{ required: true, message: '请输入审计日志保留天数', trigger: 'change' }],
  session_ttl_hours: [{ required: true, message: '请输入会话时长', trigger: 'change' }]
}

watch(
  () => [admin.settings.access_retention_days, admin.settings.audit_retention_days, admin.settings.session_ttl_hours],
  ([accessRetention, auditRetention, sessionTTL]) => {
    form.access_retention_days = accessRetention ?? form.access_retention_days
    form.audit_retention_days = auditRetention ?? form.audit_retention_days
    form.session_ttl_hours = sessionTTL ?? form.session_ttl_hours
  }
)

async function save() {
  if (!await formRef.value?.validate().catch(() => false)) return
  saving.value = true
  try {
    await api.put('/settings', {
      access_retention_days: String(form.access_retention_days),
      audit_retention_days: String(form.audit_retention_days),
      session_ttl_hours: String(form.session_ttl_hours)
    })
    Object.assign(admin.settings, form)
    ElMessage.success('设置已保存')
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '保存设置失败')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-card shadow="never" class="settings-card">
    <template #header><div><strong>数据保留策略</strong><div><el-text type="info" size="small">系统会按周期清理超过期限的访问记录、审计日志和过期会话</el-text></div></div></template>
    <el-form ref="formRef" :model="form" :rules="rules" label-width="180px" class="settings-form">
      <el-form-item label="访问记录保留天数" prop="access_retention_days"><el-input-number v-model="form.access_retention_days" :min="1" :max="3650" /></el-form-item>
      <el-form-item label="审计日志保留天数" prop="audit_retention_days"><el-input-number v-model="form.audit_retention_days" :min="1" :max="3650" /></el-form-item>
      <el-form-item label="登录会话时长（小时）" prop="session_ttl_hours"><el-input-number v-model="form.session_ttl_hours" :min="1" :max="720" /></el-form-item>
      <el-form-item><el-button type="primary" :loading="saving" @click="save">保存设置</el-button></el-form-item>
    </el-form>
  </el-card>
</template>

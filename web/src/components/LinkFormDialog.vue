<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { api, type Link, type Rule } from '../api'
import { useAdminStore } from '../stores/admin'
import RuleEditor from './RuleEditor.vue'

const props = defineProps<{ modelValue: boolean; link?: Link }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; saved: [] }>()
const admin = useAdminStore()
const formRef = ref<FormInstance>()
const form = reactive({ code: '', destination_url: '', expires_at: '', active: true, rules: [] as Rule[] })
const rules: FormRules = {
  destination_url: [{ required: true, message: '请输入目标 URL', trigger: 'blur' }]
}

watch(() => [props.modelValue, props.link], () => {
  if (!props.modelValue) return
  Object.assign(form, {
    code: props.link?.code || '',
    destination_url: props.link?.destination_url || '',
    expires_at: props.link?.expires_at ? props.link.expires_at.slice(0, 16) : '',
    active: props.link?.active ?? true,
    rules: (props.link?.rules || []).map(rule => ({ ...rule }))
  })
}, { immediate: true })

function close() {
  emit('update:modelValue', false)
}

async function save() {
  try {
    await formRef.value?.validate()
  } catch {
    return
  }
  for (const [index, rule] of form.rules.entries()) {
    if (rule.type === 'geo' && !rule.country_code) {
      ElMessage.warning('请为规则 ' + (index + 1) + ' 选择国家或地区')
      return
    }
    if (rule.type !== 'geo' && !rule.pattern) {
      ElMessage.warning('请为规则 ' + (index + 1) + ' 填写匹配内容')
      return
    }
  }
  const payload = {
    code: form.code,
    destination_url: form.destination_url,
    expires_at: form.expires_at ? new Date(form.expires_at).toISOString() : null,
    active: form.active,
    rules: form.rules
  }
  if (props.link) await api.put('/links/' + props.link.id, payload)
  else await api.post('/links', payload)
  await admin.refresh()
  ElMessage.success('短链已保存')
  emit('saved')
  close()
}
</script>

<template>
  <el-dialog :model-value="modelValue" :title="link ? '编辑短链' : '新建短链'" width="680px" destroy-on-close @update:model-value="emit('update:modelValue', $event)">
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top">
      <el-form-item label="目标 URL" prop="destination_url"><el-input v-model="form.destination_url" placeholder="https://example.com/landing" /></el-form-item>
      <el-row :gutter="16"><el-col :span="12"><el-form-item label="自定义短码"><el-input v-model="form.code" placeholder="留空自动生成" /></el-form-item></el-col><el-col :span="12"><el-form-item label="过期时间"><el-date-picker v-model="form.expires_at" type="datetime" value-format="YYYY-MM-DDTHH:mm" placeholder="选择过期时间" style="width: 100%" /></el-form-item></el-col></el-row>
      <RuleEditor v-model="form.rules" />
      <el-checkbox v-model="form.active">启用短链</el-checkbox>
    </el-form>
    <template #footer><el-button @click="close">取消</el-button><el-button type="primary" :loading="admin.loading" @click="save">保存</el-button></template>
  </el-dialog>
</template>

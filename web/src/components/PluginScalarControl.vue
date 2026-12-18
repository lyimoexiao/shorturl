<script setup lang="ts">
import { computed } from 'vue'
import type { PluginField } from '../api'
import type { PluginScalarValue } from '../pluginFields'

const props = defineProps<{
  field: PluginField
  modelValue: PluginScalarValue
  placeholder?: string
  disabled?: boolean
}>()
const emit = defineEmits<{ 'update:modelValue': [value: PluginScalarValue] }>()

const textValue = computed({
  get: () => typeof props.modelValue === 'string' ? props.modelValue : '',
  set: (value: string) => emit('update:modelValue', value)
})
const numberValue = computed({
  get: () => typeof props.modelValue === 'number' ? props.modelValue : undefined,
  set: (value: number | undefined) => emit('update:modelValue', value)
})
const booleanValue = computed({
  get: () => Boolean(props.modelValue),
  set: (value: boolean) => emit('update:modelValue', value)
})
const inputPlaceholder = computed(() => props.placeholder ?? props.field.placeholder ?? `请输入${props.field.label}`)
</script>

<template>
  <el-switch v-if="field.type === 'boolean'" v-model="booleanValue" :disabled="disabled" :aria-label="field.label" />
  <el-select v-else-if="field.type === 'select'" v-model="textValue" :placeholder="inputPlaceholder" :disabled="disabled" clearable style="width: 100%">
    <el-option v-for="option in field.options || []" :key="option.value" :label="option.label" :value="option.value" />
  </el-select>
  <el-input-number
    v-else-if="field.type === 'number' || field.type === 'integer'"
    v-model="numberValue"
    :min="field.min"
    :max="field.max"
    :step="field.type === 'integer' ? 1 : undefined"
    :precision="field.type === 'integer' ? 0 : undefined"
    :placeholder="inputPlaceholder"
    :disabled="disabled"
    controls-position="right"
    class="plugin-number-control"
    style="width: 100%"
  />
  <el-input
    v-else-if="field.rows && field.rows > 0"
    v-model="textValue"
    type="textarea"
    :rows="field.rows"
    :placeholder="inputPlaceholder"
    :disabled="disabled"
  />
  <el-input
    v-else
    v-model="textValue"
    :type="field.secret ? 'password' : 'text'"
    :show-password="Boolean(field.secret)"
    :placeholder="inputPlaceholder"
    :disabled="disabled"
    :autocomplete="field.secret ? 'new-password' : 'off'"
  />
</template>

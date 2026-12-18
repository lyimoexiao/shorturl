<script setup lang="ts">
import type { PluginField } from '../api'
import type { PluginFormValue, PluginListItem, PluginScalarValue } from '../pluginFields'
import PluginListField from './PluginListField.vue'
import PluginScalarControl from './PluginScalarControl.vue'

const props = defineProps<{
  field: PluginField
  modelValue: PluginFormValue
  placeholder?: string
  disabled?: boolean
  configuredSecrets?: Record<string, boolean>
  clearSecrets?: Record<string, boolean>
}>()
const emit = defineEmits<{
  'update:modelValue': [value: PluginFormValue]
  'update:clearSecret': [path: string, value: boolean]
}>()

function listValue(): PluginListItem[] {
  return Array.isArray(props.modelValue) ? props.modelValue : []
}
</script>

<template>
  <PluginListField
    v-if="field.type === 'list'"
    :field="field"
    :model-value="listValue()"
    :disabled="disabled"
    :configured-secrets="configuredSecrets"
    :clear-secrets="clearSecrets"
    @update:model-value="value => emit('update:modelValue', value)"
    @update:clear-secret="(path, value) => emit('update:clearSecret', path, value)"
  />
  <PluginScalarControl
    v-else
    :field="field"
    :model-value="modelValue as PluginScalarValue"
    :placeholder="placeholder"
    :disabled="disabled"
    @update:model-value="value => emit('update:modelValue', value)"
  />
</template>

<script setup lang="ts">
import { ArrowDown, ArrowUp, Delete, Plus } from '@element-plus/icons-vue'
import type { PluginField } from '../api'
import { createListItem, type PluginListItem } from '../pluginFields'
import PluginScalarControl from './PluginScalarControl.vue'

const props = defineProps<{
  field: PluginField
  modelValue: PluginListItem[]
  disabled?: boolean
  configuredSecrets?: Record<string, boolean>
  clearSecrets?: Record<string, boolean>
}>()
const emit = defineEmits<{
  'update:modelValue': [value: PluginListItem[]]
  'update:clearSecret': [path: string, value: boolean]
}>()

function itemKey(item: PluginListItem) {
  const raw = item[props.field.item_key_field || ''] ?? ''
  return typeof raw === 'string' ? raw.trim() : String(raw)
}

function secretPath(item: PluginListItem, sub: PluginField) {
  return `${props.field.key}.${itemKey(item)}.${sub.key}`
}

function updateField(index: number, key: string, value: PluginListItem[string]) {
  emit('update:modelValue', props.modelValue.map((item, itemIndex) =>
    itemIndex === index ? { ...item, [key]: value } : item))
}

function addItem() {
  if (props.modelValue.length >= (props.field.max_items ?? 32)) return
  emit('update:modelValue', [...props.modelValue, createListItem(props.field)])
}

function removeItem(index: number) {
  if (props.modelValue.length <= (props.field.min_items ?? 0)) return
  emit('update:modelValue', props.modelValue.filter((_item, itemIndex) => itemIndex !== index))
}

function moveItem(index: number, offset: number) {
  const target = index + offset
  if (target < 0 || target >= props.modelValue.length) return
  const next = [...props.modelValue]
  const [item] = next.splice(index, 1)
  next.splice(target, 0, item)
  emit('update:modelValue', next)
}
</script>

<template>
  <div class="plugin-list-editor">
    <el-empty v-if="modelValue.length === 0" :image-size="64" description="暂未添加配置项" />
    <el-card v-for="(item, index) in modelValue" :key="index" shadow="never" class="plugin-list-item">
      <template #header>
        <div class="plugin-list-item-header">
          <div class="plugin-list-item-title">
            <el-tag size="small" effect="plain" type="info">#{{ index + 1 }}</el-tag>
            <strong>{{ itemKey(item) || `${field.label} ${index + 1}` }}</strong>
          </div>
          <el-space :size="4">
            <el-button circle text :icon="ArrowUp" :disabled="disabled || index === 0" aria-label="上移" @click="moveItem(index, -1)" />
            <el-button circle text :icon="ArrowDown" :disabled="disabled || index === modelValue.length - 1" aria-label="下移" @click="moveItem(index, 1)" />
            <el-button
              circle
              text
              type="danger"
              :icon="Delete"
              :disabled="disabled || modelValue.length <= (field.min_items ?? 0)"
              aria-label="删除"
              @click="removeItem(index)"
            />
          </el-space>
        </div>
      </template>
      <el-row :gutter="12">
        <el-col v-for="sub in field.item_fields || []" :key="sub.key" :span="12">
          <div class="plugin-list-field">
            <label class="plugin-list-field-label">
              <span>{{ sub.label }}</span>
              <el-tag
                v-if="sub.secret"
                :type="configuredSecrets?.[secretPath(item, sub)] ? 'success' : 'info'"
                size="small"
                effect="plain"
              >
                {{ configuredSecrets?.[secretPath(item, sub)] ? '已配置' : '未配置' }}
              </el-tag>
            </label>
            <PluginScalarControl
              :model-value="item[sub.key]"
              :field="sub"
              :disabled="disabled || Boolean(sub.secret && clearSecrets?.[secretPath(item, sub)])"
              :placeholder="sub.secret ? (configuredSecrets?.[secretPath(item, sub)] ? '已配置，留空保持当前值' : `请输入${sub.label}`) : undefined"
              @update:model-value="value => updateField(index, sub.key, value)"
            />
            <el-text v-if="sub.description" type="info" size="small">{{ sub.description }}</el-text>
            <el-checkbox
              v-if="sub.secret && configuredSecrets?.[secretPath(item, sub)] && !sub.required"
              :model-value="Boolean(clearSecrets?.[secretPath(item, sub)])"
              class="plugin-secret-clear"
              @update:model-value="value => emit('update:clearSecret', secretPath(item, sub), Boolean(value))"
            >
              清除已保存值
            </el-checkbox>
          </div>
        </el-col>
      </el-row>
    </el-card>
    <div class="plugin-list-footer">
      <el-button
        type="primary"
        plain
        :icon="Plus"
        :disabled="disabled || modelValue.length >= (field.max_items ?? 32)"
        @click="addItem"
      >
        添加{{ field.label }}
      </el-button>
      <el-text type="info" size="small">已配置 {{ modelValue.length }} / {{ field.max_items ?? 32 }} 项</el-text>
    </div>
  </div>
</template>

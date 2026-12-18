<script setup lang="ts">
import { computed } from 'vue'
import { ArrowDown, ArrowUp, Delete, Plus } from '@element-plus/icons-vue'
import type { Rule } from '../api'

const props = defineProps<{ modelValue: Rule[] }>()
const emit = defineEmits<{ 'update:modelValue': [value: Rule[]] }>()

const countries = [
  { label: '中国大陆', value: 'CN' },
  { label: '中国台湾', value: 'TW' },
  { label: '中国香港', value: 'HK' },
  { label: '美国', value: 'US' },
  { label: '日本', value: 'JP' },
  { label: '新加坡', value: 'SG' },
  { label: '韩国', value: 'KR' },
  { label: '英国', value: 'GB' },
  { label: '德国', value: 'DE' },
  { label: '法国', value: 'FR' }
]

const rules = computed(() => props.modelValue)

function updateRules(nextRules: Rule[]) {
  emit('update:modelValue', nextRules)
}

function addRule(type: Rule['type']) {
  const nextRule: Rule = {
    type,
    mode: type === 'geo' ? undefined : 'deny',
    country_code: type === 'geo' ? 'CN' : undefined,
    pattern: type === 'geo' ? undefined : '',
    target_url: '',
    priority: 10
  }
  updateRules([...rules.value, nextRule])
}

function removeRule(index: number) {
  updateRules(rules.value.filter((_, ruleIndex) => ruleIndex !== index))
}

function moveRule(index: number, offset: number) {
  const targetIndex = index + offset
  if (targetIndex < 0 || targetIndex >= rules.value.length) return
  const nextRules = [...rules.value]
  const [rule] = nextRules.splice(index, 1)
  nextRules.splice(targetIndex, 0, rule)
  updateRules(nextRules)
}

function ruleLabel(rule: Rule) {
  if (rule.type === 'geo') return 'GeoIP 地域规则'
  if (rule.type === 'ua') return 'User-Agent 规则'
  return 'Referer 来源规则'
}
</script>

<template>
  <div class="rule-editor">
    <div class="rule-editor-header">
      <div>
        <strong>访问规则</strong>
        <el-text type="info" size="small">按优先级匹配，未命中时使用路由选择结果</el-text>
      </div>
      <el-dropdown split-button type="primary" @click="addRule('geo')">
        <el-icon><Plus /></el-icon>
        添加规则
        <template #dropdown>
          <el-dropdown-menu>
            <el-dropdown-item @click="addRule('geo')">GeoIP 地域</el-dropdown-item>
            <el-dropdown-item @click="addRule('ua')">User-Agent</el-dropdown-item>
            <el-dropdown-item @click="addRule('ref')">Referer 来源</el-dropdown-item>
          </el-dropdown-menu>
        </template>
      </el-dropdown>
    </div>

    <el-empty v-if="!rules.length" description="暂未配置规则，所有访问将使用路由选择结果" :image-size="56" />
    <el-card v-for="(rule, index) in rules" :key="index" shadow="never" class="rule-card">
      <template #header>
        <div class="rule-card-header">
          <el-space>
            <el-tag effect="plain">规则 {{ index + 1 }}</el-tag>
            <span>{{ ruleLabel(rule) }}</span>
          </el-space>
          <el-space>
            <el-button circle text :disabled="index === 0" :icon="ArrowUp" aria-label="上移规则" @click="moveRule(index, -1)" />
            <el-button circle text :disabled="index === rules.length - 1" :icon="ArrowDown" aria-label="下移规则" @click="moveRule(index, 1)" />
            <el-button circle text type="danger" :icon="Delete" aria-label="删除规则" @click="removeRule(index)" />
          </el-space>
        </div>
      </template>

      <el-row :gutter="16">
        <el-col :span="7">
          <el-form-item label="规则类型">
            <el-select v-model="rule.type" style="width: 100%" @change="rule.type === 'geo' ? rule.mode = undefined : rule.mode = rule.mode || 'deny'">
              <el-option label="GeoIP 地域" value="geo" />
              <el-option label="User-Agent" value="ua" />
              <el-option label="Referer 来源" value="ref" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col v-if="rule.type !== 'geo'" :span="5">
          <el-form-item label="匹配动作">
            <el-select v-model="rule.mode" style="width: 100%">
              <el-option label="允许" value="allow" />
              <el-option label="拒绝" value="deny" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="rule.type === 'geo' ? 5 : 4">
          <el-form-item label="优先级">
            <el-input-number v-model="rule.priority" :min="0" :max="9999" controls-position="right" style="width: 100%" />
          </el-form-item>
        </el-col>
        <el-col v-if="rule.type === 'geo'" :span="12">
          <el-form-item label="国家地区">
            <el-select v-model="rule.country_code" filterable allow-create default-first-option style="width: 100%" placeholder="选择 ISO 国家地区代码">
              <el-option v-for="country in countries" :key="country.value" :label="country.label + '（' + country.value + '）'" :value="country.value" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col v-else :span="12">
          <el-form-item :label="rule.type === 'ua' ? 'User-Agent 匹配内容' : 'Referer 匹配内容'">
            <el-input v-model="rule.pattern" :placeholder="rule.type === 'ua' ? '例如 Chrome、Bot 或 /Android/' : '例如 google.com 或 /campaign-/'" />
          </el-form-item>
        </el-col>
      </el-row>
      <el-form-item label="命中后的目标 URL">
        <el-input v-model="rule.target_url" placeholder="留空则继续使用路由选择结果" />
      </el-form-item>
    </el-card>
  </div>
</template>

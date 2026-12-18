<script setup lang="ts">
import { ArrowDown, ArrowUp, Delete, Plus } from '@element-plus/icons-vue'
import type { FormItemRule } from 'element-plus'
import { computed } from 'vue'
import type { AvailablePlugin, PluginField, Rule } from '../api'
import { buildPluginFieldModel, buildPluginFieldRules, isValidHTTPURL, type PluginFormValue } from '../pluginFields'
import PluginFieldControl from './PluginFieldControl.vue'

const props = withDefaults(defineProps<{
  modelValue: Rule[]
  plugins?: AvailablePlugin[]
  pluginsLoading?: boolean
  pluginLoadMessage?: string
  propPrefix?: string
}>(), {
  plugins: () => [],
  pluginsLoading: false,
  pluginLoadMessage: '',
  propPrefix: 'rules'
})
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

const typeRules: FormItemRule[] = [{ required: true, message: '请选择规则类型', trigger: 'change' }]
const modeRules: FormItemRule[] = [{ required: true, message: '请选择匹配动作', trigger: 'change' }]
const countryRules: FormItemRule[] = [{ required: true, message: '请选择国家地区', trigger: 'change' }]
const patternRules: FormItemRule[] = [{ required: true, whitespace: true, message: '请填写匹配内容', trigger: 'blur' }]
const priorityRules: FormItemRule[] = [{
  validator: (_rule, value, callback) => {
    if (value === undefined || value === null || value === '') {
      callback(new Error('请设置优先级'))
      return
    }
    const number = Number(value)
    if (!Number.isInteger(number) || number < 0 || number > 9999) {
      callback(new Error('优先级需为 0-9999 的整数'))
      return
    }
    callback()
  },
  trigger: ['blur', 'change']
}]
const targetUrlRules: FormItemRule[] = [{
  validator: (_rule, value, callback) => {
    if (!value) {
      callback()
      return
    }
    if (isValidHTTPURL(String(value))) callback()
    else callback(new Error('请输入有效的 http 或 https URL'))
  },
  trigger: 'blur'
}]

const rules = computed(() => props.modelValue)
const rulePlugins = computed(() => props.plugins.filter(plugin => plugin.extensions?.includes('rule.evaluate')))
const pluginRuleIdRules = computed<FormItemRule[]>(() => [{
  validator: (_rule, value, callback) => {
    if (!value) {
      callback(new Error('请选择规则插件'))
      return
    }
    if (!rulePlugins.value.some(plugin => plugin.id === value)) {
      callback(new Error('当前选择的规则插件不可用'))
      return
    }
    callback()
  },
  trigger: 'change'
}])

function updateRules(nextRules: Rule[]) {
  emit('update:modelValue', nextRules)
}

function buildNewRule(type: Rule['type'], plugin?: AvailablePlugin): Rule {
  if (type === 'plugin') {
    return {
      type,
      plugin_id: plugin?.id || '',
      config: buildPluginFieldModel(plugin?.rule_fields || [], {}),
      target_url: '',
      priority: 10
    }
  }
  return {
    type,
    mode: type === 'geo' ? undefined : 'deny',
    country_code: type === 'geo' ? 'CN' : undefined,
    pattern: type === 'geo' ? undefined : '',
    target_url: '',
    priority: 10
  }
}

function addRule(type: Rule['type'], plugin?: AvailablePlugin) {
  updateRules([...rules.value, buildNewRule(type, plugin)])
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

function rulePluginById(id?: string) {
  return rulePlugins.value.find(plugin => plugin.id === id)
}

function ruleFields(rule: Rule): PluginField[] {
  if (rule.type !== 'plugin') return []
  return rulePluginById(rule.plugin_id)?.rule_fields || []
}

function ruleConfigValue(rule: Rule, key: string): PluginFormValue {
  const config = rule.config as Record<string, PluginFormValue> | undefined
  return config?.[key] as PluginFormValue
}

function setRuleConfigValue(rule: Rule, key: string, value: PluginFormValue) {
  if (!rule.config) rule.config = {}
  rule.config[key] = value
}

function handleRuleTypeChange(rule: Rule) {
  if (rule.type === 'plugin') {
    rule.mode = undefined
    rule.pattern = undefined
    rule.country_code = undefined
    rule.plugin_id = ''
    rule.config = {}
    return
  }
  rule.plugin_id = undefined
  rule.config = undefined
  if (rule.type === 'geo') {
    rule.mode = undefined
    rule.pattern = undefined
    if (!rule.country_code) rule.country_code = 'CN'
    return
  }
  rule.country_code = undefined
  rule.mode = rule.mode || 'deny'
  if (rule.pattern === undefined) rule.pattern = ''
}

function handlePluginChange(rule: Rule) {
  const plugin = rulePluginById(rule.plugin_id)
  rule.config = buildPluginFieldModel(plugin?.rule_fields || [], {})
}

function ruleLabel(rule: Rule) {
  if (rule.type === 'geo') return 'GeoIP 地域规则'
  if (rule.type === 'ua') return 'User-Agent 规则'
  if (rule.type === 'ref') return 'Referer 来源规则'
  const plugin = rulePluginById(rule.plugin_id)
  return plugin ? `插件规则 · ${plugin.name}` : '插件规则'
}

function ruleTargetPlaceholder(rule: Rule) {
  if (rule.type === 'plugin')
    return '插件返回命中并继续时覆盖目标；留空使用路由选择结果'
  return '留空则继续使用路由选择结果'
}

function ruleProp(index: number, field: string) {
  return `${props.propPrefix}.${index}.${field}`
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
            <el-dropdown-item
              v-for="(plugin, pluginIndex) in rulePlugins"
              :key="plugin.id"
              :divided="pluginIndex === 0"
              @click="addRule('plugin', plugin)"
            >
              插件：{{ plugin.name }}
            </el-dropdown-item>
            <el-dropdown-item v-if="!rulePlugins.length" divided disabled>
              {{ pluginsLoading ? '正在加载插件…' : '暂无可用插件规则' }}
            </el-dropdown-item>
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
        <el-col :span="6">
          <el-form-item label="规则类型" :prop="ruleProp(index, 'type')" :rules="typeRules">
            <el-select v-model="rule.type" style="width: 100%" @change="handleRuleTypeChange(rule)">
              <el-option label="GeoIP 地域" value="geo" />
              <el-option label="User-Agent" value="ua" />
              <el-option label="Referer 来源" value="ref" />
              <el-option label="插件规则" value="plugin" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col v-if="rule.type === 'ua' || rule.type === 'ref'" :span="4">
          <el-form-item label="匹配动作" :prop="ruleProp(index, 'mode')" :rules="modeRules">
            <el-select v-model="rule.mode" style="width: 100%">
              <el-option label="允许" value="allow" />
              <el-option label="拒绝" value="deny" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="4">
          <el-form-item label="优先级" :prop="ruleProp(index, 'priority')" :rules="priorityRules">
            <el-input-number v-model="rule.priority" :min="0" :max="9999" controls-position="right" style="width: 100%" />
          </el-form-item>
        </el-col>
        <el-col v-if="rule.type === 'geo'" :span="14">
          <el-form-item label="国家地区" :prop="ruleProp(index, 'country_code')" :rules="countryRules">
            <el-select v-model="rule.country_code" filterable allow-create default-first-option style="width: 100%" placeholder="选择 ISO 国家地区代码">
              <el-option v-for="country in countries" :key="country.value" :label="country.label + '（' + country.value + '）'" :value="country.value" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col v-else-if="rule.type === 'ua' || rule.type === 'ref'" :span="10">
          <el-form-item :label="rule.type === 'ua' ? 'User-Agent 匹配内容' : 'Referer 匹配内容'" :prop="ruleProp(index, 'pattern')" :rules="patternRules">
            <el-input v-model="rule.pattern" :placeholder="rule.type === 'ua' ? '例如 Chrome、Bot 或 /Android/' : '例如 google.com 或 /campaign-/'" />
          </el-form-item>
        </el-col>
        <el-col v-else :span="14">
          <el-form-item label="规则插件" :prop="ruleProp(index, 'plugin_id')" :rules="pluginRuleIdRules">
            <el-select
              v-model="rule.plugin_id"
              filterable
              :loading="pluginsLoading"
              placeholder="选择支持规则求值的插件"
              no-data-text="暂无可用规则插件"
              style="width: 100%"
              @change="handlePluginChange(rule)"
            >
              <el-option v-for="plugin in rulePlugins" :key="plugin.id" :label="`${plugin.name} (${plugin.id})`" :value="plugin.id" />
              <el-option v-if="rule.plugin_id && !rulePluginById(rule.plugin_id)" :label="`${rule.plugin_id}（当前不可用）`" :value="rule.plugin_id" />
            </el-select>
          </el-form-item>
        </el-col>
      </el-row>

      <template v-if="rule.type === 'plugin'">
        <el-text v-if="!rulePlugins.length && !pluginsLoading" type="warning" size="small" class="rule-plugin-notice">
          {{ pluginLoadMessage || '暂无可用的规则插件，请先在插件管理中启用支持规则求值的插件' }}
        </el-text>
        <el-text v-else-if="rule.plugin_id && !rulePluginById(rule.plugin_id)" type="warning" size="small" class="rule-plugin-notice">
          当前选择的规则插件不可用，请重新选择
        </el-text>
        <el-row v-else-if="rulePluginById(rule.plugin_id)" :gutter="16" class="rule-plugin-fields">
          <el-col v-if="rulePluginById(rule.plugin_id)?.description" :span="24">
            <el-text type="info" size="small">{{ rulePluginById(rule.plugin_id)?.description }}</el-text>
          </el-col>
          <el-col v-for="field in ruleFields(rule)" :key="field.key" :span="field.type === 'boolean' ? 12 : 24">
            <el-form-item :label="field.label" :prop="ruleProp(index, 'config.' + field.key)" :rules="buildPluginFieldRules(field)">
              <div class="plugin-field">
                <PluginFieldControl :model-value="ruleConfigValue(rule, field.key)" :field="field" @update:model-value="value => setRuleConfigValue(rule, field.key, value)" />
                <el-text v-if="field.description" type="info" size="small">{{ field.description }}</el-text>
              </div>
            </el-form-item>
          </el-col>
          <el-col v-if="ruleFields(rule).length === 0" :span="24">
            <el-text type="info" size="small">该插件无需额外规则参数</el-text>
          </el-col>
        </el-row>
      </template>

      <el-form-item label="命中后的目标 URL" :prop="ruleProp(index, 'target_url')" :rules="targetUrlRules">
        <el-input v-model="rule.target_url" :placeholder="ruleTargetPlaceholder(rule)" />
      </el-form-item>
    </el-card>
  </div>
</template>

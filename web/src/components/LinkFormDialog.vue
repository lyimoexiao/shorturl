<script setup lang="ts">
import { ArrowDown, ArrowUp, Delete, FolderOpened, Plus } from '@element-plus/icons-vue'
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { api, type AvailablePlugin, type BrowseEntry, type Link, type RoutingMode, type Rule } from '../api'
import { buildPluginFieldModel, buildPluginFieldPayload, buildPluginFieldRules, isValidHTTPURL, type PluginFormValue } from '../pluginFields'
import { useAdminStore } from '../stores/admin'
import PluginFieldControl from './PluginFieldControl.vue'
import PluginExplorerDialog from './PluginExplorerDialog.vue'
import RuleEditor from './RuleEditor.vue'

interface EditableTarget {
  type: 'url' | 'plugin'
  url: string
  plugin_id: string
  config: Record<string, PluginFormValue>
  weight: number
}

const props = defineProps<{ modelValue: boolean; link?: Link }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; saved: [] }>()
const admin = useAdminStore()
const saving = ref(false)
const formRef = ref<FormInstance>()
const availablePlugins = ref<AvailablePlugin[]>([])
const pluginsLoading = ref(false)
const pluginLoadMessage = ref('')
const form = reactive({
  code: '',
  domain: '',
  routing_mode: 'single' as RoutingMode,
  targets: [emptyTarget()] as EditableTarget[],
  probe_enabled: false,
  probe_interval_seconds: 30,
  probe_status_codes: [] as Array<number | string>,
  cache_ttl_seconds: 0,
  expires_at: '',
  active: true,
  rules: [] as Rule[]
})
const explorerVisible = ref(false)
const explorerPlugin = ref<AvailablePlugin>()
const explorerTargetIndex = ref(-1)
const explorerInitialSource = computed(() => {
  const target = form.targets[explorerTargetIndex.value]
  const value = target?.config.instance
  return typeof value === 'string' ? value : ''
})
const explorerInitialPath = computed(() => {
  const target = form.targets[explorerTargetIndex.value]
  const value = target?.config.path
  return typeof value === 'string' ? value : ''
})
const defaultStatusCodeOptions = [
  { value: 200, label: '200 OK' },
  { value: 201, label: '201 Created' },
  { value: 202, label: '202 Accepted' },
  { value: 204, label: '204 No Content' },
  { value: 301, label: '301 Moved Permanently' },
  { value: 302, label: '302 Found' },
  { value: 303, label: '303 See Other' },
  { value: 307, label: '307 Temporary Redirect' },
  { value: 308, label: '308 Permanent Redirect' }
]
const statusCodeOptions = computed(() => {
  const extras = form.probe_status_codes
    .map(code => Number(code))
    .filter(code => Number.isInteger(code) && code >= 100 && code <= 599 && !defaultStatusCodeOptions.some(option => option.value === code))
  return [...defaultStatusCodeOptions, ...Array.from(new Set(extras)).map(code => ({ value: code, label: String(code) }))]
})
const routingDescriptions: Record<RoutingMode, string> = {
  single: '所有未命中规则的访问跳转到唯一目标地址',
  round_robin: '按权重轮询分发到多个目标地址，可开启存活探测自动跳过异常目标',
  failover: '按顺序探测目标可用性，优先使用第一个健康目标'
}
const targetUrlRules = [
  { required: true, message: '请输入目标 URL', trigger: 'blur' },
  {
    validator: (_rule: unknown, value: string, callback: (error?: Error) => void) => {
      if (!value || isValidHTTPURL(value)) callback()
      else callback(new Error('请输入有效的 http 或 https URL'))
    },
    trigger: 'blur'
  }
]
const pluginIdRules = [{ required: true, message: '请选择插件', trigger: 'change' }]
const rules: FormRules = {
  routing_mode: [{ required: true, message: '请选择路由模式', trigger: 'change' }],
  probe_interval_seconds: [{ required: true, message: '请设置探测间隔', trigger: 'change' }],
  cache_ttl_seconds: [{
    validator: (_rule: unknown, value: unknown, callback: (error?: Error) => void) => {
      if (value === undefined || value === null || value === '') {
        callback(new Error('请输入短链缓存 TTL'))
        return
      }
      const number = Number(value)
      if (!Number.isInteger(number) || number < 0 || number > 86400) {
        callback(new Error('短链缓存 TTL 需为 0-86400 的整数'))
        return
      }
      callback()
    },
    trigger: ['blur', 'change']
  }]
}
const visibleTargets = computed(() => form.routing_mode === 'single' ? form.targets.slice(0, 1) : form.targets)
const probeSettingsVisible = computed(() => form.routing_mode === 'failover' || (form.routing_mode === 'round_robin' && form.probe_enabled))
const targetPlugins = computed(() => availablePlugins.value.filter(plugin => plugin.extensions?.includes('target.resolve')))
const rulePlugins = computed(() => availablePlugins.value.filter(plugin => plugin.extensions?.includes('rule.evaluate')))

function emptyTarget(): EditableTarget {
  return { type: 'url', url: '', plugin_id: '', config: {}, weight: 1 }
}

function normalizeTargets(link?: Link): EditableTarget[] {
  const sources = link?.targets?.length
    ? link.targets
    : [{ type: 'url' as const, url: link?.destination_url || '', weight: 1 }]
  return sources.map(target => ({
    type: target.type === 'plugin' || (!target.type && target.plugin_id && !target.url) ? 'plugin' : 'url',
    url: target.url || '',
    plugin_id: target.plugin_id || '',
    config: { ...(target.config || {}) } as Record<string, PluginFormValue>,
    weight: target.weight && target.weight > 0 ? target.weight : 1
  }))
}

function normalizeRules(link?: Link): Rule[] {
  return (link?.rules || []).map(rule => ({
    ...rule,
    config: rule.config ? { ...rule.config } : (rule.type === 'plugin' ? {} : undefined)
  }))
}

async function loadAvailablePlugins() {
  pluginsLoading.value = true
  pluginLoadMessage.value = ''
  try {
    const response = await api.get<AvailablePlugin[]>('/plugins/available')
    availablePlugins.value = response.data
  } catch (error: any) {
    availablePlugins.value = []
    pluginLoadMessage.value = error?.response?.status === 503 ? '插件服务当前不可用' : '加载可用插件失败'
  } finally {
    pluginsLoading.value = false
  }
}

function hydrateTargetConfigs() {
  for (const target of form.targets) {
    if (target.type !== 'plugin') continue
    const plugin = targetPlugin(target)
    if (!plugin) continue
    target.config = buildPluginFieldModel(plugin.target_fields, target.config)
  }
}

function hydrateRuleConfigs() {
  for (const rule of form.rules) {
    if (rule.type !== 'plugin') continue
    const plugin = rulePlugin(rule)
    if (!plugin) continue
    rule.config = buildPluginFieldModel(plugin.rule_fields || [], (rule.config || {}) as Record<string, unknown>)
  }
}

watch(() => [props.modelValue, props.link], () => {
  if (!props.modelValue) return
  Object.assign(form, {
    code: props.link?.code || '',
    domain: props.link?.domain || '',
    routing_mode: props.link?.routing_mode || 'single',
    targets: normalizeTargets(props.link),
    probe_enabled: props.link?.probe_enabled ?? (props.link?.routing_mode === 'failover'),
    probe_interval_seconds: props.link?.probe_interval_seconds || admin.settings.default_probe_interval_seconds || 30,
    probe_status_codes: props.link?.probe_status_codes ? [...props.link.probe_status_codes] : [],
    cache_ttl_seconds: props.link?.cache_ttl_seconds ?? 0,
    expires_at: props.link?.expires_at ? props.link.expires_at.slice(0, 16) : '',
    active: props.link?.active ?? true,
    rules: normalizeRules(props.link)
  })
  void loadAvailablePlugins().then(() => {
    hydrateTargetConfigs()
    hydrateRuleConfigs()
  })
}, { immediate: true })

function close() {
  emit('update:modelValue', false)
}

function targetLabel(index: number) {
  if (form.routing_mode === 'failover')
    return index === 0 ? '主目标' : `备用目标 ${index}`
  if (form.routing_mode === 'round_robin')
    return `目标 ${index + 1}`
  return '目标'
}

function targetPlugin(target: EditableTarget) {
  return targetPlugins.value.find(plugin => plugin.id === target.plugin_id)
}

function rulePlugin(rule: Rule) {
  return rulePlugins.value.find(plugin => plugin.id === rule.plugin_id)
}

function targetFields(target: EditableTarget) {
  return targetPlugin(target)?.target_fields || []
}

function supportsBrowse(target: EditableTarget) {
  const plugin = targetPlugin(target)
  if (!plugin?.extensions?.includes('resource.browse')) return false
  return plugin.target_fields.some(field => field.key === 'path')
}

function openExplorer(index: number) {
  const target = form.targets[index]
  const plugin = target ? targetPlugin(target) : undefined
  if (!target || !plugin || !supportsBrowse(target)) return
  explorerTargetIndex.value = index
  explorerPlugin.value = plugin
  explorerVisible.value = true
}

function applyExplorerSelection(payload: { source: string; entries: BrowseEntry[] }) {
  const target = form.targets[explorerTargetIndex.value]
  if (!target) return
  const entries = payload.entries.filter(entry => !entry.is_dir && entry.selectable)
  if (entries.length === 0) return
  const fields = targetFields(target)
  const baseConfig: Record<string, PluginFormValue> = { ...target.config }
  if (fields.some(field => field.key === 'instance') && payload.source)
    baseConfig.instance = payload.source
  if (!fields.some(field => field.key === 'path')) {
    ElMessage.warning('当前插件不支持通过 Explorer 设置路径')
    return
  }
  target.config = { ...baseConfig, path: entries[0].path }
  if (entries.length === 1) {
    ElMessage.success('已应用所选文件')
    return
  }
  if (form.routing_mode === 'single') {
    ElMessage.info('单目标模式仅应用第一个文件；切换到负载均衡或主备探测可一次添加多个文件目标')
    return
  }
  let added = 0
  for (const entry of entries.slice(1)) {
    if (form.targets.length >= 20) break
    form.targets.push({
      type: 'plugin',
      url: '',
      plugin_id: target.plugin_id,
      config: { ...baseConfig, path: entry.path },
      weight: 1
    })
    added++
  }
  ElMessage.success(`已应用 ${1 + added} 个文件目标`)
}

function handleTargetPluginChange(target: EditableTarget) {
  const plugin = targetPlugin(target)
  target.config = buildPluginFieldModel(plugin?.target_fields || [], {})
}

function handleRoutingModeChange() {
  if (form.routing_mode !== 'single' && form.targets.length < 2)
    form.targets.push(emptyTarget())
}

function addTarget() {
  if (form.targets.length >= 20) {
    ElMessage.warning('最多配置 20 个重定向目标')
    return
  }
  form.targets.push(emptyTarget())
}

function removeTarget(index: number) {
  if (form.targets.length <= 1) return
  form.targets.splice(index, 1)
}

function moveTarget(index: number, offset: number) {
  const targetIndex = index + offset
  if (targetIndex < 0 || targetIndex >= form.targets.length) return
  const nextTargets = [...form.targets]
  const [target] = nextTargets.splice(index, 1)
  nextTargets.splice(targetIndex, 0, target)
  form.targets = nextTargets
}

function stableTargetKey(target: Record<string, unknown>) {
  if (target.type === 'plugin') {
    const config = Object.fromEntries(Object.entries((target.config || {}) as Record<string, unknown>).sort(([left], [right]) => left.localeCompare(right)))
    return `plugin:${String(target.plugin_id)}:${JSON.stringify(config)}`
  }
  return `url:${String(target.url)}`
}

async function save() {
  if (form.routing_mode !== 'single' && form.targets.length < 2) {
    ElMessage.warning('负载均衡和主备探测至少需要两个目标地址')
    return
  }
  try {
    await formRef.value?.validate()
  } catch {
    return
  }
  const activeTargets = form.routing_mode === 'single' ? form.targets.slice(0, 1) : form.targets
  const payloadTargets = activeTargets.map((target, index) => {
    const weight = form.routing_mode === 'round_robin' ? target.weight || 1 : 1
    if (target.type === 'plugin') {
      const plugin = targetPlugin(target)
      if (!plugin) {
        ElMessage.warning(`请为${targetLabel(index)}选择可用的插件`)
        return null
      }
      return {
        type: 'plugin' as const,
        plugin_id: target.plugin_id.trim(),
        config: buildPluginFieldPayload(plugin.target_fields, target.config),
        weight
      }
    }
    return {
      type: 'url' as const,
      url: target.url.trim(),
      weight
    }
  })
  if (payloadTargets.includes(null)) return
  const targets = payloadTargets as Array<Record<string, unknown>>
  const keys = targets.map(stableTargetKey)
  if (new Set(keys).size !== keys.length) {
    ElMessage.warning('重定向目标不能重复')
    return
  }
  const payloadRules: Rule[] = []
  for (const [index, rule] of form.rules.entries()) {
    if (rule.type === 'plugin') {
      const plugin = rulePlugin(rule)
      if (!plugin) {
        ElMessage.warning(`规则 ${index + 1} 的插件当前不可用，请重新选择`)
        return
      }
      payloadRules.push({
        type: 'plugin',
        plugin_id: plugin.id,
        config: buildPluginFieldPayload(plugin.rule_fields || [], (rule.config || {}) as Record<string, PluginFormValue>),
        target_url: rule.target_url?.trim() || '',
        priority: Number(rule.priority) || 0
      })
      continue
    }
    payloadRules.push({
      ...rule,
      plugin_id: undefined,
      config: undefined,
      target_url: rule.target_url?.trim() || '',
      priority: Number(rule.priority) || 0
    })
  }
  let probeStatusCodes: number[] = []
  const probeEnabled = form.routing_mode === 'failover' || (form.routing_mode === 'round_robin' && form.probe_enabled)
  if (probeEnabled) {
    const parsedCodes = form.probe_status_codes.map(code => Number(String(code).trim()))
    if (parsedCodes.some(code => !Number.isInteger(code) || code < 100 || code > 599)) {
      ElMessage.warning('正常状态码必须是 100-599 的整数')
      return
    }
    probeStatusCodes = Array.from(new Set(parsedCodes)).sort((left, right) => left - right)
  }
  const firstStaticURL = targets.find(target => target.type === 'url')?.url as string | undefined
  const payload = {
    code: form.code,
    domain: form.domain.trim(),
    destination_url: firstStaticURL || '',
    routing_mode: form.routing_mode,
    targets,
    probe_enabled: probeEnabled,
    probe_interval_seconds: form.probe_interval_seconds,
    probe_status_codes: probeStatusCodes,
    cache_ttl_seconds: Number(form.cache_ttl_seconds) || 0,
    expires_at: form.expires_at ? new Date(form.expires_at).toISOString() : null,
    active: form.active,
    rules: payloadRules
  }
  saving.value = true
  try {
    if (props.link) await api.put('/links/' + props.link.id, payload)
    else await api.post('/links', payload)
    await admin.refresh()
    ElMessage.success('短链已保存')
    emit('saved')
    close()
  } catch (error: any) {
    ElMessage.error(error?.response?.data?.error || '保存短链失败')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-drawer :model-value="modelValue" :title="link ? '编辑短链' : '新建短链'" direction="rtl" size="760px" :close-on-click-modal="false" destroy-on-close @update:model-value="emit('update:modelValue', $event)">
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top">
      <el-form-item label="路由模式" prop="routing_mode">
        <div style="width: 100%">
          <el-radio-group v-model="form.routing_mode" @change="handleRoutingModeChange">
            <el-radio-button value="single">单目标</el-radio-button>
            <el-radio-button value="round_robin">负载均衡</el-radio-button>
            <el-radio-button value="failover">主备探测</el-radio-button>
          </el-radio-group>
          <el-text type="info" size="small" style="display: block; margin-top: 8px">{{ routingDescriptions[form.routing_mode] }}</el-text>
        </div>
      </el-form-item>

      <div class="target-section-header">
        <el-space>
          <strong>重定向目标</strong>
          <el-tag size="small" effect="plain">{{ visibleTargets.length }} 个</el-tag>
        </el-space>
        <el-button v-if="form.routing_mode !== 'single'" type="primary" plain :icon="Plus" @click="addTarget">添加目标</el-button>
      </div>

      <el-card v-for="(target, index) in visibleTargets" :key="index" shadow="never" class="target-card">
        <template #header>
          <div class="target-card-header">
            <el-space>
              <strong>{{ targetLabel(index) }}</strong>
              <el-tag size="small" effect="plain">{{ target.type === 'plugin' ? '插件目标' : '静态 URL' }}</el-tag>
            </el-space>
            <el-space v-if="form.routing_mode !== 'single'" :size="4">
              <el-button circle text :disabled="index === 0" :icon="ArrowUp" aria-label="上移目标" @click="moveTarget(index, -1)" />
              <el-button circle text :disabled="index === visibleTargets.length - 1" :icon="ArrowDown" aria-label="下移目标" @click="moveTarget(index, 1)" />
              <el-button circle text type="danger" :disabled="visibleTargets.length <= 1" :icon="Delete" aria-label="删除目标" @click="removeTarget(index)" />
            </el-space>
          </div>
        </template>
        <el-row :gutter="12">
          <el-col :span="8">
            <el-form-item :label="index === 0 && form.routing_mode === 'failover' ? '主目标类型' : '目标类型'">
              <el-select v-model="target.type" style="width: 100%">
                <el-option label="静态 URL" value="url" />
                <el-option label="插件目标" value="plugin" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col v-if="target.type === 'url'" :span="form.routing_mode === 'round_robin' ? 12 : 16">
            <el-form-item :label="targetLabel(index) + ' URL'" :prop="'targets.' + index + '.url'" :rules="targetUrlRules">
              <el-input v-model="target.url" placeholder="https://example.com/landing" />
            </el-form-item>
          </el-col>
          <el-col v-else :span="form.routing_mode === 'round_robin' ? 12 : 16">
            <el-form-item label="插件" :prop="'targets.' + index + '.plugin_id'" :rules="pluginIdRules">
              <el-select v-model="target.plugin_id" filterable :loading="pluginsLoading" placeholder="选择已启用的插件" no-data-text="暂无可用插件" style="width: 100%" @change="handleTargetPluginChange(target)">
                <el-option v-for="plugin in targetPlugins" :key="plugin.id" :label="`${plugin.name} (${plugin.id})`" :value="plugin.id" />
                <el-option v-if="target.plugin_id && !targetPlugin(target)" :label="`${target.plugin_id}（当前不可用）`" :value="target.plugin_id" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col v-if="form.routing_mode === 'round_robin'" :span="4">
            <el-form-item label="权重" :prop="'targets.' + index + '.weight'">
              <el-input-number v-model="target.weight" :min="1" :max="1000" controls-position="right" style="width: 100%" />
            </el-form-item>
          </el-col>
        </el-row>
        <template v-if="target.type === 'plugin'">
          <div v-if="targetPlugin(target)" class="target-plugin-toolbar">
            <el-text type="info" size="small">目标参数</el-text>
            <el-button v-if="supportsBrowse(target)" size="small" type="primary" plain :icon="FolderOpened" @click="openExplorer(index)">浏览选择</el-button>
          </div>
          <el-row v-if="targetPlugin(target)" :gutter="12" class="target-plugin-fields">
            <el-col v-for="field in targetFields(target)" :key="field.key" :span="field.type === 'boolean' ? 12 : 24">
              <el-form-item :label="field.label" :prop="'targets.' + index + '.config.' + field.key" :rules="buildPluginFieldRules(field)">
                <div class="plugin-field">
                  <PluginFieldControl v-model="target.config[field.key]" :field="field" />
                  <el-text v-if="field.description" type="info" size="small">{{ field.description }}</el-text>
                </div>
              </el-form-item>
            </el-col>
            <el-col v-if="targetFields(target).length === 0" :span="24">
              <el-text type="info" size="small">该插件无需额外目标参数</el-text>
            </el-col>
          </el-row>
          <el-text v-else-if="target.plugin_id" type="warning" size="small" class="target-plugin-notice">当前选择的插件不可用，请重新选择</el-text>
          <el-text v-else-if="!pluginsLoading" type="info" size="small" class="target-plugin-notice">{{ pluginLoadMessage || '暂无可用的插件目标，请先在插件管理中启用插件' }}</el-text>
        </template>
      </el-card>

      <el-card shadow="never" class="rule-card target-probe-card">
        <el-form-item v-if="form.routing_mode === 'round_robin'" label="存活探测">
          <div style="display: flex; align-items: center; gap: 12px; width: 100%">
            <el-switch v-model="form.probe_enabled" active-text="开启" inactive-text="关闭" />
            <el-text type="info" size="small">探测失败的目标将自动跳过，仅向健康目标按权重分发</el-text>
          </div>
        </el-form-item>
        <el-row v-if="probeSettingsVisible" :gutter="16">
          <el-col :span="10">
            <el-form-item :label="form.routing_mode === 'failover' ? '主备探测间隔（秒）' : '存活探测间隔（秒）'" prop="probe_interval_seconds">
              <el-input-number v-model="form.probe_interval_seconds" :min="1" :max="3600" controls-position="right" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="14">
            <el-form-item label="正常状态码" prop="probe_status_codes">
              <el-select v-model="form.probe_status_codes" multiple filterable allow-create default-first-option :reserve-keyword="false" :multiple-limit="30" collapse-tags collapse-tags-tooltip placeholder="留空使用系统默认状态码" style="width: 100%">
                <el-option v-for="option in statusCodeOptions" :key="option.value" :label="option.label" :value="option.value" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>
        <el-text v-if="probeSettingsVisible" type="info" size="small" style="display: block; margin: -8px 0 14px">{{ form.routing_mode === 'failover' ? '探测响应命中配置状态码时视为健康；留空时使用系统设置中的默认状态码' : '仅向健康目标按权重轮询，全部异常时回退到正常轮询；留空时使用系统设置中的默认状态码' }}</el-text>
        <el-text v-else-if="form.routing_mode === 'round_robin'" type="info" size="small">开启后按间隔探测目标健康状态，插件目标会先解析下载地址再探测</el-text>
        <el-text v-else type="info" size="small">单目标模式不执行健康探测，命中规则或直接跳转到唯一目标</el-text>
      </el-card>

      <el-row :gutter="16">
        <el-col :span="8"><el-form-item label="自定义短码"><el-input v-model="form.code" placeholder="留空自动生成" /></el-form-item></el-col>
        <el-col :span="8"><el-form-item label="绑定域名"><el-input v-model="form.domain" placeholder="留空表示所有域名" /></el-form-item></el-col>
        <el-col :span="8"><el-form-item label="过期时间"><el-date-picker v-model="form.expires_at" type="datetime" value-format="YYYY-MM-DDTHH:mm" placeholder="选择过期时间" style="width: 100%" /></el-form-item></el-col>
      </el-row>
      <el-text type="info" size="small" style="display: block; margin: -8px 0 16px">绑定域名后短链只在对应域名下生效；留空时匹配任意域名</el-text>
      <el-form-item label="短链缓存 TTL（秒）" prop="cache_ttl_seconds">
        <div class="link-ttl-field">
          <el-input-number v-model="form.cache_ttl_seconds" :min="0" :max="86400" :step="30" controls-position="right" />
          <el-text type="info" size="small">0 表示跟随系统默认缓存 TTL；最长 86400 秒（24 小时）</el-text>
        </div>
      </el-form-item>
      <RuleEditor
        v-model="form.rules"
        :plugins="availablePlugins"
        :plugins-loading="pluginsLoading"
        :plugin-load-message="pluginLoadMessage"
      />
      <el-checkbox v-model="form.active">启用短链</el-checkbox>
    </el-form>
    <template #footer>
      <div style="display: flex; justify-content: flex-end; gap: 12px">
        <el-button @click="close">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </div>
    </template>
  </el-drawer>
  <PluginExplorerDialog
    v-model="explorerVisible"
    :plugin="explorerPlugin"
    :initial-source="explorerInitialSource"
    :initial-path="explorerInitialPath"
    :multiple="form.routing_mode !== 'single'"
    @select="applyExplorerSelection"
  />
</template>

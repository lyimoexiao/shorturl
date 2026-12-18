<script setup lang="ts">
import { ArrowDown, Delete, Refresh, Setting, UploadFilled } from '@element-plus/icons-vue'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules, type UploadFile, type UploadUserFile } from 'element-plus'
import { api, type PluginTestResult, type PluginView } from '../api'
import { buildPluginFieldModel, buildPluginFieldPayload, buildPluginFieldRules, listSecretPaths, type PluginFormValue } from '../pluginFields'
import PluginFieldControl from './PluginFieldControl.vue'
import TablePagination from './TablePagination.vue'

const plugins = ref<PluginView[]>([])
const loading = ref(false)
const currentPage = ref(1)
const pageSize = ref(10)
const switchingIds = reactive(new Set<string>())
const testingIds = reactive(new Set<string>())
const pagedPlugins = computed(() => plugins.value.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value))

const installVisible = ref(false)
const installFile = ref<File>()
const installFileList = ref<UploadUserFile[]>([])
const installing = ref(false)

const upgradeVisible = ref(false)
const upgradePlugin = ref<PluginView>()
const upgradeFile = ref<File>()
const upgradeFileList = ref<UploadUserFile[]>([])
const upgrading = ref(false)

const configVisible = ref(false)
const configPlugin = ref<PluginView>()
const configFormRef = ref<FormInstance>()
const configSaving = ref(false)
const configForm = reactive<Record<string, PluginFormValue>>({})
const clearSecrets = reactive<Record<string, boolean>>({})

const testVisible = ref(false)
const testPlugin = ref<PluginView>()
const testResult = ref<PluginTestResult>()

const configFields = computed(() => configPlugin.value?.config_fields || [])
const configRules = computed<FormRules>(() => {
  const result: FormRules = {}
  for (const field of configFields.value)
    result[field.key] = buildPluginFieldRules(field, {
      configuredSecrets: configPlugin.value?.secret_configured
    })
  return result
})

const permissionLabels: Record<string, string> = {
  'http.request': '受限 HTTP 出站请求',
  'secrets.read': '读取插件密钥',
  'kv.readwrite': '插件实例 KV 读写',
  'request.read': '读取白名单请求上下文',
  'links.write': '通过宿主创建短链'
}

watch(() => plugins.value.length, () => { currentPage.value = 1 })

function errorMessage(error: unknown, fallback: string) {
  const message = (error as { response?: { data?: { error?: string } } })?.response?.data?.error
  return message || fallback
}

function replacePlugin(updated: PluginView) {
  const index = plugins.value.findIndex(item => item.id === updated.id)
  if (index !== -1) plugins.value[index] = updated
}

async function loadPlugins(showLoading = true) {
  if (showLoading) loading.value = true
  try {
    const response = await api.get<PluginView[]>('/plugins')
    plugins.value = response.data
  } catch (error) {
    ElMessage.error(errorMessage(error, '加载插件失败'))
  } finally {
    loading.value = false
  }
}

function statusMeta(plugin: PluginView) {
  if (!plugin.enabled) return { label: '已停用', type: 'info' as const }
  if (plugin.status === 'ready') return { label: '可用', type: 'success' as const }
  if (plugin.status === 'unconfigured') return { label: '待配置', type: 'warning' as const }
  if (plugin.status === 'error') return { label: '异常', type: 'danger' as const }
  return { label: plugin.status || '未知', type: 'info' as const }
}

function permissionName(permission: string) {
  return permissionLabels[permission] || permission
}

function formatDateTime(value?: string) {
  return value ? new Date(value).toLocaleString('zh-CN') : '-'
}

function pluginDisplay(plugin?: PluginView) {
  return plugin ? `${plugin.name} (${plugin.id})` : '插件'
}

async function toggleEnabled(plugin: PluginView, enabled: boolean) {
  if (switchingIds.has(plugin.id)) return
  if (enabled) {
    const permissions = plugin.permissions.map(permissionName).join('、') || '无额外权限'
    try {
      await ElMessageBox.confirm(`启用后插件将获得以下能力：${permissions}。请确认信任该插件。`, '启用插件', {
        type: 'warning',
        confirmButtonText: '确认启用',
        cancelButtonText: '取消'
      })
    } catch {
      return
    }
  }
  switchingIds.add(plugin.id)
  try {
    const response = await api.post<PluginView>(`/plugins/${encodeURIComponent(plugin.id)}/${enabled ? 'enable' : 'disable'}`)
    replacePlugin(response.data)
    ElMessage.success(enabled ? '插件已启用' : '插件已停用')
  } catch (error) {
    ElMessage.error(errorMessage(error, '切换插件状态失败'))
  } finally {
    switchingIds.delete(plugin.id)
  }
}

function openInstall() {
  installFile.value = undefined
  installFileList.value = []
  installVisible.value = true
}

function handleInstallChange(file: UploadFile) {
  installFile.value = file.raw
}

function handleInstallRemove() {
  installFile.value = undefined
}

async function submitInstall() {
  if (!installFile.value) {
    ElMessage.warning('请选择插件 ZIP 包')
    return
  }
  const formData = new FormData()
  formData.append('package', installFile.value)
  installing.value = true
  try {
    await api.post('/plugins/install', formData)
    installVisible.value = false
    await loadPlugins()
    ElMessage.success('插件已安装，请完成配置后启用')
  } catch (error) {
    ElMessage.error(errorMessage(error, '安装插件失败'))
  } finally {
    installing.value = false
  }
}

function openUpgrade(plugin: PluginView) {
  upgradePlugin.value = plugin
  upgradeFile.value = undefined
  upgradeFileList.value = []
  upgradeVisible.value = true
}

function handleUpgradeChange(file: UploadFile) {
  upgradeFile.value = file.raw
}

function handleUpgradeRemove() {
  upgradeFile.value = undefined
}

async function submitUpgrade() {
  const plugin = upgradePlugin.value
  if (!plugin) return
  if (!upgradeFile.value) {
    ElMessage.warning('请选择插件 ZIP 包')
    return
  }
  const formData = new FormData()
  formData.append('package', upgradeFile.value)
  upgrading.value = true
  try {
    const response = await api.post<PluginView>(`/plugins/${encodeURIComponent(plugin.id)}/upgrade`, formData)
    upgradeVisible.value = false
    await loadPlugins()
    if (!response.data.enabled)
      ElMessage.warning('插件已升级，请确认权限与配置后重新启用')
    else
      ElMessage.success('插件已升级')
  } catch (error) {
    ElMessage.error(errorMessage(error, '升级插件失败'))
  } finally {
    upgrading.value = false
  }
}

function openConfig(plugin: PluginView) {
  configPlugin.value = plugin
  for (const key of Object.keys(configForm))
    delete configForm[key]
  for (const key of Object.keys(clearSecrets))
    delete clearSecrets[key]
  const model = buildPluginFieldModel(plugin.config_fields, plugin.config)
  Object.assign(configForm, model, {
    member_usable: plugin.member_usable
  })
  for (const path of Object.keys(plugin.secret_configured))
    clearSecrets[path] = false
  for (const path of listSecretPaths(plugin.config_fields, model))
    clearSecrets[path] = false
  configVisible.value = true
  nextTick(() => configFormRef.value?.clearValidate())
}

function secretPlaceholder(plugin: PluginView, fieldKey: string, label: string) {
  return plugin.secret_configured[fieldKey] ? '已配置，留空保持当前值' : `请输入${label}`
}

async function saveConfig() {
  const plugin = configPlugin.value
  if (!plugin) return
  try {
    await configFormRef.value?.validate()
  } catch {
    return
  }
  const values: Record<string, PluginFormValue> = {}
  for (const field of plugin.config_fields)
    values[field.key] = configForm[field.key]
  const config = buildPluginFieldPayload(plugin.config_fields, values)
  const clearSecretSet = new Set<string>()
  for (const field of plugin.config_fields) {
    if (!field.secret) continue
    if (clearSecrets[field.key]) {
      clearSecretSet.add(field.key)
      continue
    }
    const value = configForm[field.key]
    if (typeof value === 'string' && value.trim() !== '')
      config[field.key] = value
  }
  for (const path of listSecretPaths(plugin.config_fields, values)) {
    if (clearSecrets[path] && plugin.secret_configured[path])
      clearSecretSet.add(path)
  }
  configSaving.value = true
  try {
    const response = await api.put<PluginView>(`/plugins/${encodeURIComponent(plugin.id)}/config`, {
      config,
      member_usable: Boolean(configForm.member_usable),
      clear_secret_fields: Array.from(clearSecretSet)
    })
    replacePlugin(response.data)
    configVisible.value = false
    ElMessage.success('插件配置已保存')
  } catch (error) {
    ElMessage.error(errorMessage(error, '保存插件配置失败'))
  } finally {
    configSaving.value = false
  }
}

async function runTest(plugin: PluginView) {
  if (testingIds.has(plugin.id)) return
  testingIds.add(plugin.id)
  try {
    const response = await api.post<PluginTestResult>(`/plugins/${encodeURIComponent(plugin.id)}/test`, {})
    testPlugin.value = plugin
    testResult.value = response.data
    testVisible.value = true
    await loadPlugins(false)
  } catch (error) {
    ElMessage.error(errorMessage(error, '插件测试失败'))
  } finally {
    testingIds.delete(plugin.id)
  }
}

async function clearPluginCache(plugin: PluginView) {
  try {
    await ElMessageBox.confirm('清除后该插件的解析缓存和登录态缓存将失效，确认继续吗？', '清除插件缓存', {
      type: 'warning',
      confirmButtonText: '清除',
      cancelButtonText: '取消'
    })
  } catch {
    return
  }
  try {
    const response = await api.post<{ cleared: number }>(`/plugins/${encodeURIComponent(plugin.id)}/cache/clear`)
    ElMessage.success(`已清除 ${response.data.cleared} 条插件解析缓存`)
    await loadPlugins(false)
  } catch (error) {
    ElMessage.error(errorMessage(error, '清除插件缓存失败'))
  }
}

async function removePlugin(plugin: PluginView) {
  try {
    await ElMessageBox.confirm(`删除插件 ${plugin.name} 后，已保存的配置和密钥将不可恢复，确认删除吗？`, '删除插件', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消'
    })
  } catch {
    return
  }
  try {
    await api.delete(`/plugins/${encodeURIComponent(plugin.id)}`)
    await loadPlugins()
    ElMessage.success('插件已删除')
  } catch (error) {
    ElMessage.error(errorMessage(error, '删除插件失败'))
  }
}

function handleMoreCommand(command: string, plugin: PluginView) {
  if (command === 'cache') clearPluginCache(plugin)
  if (command === 'delete') removePlugin(plugin)
}

loadPlugins()
</script>

<template>
  <div class="page-view">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <el-text type="info" size="small">安装受控 WASM 插件，为短链提供动态跳转目标</el-text>
          <el-space>
            <el-button :icon="Refresh" :loading="loading" @click="loadPlugins()">刷新</el-button>
            <el-button type="primary" :icon="UploadFilled" @click="openInstall">安装插件</el-button>
          </el-space>
        </div>
      </template>
      <el-table v-loading="loading" :data="pagedPlugins" row-key="id" stripe>
        <el-table-column label="插件" min-width="260">
          <template #default="scope">
            <div class="plugin-cell">
              <div class="plugin-cell-title">
                <strong>{{ scope.row.name }}</strong>
                <el-text tag="code" size="small">{{ scope.row.id }}</el-text>
              </div>
              <el-text v-if="scope.row.description" type="info" size="small">{{ scope.row.description }}</el-text>
              <el-tooltip v-if="scope.row.last_error" :content="scope.row.last_error" placement="top">
                <el-text type="danger" size="small" truncated class="plugin-last-error">{{ scope.row.last_error }}</el-text>
              </el-tooltip>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="version" label="版本" width="100" />
        <el-table-column label="权限" min-width="190">
          <template #default="scope">
            <el-tooltip :content="scope.row.permissions.map(permissionName).join('、') || '无额外权限'" placement="top">
              <el-space wrap :size="4">
                <el-tag v-for="permission in scope.row.permissions.slice(0, 2)" :key="permission" size="small" effect="plain">{{ permissionName(permission) }}</el-tag>
                <el-tag v-if="scope.row.permissions.length > 2" size="small" type="info" effect="plain">+{{ scope.row.permissions.length - 2 }}</el-tag>
                <el-tag v-if="scope.row.permissions.length === 0" size="small" type="info" effect="plain">无</el-tag>
              </el-space>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="scope">
            <el-tag :type="statusMeta(scope.row).type" size="small" effect="plain">{{ statusMeta(scope.row).label }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="启用" width="100">
          <template #default="scope">
            <el-switch
              :model-value="scope.row.enabled"
              :loading="switchingIds.has(scope.row.id)"
              :width="56"
              inline-prompt
              active-text="启用"
              inactive-text="停用"
              @change="value => toggleEnabled(scope.row, Boolean(value))"
            />
          </template>
        </el-table-column>
        <el-table-column label="最近测试" width="170">
          <template #default="scope">{{ formatDateTime(scope.row.tested_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="260" fixed="right">
          <template #default="scope">
            <el-space :size="4">
              <el-button link type="primary" :icon="Setting" @click="openConfig(scope.row)">配置</el-button>
              <el-button link type="primary" :loading="testingIds.has(scope.row.id)" @click="runTest(scope.row)">测试</el-button>
              <el-button link type="primary" @click="openUpgrade(scope.row)">升级</el-button>
              <el-dropdown trigger="click" @command="command => handleMoreCommand(String(command), scope.row)">
                <el-button link type="primary">更多<el-icon class="el-icon--right"><ArrowDown /></el-icon></el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="cache" :icon="Refresh">清除缓存</el-dropdown-item>
                    <el-dropdown-item command="delete" :icon="Delete" :disabled="scope.row.enabled" divided>删除插件</el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </el-space>
          </template>
        </el-table-column>
        <template #empty><el-empty description="暂未安装插件" /></template>
      </el-table>
      <TablePagination v-model:current-page="currentPage" v-model:page-size="pageSize" :total="plugins.length" />
    </el-card>

    <el-dialog v-model="installVisible" title="安装插件" width="520px" destroy-on-close @closed="installFile = undefined; installFileList = []">
      <el-form label-position="top">
        <el-form-item label="插件包">
          <el-upload
            class="plugin-upload"
            v-model:file-list="installFileList"
            drag
            action="#"
            accept=".zip"
            :auto-upload="false"
            :disabled="installing"
            :limit="1"
            :on-change="handleInstallChange"
            :on-remove="handleInstallRemove"
          >
            <el-icon class="el-icon--upload"><UploadFilled /></el-icon>
            <div class="el-upload__text">拖拽 ZIP 到此处，或<em>点击选择</em></div>
            <template #tip>
              <div class="el-upload__tip">插件包需包含 manifest.json 与 WASM 入口文件</div>
            </template>
          </el-upload>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button :disabled="installing" @click="installVisible = false">取消</el-button>
        <el-button type="primary" :loading="installing" @click="submitInstall">安装</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="upgradeVisible" title="升级插件" width="520px" destroy-on-close @closed="upgradeFile = undefined; upgradeFileList = []">
      <el-form label-position="top">
        <el-form-item label="目标插件">
          <el-input :model-value="pluginDisplay(upgradePlugin)" disabled />
        </el-form-item>
        <el-form-item label="新版本插件包">
          <el-upload
            class="plugin-upload"
            v-model:file-list="upgradeFileList"
            drag
            action="#"
            accept=".zip"
            :auto-upload="false"
            :disabled="upgrading"
            :limit="1"
            :on-change="handleUpgradeChange"
            :on-remove="handleUpgradeRemove"
          >
            <el-icon class="el-icon--upload"><UploadFilled /></el-icon>
            <div class="el-upload__text">拖拽 ZIP 到此处，或<em>点击选择</em></div>
            <template #tip>
              <div class="el-upload__tip">插件 ID 必须与已安装插件一致；权限变化后需要重新确认启用</div>
            </template>
          </el-upload>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button :disabled="upgrading" @click="upgradeVisible = false">取消</el-button>
        <el-button type="primary" :loading="upgrading" @click="submitUpgrade">升级</el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="configVisible" :title="configPlugin ? `配置 ${configPlugin.name}` : '配置插件'" direction="rtl" size="640px" :close-on-click-modal="false" destroy-on-close>
      <template v-if="configPlugin">
        <el-descriptions :column="2" border size="small" class="plugin-drawer-summary">
          <el-descriptions-item label="插件 ID">{{ configPlugin.id }}</el-descriptions-item>
          <el-descriptions-item label="版本">{{ configPlugin.version }}</el-descriptions-item>
          <el-descriptions-item label="权限" :span="2">
            <el-space wrap :size="4">
              <el-tag v-for="permission in configPlugin.permissions" :key="permission" size="small" effect="plain">{{ permissionName(permission) }}</el-tag>
              <el-tag v-if="configPlugin.permissions.length === 0" size="small" type="info" effect="plain">无额外权限</el-tag>
            </el-space>
          </el-descriptions-item>
        </el-descriptions>
        <el-form ref="configFormRef" :model="configForm" :rules="configRules" label-position="top" status-icon class="plugin-config-form">
          <el-form-item v-for="field in configFields" :key="field.key" :prop="field.key">
            <template #label>
              <span>{{ field.label }}</span>
              <el-tag v-if="field.secret" :type="configPlugin.secret_configured[field.key] ? 'success' : 'info'" size="small" effect="plain" class="plugin-field-label-tag">
                {{ configPlugin.secret_configured[field.key] ? '已配置' : '未配置' }}
              </el-tag>
            </template>
            <div class="plugin-field">
              <PluginFieldControl
                v-model="configForm[field.key]"
                :field="field"
                :disabled="Boolean(field.secret && clearSecrets[field.key])"
                :placeholder="field.secret ? secretPlaceholder(configPlugin, field.key, field.label) : undefined"
                :configured-secrets="configPlugin.secret_configured"
                :clear-secrets="clearSecrets"
                @update:clear-secret="(path, value) => clearSecrets[path] = value"
              />
              <el-text v-if="field.description" type="info" size="small">{{ field.description }}</el-text>
              <el-checkbox v-if="field.secret && configPlugin.secret_configured[field.key] && !field.required" v-model="clearSecrets[field.key]" class="plugin-secret-clear">清除已保存值</el-checkbox>
            </div>
          </el-form-item>
          <el-form-item class="plugin-switch-item">
            <div class="plugin-switch-row">
              <div class="plugin-switch-copy">
                <span class="plugin-switch-title">成员可用</span>
                <el-text type="info" size="small">开启后普通成员可在创建短链时使用该插件目标；关闭后仅管理员可用</el-text>
              </div>
              <el-switch v-model="configForm.member_usable" aria-label="成员可用" />
            </div>
          </el-form-item>
        </el-form>
        <el-text v-if="configPlugin.allowed_host_fields?.length" type="info" size="small" class="plugin-host-note">
          出站域名白名单来自配置字段：{{ configPlugin.allowed_host_fields.join('、') }}
        </el-text>
      </template>
      <template #footer>
        <el-button :disabled="configSaving" @click="configVisible = false">取消</el-button>
        <el-button type="primary" :loading="configSaving" @click="saveConfig">保存配置</el-button>
      </template>
    </el-drawer>

    <el-dialog v-model="testVisible" :title="`连接测试 · ${testPlugin?.name || ''}`" width="720px" destroy-on-close>
      <el-descriptions :column="2" border>
        <el-descriptions-item label="测试结果">
          <el-tag :type="testResult?.ok ? 'success' : 'danger'" effect="plain">{{ testResult?.ok ? '通过' : '失败' }}</el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="测试时间">{{ formatDateTime(testResult?.tested_at) }}</el-descriptions-item>
      </el-descriptions>
      <el-table :data="testResult?.steps || []" size="small" stripe class="plugin-test-table">
        <el-table-column prop="name" label="步骤" width="140" />
        <el-table-column label="状态" width="90">
          <template #default="scope">
            <el-tag :type="scope.row.ok ? 'success' : 'danger'" size="small">{{ scope.row.ok ? '通过' : '失败' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="duration_ms" label="耗时" width="100">
          <template #default="scope">{{ scope.row.duration_ms }} ms</template>
        </el-table-column>
        <el-table-column prop="message" label="说明" min-width="240" show-overflow-tooltip />
        <template #empty><el-empty description="暂无测试步骤" :image-size="56" /></template>
      </el-table>
      <template #footer>
        <el-button @click="testVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

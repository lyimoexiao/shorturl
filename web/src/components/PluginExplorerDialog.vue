<script setup lang="ts">
import { ArrowUp, Document, FolderOpened, Refresh, Search } from '@element-plus/icons-vue'
import { computed, nextTick, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api, type AvailablePlugin, type BrowseEntry, type BrowseResult } from '../api'
import TablePagination from './TablePagination.vue'

const props = defineProps<{
  modelValue: boolean
  plugin?: AvailablePlugin
  initialSource?: string
  initialPath?: string
  multiple?: boolean
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  select: [payload: { source: string; entries: BrowseEntry[] }]
}>()

const loading = ref(false)
const errorMessage = ref('')
const result = ref<BrowseResult>()
const source = ref('')
const path = ref('/')
const page = ref(1)
const pageSize = ref(20)
const selected = ref<BrowseEntry[]>([])
const tableRef = ref<{ clearSelection: () => void }>()
let skipPageWatch = false

const entries = computed(() => result.value?.entries || [])
const total = computed(() => result.value?.total || 0)
const selectedLabel = computed(() => selected.value.length > 0 ? `已选择 ${selected.value.length} 个文件` : '请选择要跳转的文件')
const singleSelectedPath = computed(() => props.multiple ? '' : (selected.value[0]?.path || ''))

function errorMessageOf(error: unknown, fallback: string) {
  return (error as { response?: { data?: { error?: string } } })?.response?.data?.error || fallback
}

function initialDirectory(raw?: string) {
  const value = (raw || '/').trim() || '/'
  if (value.endsWith('/')) return value
  const lastSegment = value.slice(value.lastIndexOf('/') + 1)
  if (!lastSegment.includes('.')) return value
  const parent = value.slice(0, value.lastIndexOf('/'))
  return parent || '/'
}

function resetSelection() {
  selected.value = []
  tableRef.value?.clearSelection()
}

async function load() {
  if (!props.plugin) return
  loading.value = true
  errorMessage.value = ''
  try {
    const response = await api.post<BrowseResult>(`/plugins/${encodeURIComponent(props.plugin.id)}/browse`, {
      source: source.value || undefined,
      path: path.value || '/',
      page: page.value,
      page_size: pageSize.value
    })
    result.value = response.data
    if (response.data.source) source.value = response.data.source
    path.value = response.data.path || path.value
  } catch (error) {
    result.value = undefined
    errorMessage.value = errorMessageOf(error, '加载目录失败')
  } finally {
    loading.value = false
  }
}

function open() {
  source.value = props.initialSource || ''
  path.value = initialDirectory(props.initialPath)
  if (page.value !== 1) {
    skipPageWatch = true
    page.value = 1
  }
  resetSelection()
  void nextTick(load)
}

watch(() => props.modelValue, visible => {
  if (visible) open()
})

watch([page, pageSize], () => {
  if (skipPageWatch) {
    skipPageWatch = false
    return
  }
  if (props.modelValue) void load()
})

function changeSource() {
  if (page.value !== 1) {
    skipPageWatch = true
    page.value = 1
  }
  path.value = '/'
  resetSelection()
  void load()
}

function navigate(newPath: string) {
  path.value = newPath || '/'
  if (page.value !== 1) {
    skipPageWatch = true
    page.value = 1
  }
  resetSelection()
  void load()
}

function enterEntry(entry: BrowseEntry) {
  if (entry.is_dir) {
    navigate(entry.path)
    return
  }
  if (!entry.selectable) return
  if (!props.multiple) {
    selected.value = [entry]
    tableRef.value?.clearSelection()
    return
  }
  const exists = selected.value.some(item => item.path === entry.path)
  selected.value = exists
    ? selected.value.filter(item => item.path !== entry.path)
    : [...selected.value, entry]
}

function selectSingle(entry: BrowseEntry) {
  if (!entry.selectable) return
  selected.value = [entry]
}

function handleSelectionChange(rows: BrowseEntry[]) {
  if (props.multiple) selected.value = rows
}

function confirm() {
  if (selected.value.length === 0) {
    ElMessage.warning('请先选择文件')
    return
  }
  emit('select', { source: source.value, entries: [...selected.value] })
  emit('update:modelValue', false)
}

function formatSize(size?: number) {
  if (size === undefined || size === null) return '-'
  if (size < 1024) return `${size} B`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`
  if (size < 1024 * 1024 * 1024) return `${(size / 1024 / 1024).toFixed(1)} MB`
  return `${(size / 1024 / 1024 / 1024).toFixed(2)} GB`
}

function formatModified(value?: string) {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString('zh-CN')
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    :title="plugin ? `${plugin.name} Explorer` : '资源浏览'"
    width="880px"
    destroy-on-close
    @update:model-value="value => emit('update:modelValue', value)"
  >
    <div class="explorer-toolbar">
      <el-select
        v-model="source"
        placeholder="选择实例"
        class="explorer-source-select"
        :disabled="loading || !result?.sources.length"
        @change="changeSource"
      >
        <el-option v-for="item in result?.sources || []" :key="item.id" :label="item.label" :value="item.id" />
      </el-select>
      <el-input
        v-model="path"
        placeholder="输入目录路径"
        class="explorer-path-input"
        @keyup.enter="navigate(path)"
      />
      <el-button :icon="ArrowUp" :disabled="!result?.parent || loading" @click="navigate(result?.parent || '/')">上一级</el-button>
      <el-button :icon="Refresh" :loading="loading" @click="load">刷新</el-button>
      <el-button type="primary" plain :icon="Search" :disabled="loading" @click="navigate(path)">转到</el-button>
    </div>
    <el-text v-if="errorMessage" type="danger" size="small" class="explorer-error">{{ errorMessage }}</el-text>
    <el-table
      ref="tableRef"
      v-loading="loading"
      :data="entries"
      row-key="path"
      height="420"
      @selection-change="handleSelectionChange"
    >
      <el-table-column v-if="multiple" type="selection" width="48" :selectable="row => row.selectable" reserve-selection />
      <el-table-column v-else width="48" align="center">
        <template #default="scope">
          <el-radio
            :model-value="singleSelectedPath"
            :value="scope.row.path"
            :disabled="!scope.row.selectable"
            @change="selectSingle(scope.row)"
          />
        </template>
      </el-table-column>
      <el-table-column label="名称" min-width="300">
        <template #default="scope">
          <el-button v-if="scope.row.is_dir" link type="primary" class="explorer-entry-button" @click="enterEntry(scope.row)">
            <el-icon><FolderOpened /></el-icon>
            <span>{{ scope.row.name }}</span>
          </el-button>
          <el-button v-else link class="explorer-entry-button explorer-file-button" @click="enterEntry(scope.row)">
            <el-icon><Document /></el-icon>
            <span>{{ scope.row.name }}</span>
          </el-button>
        </template>
      </el-table-column>
      <el-table-column label="类型" width="90">
        <template #default="scope">
          <el-tag :type="scope.row.is_dir ? 'warning' : 'info'" size="small" effect="plain">
            {{ scope.row.is_dir ? '目录' : '文件' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="大小" width="110" align="right">
        <template #default="scope">{{ scope.row.is_dir ? '-' : formatSize(scope.row.size) }}</template>
      </el-table-column>
      <el-table-column label="修改时间" width="170">
        <template #default="scope">
          <el-text v-if="!scope.row.is_dir" size="small" type="info">{{ formatModified(scope.row.modified) }}</el-text>
          <el-text v-else size="small" type="info">-</el-text>
        </template>
      </el-table-column>
      <template #empty>
        <el-empty :image-size="64" description="当前目录为空" />
      </template>
    </el-table>
    <TablePagination v-model:current-page="page" v-model:page-size="pageSize" :total="total" />
    <template #footer>
      <div class="explorer-footer">
        <el-text type="info" size="small">{{ selectedLabel }}</el-text>
        <el-space>
          <el-button @click="emit('update:modelValue', false)">取消</el-button>
          <el-button type="primary" :disabled="selected.length === 0" @click="confirm">确定选择</el-button>
        </el-space>
      </div>
    </template>
  </el-dialog>
</template>

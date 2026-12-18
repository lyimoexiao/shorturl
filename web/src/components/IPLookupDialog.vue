<script setup lang="ts">
import { isAxiosError } from 'axios'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { api, type IPAttribution } from '../api'

const props = defineProps<{ modelValue: boolean; ip?: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const visible = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})
const loading = ref(false)
const result = ref<IPAttribution | null>(null)
const errorMessage = ref('')
let requestSequence = 0
let activeController: AbortController | null = null

const hasAttribution = computed(() => {
  const item = result.value
  if (!item)
    return false
  return Boolean(
    item.country_code
    || item.country_name
    || item.province
    || item.city
    || item.county
    || item.asn
    || item.asn_organization
    || item.isp,
  )
})
const countryRegion = computed(() => {
  const item = result.value
  if (!item)
    return '-'
  if (item.country_name && item.country_code)
    return `${item.country_name} (${item.country_code})`
  return item.country_name || item.country_code || '-'
})
const asnText = computed(() => result.value?.asn ? `AS${result.value.asn}` : '-')
const operatorText = computed(() => result.value?.isp?.trim() || '-')
const networkOrganizationText = computed(() => result.value?.asn_organization?.trim() || '-')

watch(
  () => [props.modelValue, props.ip] as const,
  ([open, ip]) => {
    if (open && ip) {
      void loadAttribution(ip)
      return
    }
    if (!open)
      cancelPendingRequest()
  },
)

onBeforeUnmount(cancelPendingRequest)

function cancelPendingRequest() {
  requestSequence += 1
  activeController?.abort()
  activeController = null
}

function resetState() {
  cancelPendingRequest()
  result.value = null
  errorMessage.value = ''
  loading.value = false
}

async function loadAttribution(address = props.ip || '') {
  const sequence = ++requestSequence
  activeController?.abort()
  const controller = new AbortController()
  activeController = controller
  loading.value = true
  errorMessage.value = ''
  result.value = null
  try {
    const response = await api.get<IPAttribution>('/geo/lookup', {
      params: { ip: address },
      signal: controller.signal,
    })
    if (sequence !== requestSequence)
      return
    result.value = response.data
  } catch (error) {
    if (sequence !== requestSequence || (isAxiosError(error) && error.code === 'ERR_CANCELED'))
      return
    if (isAxiosError(error) && error.response?.status === 503) {
      errorMessage.value = '未配置 GeoIP 数据库，无法查询 IP 归属信息'
      return
    }
    if (isAxiosError(error) && error.response?.status === 400) {
      errorMessage.value = 'IP 地址格式无效，无法查询归属信息'
      return
    }
    const message = isAxiosError<{ error?: string }>(error) ? error.response?.data?.error : ''
    errorMessage.value = message || '查询 IP 归属信息失败'
  } finally {
    if (sequence === requestSequence) {
      loading.value = false
      if (activeController === controller)
        activeController = null
    }
  }
}
</script>

<template>
  <el-dialog
    v-model="visible"
    :title="ip ? `IP 归属信息 · ${ip}` : 'IP 归属信息'"
    width="680px"
    destroy-on-close
    @closed="resetState"
  >
    <div v-loading="loading" class="ip-lookup-dialog">
      <template v-if="!loading && !errorMessage && result">
        <el-descriptions :column="2" :label-width="100" border>
          <el-descriptions-item label="IP">{{ result.ip }}</el-descriptions-item>
          <el-descriptions-item label="国家地区">{{ countryRegion }}</el-descriptions-item>
          <el-descriptions-item label="省/直辖市">{{ result.province || '-' }}</el-descriptions-item>
          <el-descriptions-item label="城市">{{ result.city || '-' }}</el-descriptions-item>
          <el-descriptions-item label="区县">{{ result.county || '-' }}</el-descriptions-item>
          <el-descriptions-item label="ASN">{{ asnText }}</el-descriptions-item>
          <el-descriptions-item label="运营商">{{ operatorText }}</el-descriptions-item>
          <el-descriptions-item label="网络组织">{{ networkOrganizationText }}</el-descriptions-item>
        </el-descriptions>
        <el-text v-if="!hasAttribution" type="info" size="small" class="ip-lookup-note">
          未查询到该 IP 的地域或运营商信息，可能是内网、保留地址或数据库未覆盖。
        </el-text>
        <el-text v-else type="info" size="small" class="ip-lookup-note">
          运营商来自 GeoCN，ASN 与网络组织来自 GeoLite2-ASN；内网及保留地址可能无归属数据。
        </el-text>
      </template>
      <el-empty v-else-if="!loading && errorMessage" :image-size="72" :description="errorMessage">
        <el-button type="primary" @click="loadAttribution()">重新查询</el-button>
      </el-empty>
      <el-empty v-else-if="!loading" :image-size="72" description="暂无 IP 归属信息" />
    </div>
    <template #footer>
      <el-button @click="visible = false">关闭</el-button>
    </template>
  </el-dialog>
</template>

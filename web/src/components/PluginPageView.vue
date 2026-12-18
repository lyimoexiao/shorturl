<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api, type PluginPage } from '../api'
import { useThemeStore } from '../stores/theme'

const route = useRoute()
const theme = useThemeStore()
const pages = ref<PluginPage[]>([])
const loading = ref(false)
const loaded = ref(false)
const frameRef = ref<HTMLIFrameElement>()

const pluginId = computed(() => String(route.params.pluginId || ''))
const pageKey = computed(() => String(route.params.pageKey || ''))
const currentPage = computed(() => pages.value.find(page => page.plugin_id === pluginId.value && page.key === pageKey.value))
const frameUrl = computed(() => {
  if (!currentPage.value)
    return ''
  const url = new URL(currentPage.value.frame_url, window.location.origin)
  url.searchParams.set('theme', theme.mode)
  return url.pathname + url.search + url.hash
})

function syncTheme() {
  frameRef.value?.contentWindow?.postMessage({ type: 'shorturl:theme', theme: theme.mode }, window.location.origin)
}

async function loadPages() {
  loading.value = true
  try {
    const response = await api.get<PluginPage[]>('/plugins/pages')
    pages.value = response.data
  } catch {
    pages.value = []
  } finally {
    loading.value = false
    loaded.value = true
  }
}

onMounted(loadPages)
watch(() => [pluginId.value, pageKey.value], loadPages)
watch(() => theme.mode, syncTheme)
</script>

<template>
  <div v-loading="loading" class="plugin-page-view">
    <iframe
      v-if="currentPage"
      ref="frameRef"
      :key="currentPage.frame_url"
      :src="frameUrl"
      :title="currentPage.title"
      class="plugin-page-frame"
      referrerpolicy="no-referrer"
      @load="syncTheme"
    />
    <el-empty v-else-if="loaded && !loading" description="插件页面不存在或已停用" />
  </div>
</template>

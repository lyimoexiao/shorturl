<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Coin, Connection, DataAnalysis, Grid, Key, Link, List, Lock, Monitor, Moon, Setting, Sunny, SwitchButton, User } from '@element-plus/icons-vue'
import { RouterView, useRoute, useRouter } from 'vue-router'
import { api, type PluginPage } from '../api'
import { useAdminStore } from '../stores/admin'
import { useSessionStore } from '../stores/session'
import { useThemeStore } from '../stores/theme'

type MenuKey = 'overview' | 'links' | 'users' | 'plugins' | 'keys' | 'access' | 'sessions' | 'passkeys' | 'audit' | 'cache' | 'settings'

const session = useSessionStore()
const admin = useAdminStore()
const theme = useThemeStore()
const route = useRoute()
const router = useRouter()
const pluginPages = ref<PluginPage[]>([])
const activeMenu = computed(() => {
  if (route.name === 'plugin-page')
    return `plugin-page|${String(route.params.pluginId || '')}|${String(route.params.pageKey || '')}`
  return (route.name as string) || 'overview'
})
const isAdmin = computed(() => session.user?.role === 'admin')
const menuPluginPages = computed(() => isAdmin.value ? pluginPages.value.filter(page => page.menu) : [])
const currentPluginPage = computed(() => pluginPages.value.find(page =>
  page.plugin_id === String(route.params.pluginId || '') && page.key === String(route.params.pageKey || '')))
const themeToggleLabel = computed(() => theme.isDark ? '切换至亮色模式' : '切换至暗色模式')
const menuTitles: Record<MenuKey, string> = {
  overview: '总览',
  links: '短链管理',
  users: '用户管理',
  plugins: '插件管理',
  keys: 'API Key',
  access: '访问记录',
  sessions: '登录会话',
  passkeys: 'Passkey',
  audit: '操作审计',
  cache: '缓存管理',
  settings: '系统设置'
}
const pageHeading = computed(() => {
  if (route.name === 'plugin-page') return currentPluginPage.value?.title || '插件页面'
  return menuTitles[activeMenu.value as MenuKey] || ''
})

function selectMenu(value: string) {
  if (value.startsWith('plugin-page|')) {
    const [, pluginId, pageKey] = value.split('|')
    router.push({ name: 'plugin-page', params: { pluginId, pageKey } })
    return
  }
  router.push({ name: value as MenuKey })
}

async function loadPluginPages() {
  if (!isAdmin.value) {
    pluginPages.value = []
    return
  }
  try {
    const response = await api.get<PluginPage[]>('/plugins/pages')
    pluginPages.value = response.data
  } catch {
    pluginPages.value = []
  }
}

async function logout() {
  await session.logout()
  await router.push({ name: 'login' })
}

onMounted(async () => {
  void loadPluginPages()
  try {
    await admin.loadAll(Boolean(isAdmin.value))
  } catch {
    ElMessage.error('加载后台数据失败')
  }
})

watch(() => route.name, () => {
  void loadPluginPages()
})
</script>

<template>
  <el-container class="admin-layout">
    <el-aside width="232px" class="admin-aside">
      <div class="aside-brand">
        <el-avatar :size="40" :icon="Link" class="aside-logo" />
        <div>
          <strong>ShortURL</strong>
          <el-text size="small" type="info">短链管理后台</el-text>
        </div>
      </div>
      <el-scrollbar class="admin-menu-scroll">
        <el-menu :default-active="activeMenu" class="admin-menu" @select="selectMenu">
          <el-menu-item index="overview"><el-icon><DataAnalysis /></el-icon><span>总览</span></el-menu-item>
          <el-menu-item index="links"><el-icon><Link /></el-icon><span>短链管理</span></el-menu-item>
          <el-menu-item index="keys"><el-icon><Key /></el-icon><span>API Key</span></el-menu-item>
          <el-menu-item index="access"><el-icon><List /></el-icon><span>访问记录</span></el-menu-item>
          <el-menu-item index="sessions"><el-icon><Monitor /></el-icon><span>登录会话</span></el-menu-item>
          <el-menu-item index="passkeys"><el-icon><Lock /></el-icon><span>Passkey</span></el-menu-item>
          <template v-if="isAdmin">
            <el-menu-item index="users"><el-icon><User /></el-icon><span>用户管理</span></el-menu-item>
            <el-menu-item index="plugins"><el-icon><Connection /></el-icon><span>插件管理</span></el-menu-item>
            <el-menu-item index="audit"><el-icon><List /></el-icon><span>操作审计</span></el-menu-item>
            <el-menu-item index="cache"><el-icon><Coin /></el-icon><span>缓存管理</span></el-menu-item>
            <el-menu-item index="settings"><el-icon><Setting /></el-icon><span>系统设置</span></el-menu-item>
            <el-menu-item
              v-for="page in menuPluginPages"
              :key="page.frame_url"
              :index="`plugin-page|${page.plugin_id}|${page.key}`"
              :title="page.plugin_name"
            >
              <el-icon><Grid /></el-icon><span>{{ page.title }}</span>
            </el-menu-item>
          </template>
        </el-menu>
      </el-scrollbar>
      <div class="aside-footer">
        <el-dropdown class="profile-dropdown" trigger="click">
          <div class="profile-trigger">
            <el-avatar :size="32">{{ session.user?.username.slice(0, 1).toUpperCase() }}</el-avatar>
            <div>
              <strong>{{ session.user?.username }}</strong>
              <el-text size="small" type="info">{{ session.user?.role }}</el-text>
            </div>
          </div>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item :icon="SwitchButton" @click="logout">退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-tooltip :content="themeToggleLabel" placement="top">
          <el-button
            circle
            class="aside-theme-toggle"
            :icon="theme.isDark ? Sunny : Moon"
            :aria-label="themeToggleLabel"
            @click="theme.toggle()"
          />
        </el-tooltip>
      </div>
    </el-aside>

    <el-container>
      <el-main class="admin-main">
        <el-scrollbar class="admin-main-scroll">
          <div class="admin-main-content">
            <div class="page-container">
              <div class="page-heading">
                <h1>{{ pageHeading }}</h1>
              </div>
              <RouterView />
            </div>
          </div>
        </el-scrollbar>
      </el-main>
    </el-container>
  </el-container>
</template>

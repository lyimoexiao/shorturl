<script setup lang="ts">
import { computed, onMounted, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Coin, Connection, DataAnalysis, Key, Link, List, Monitor, Moon, Setting, Sunny, SwitchButton, User } from '@element-plus/icons-vue'
import { RouterView, useRoute, useRouter } from 'vue-router'
import { useAdminStore } from '../stores/admin'
import { useSessionStore } from '../stores/session'
import { useThemeStore } from '../stores/theme'

type MenuKey = 'overview' | 'links' | 'users' | 'plugins' | 'keys' | 'access' | 'sessions' | 'audit' | 'cache' | 'settings'

const session = useSessionStore()
const admin = useAdminStore()
const theme = useThemeStore()
const route = useRoute()
const router = useRouter()
const activeMenu = computed<MenuKey>(() => (route.name as MenuKey) || 'overview')
const isAdmin = computed(() => session.user?.role === 'admin')
const themeToggleLabel = computed(() => theme.isDark ? '切换至亮色模式' : '切换至暗色模式')
const menuTitle: Record<MenuKey, string> = {
  overview: '总览',
  links: '短链管理',
  users: '用户管理',
  plugins: '插件管理',
  keys: 'API Key',
  access: '访问记录',
  sessions: '登录会话',
  audit: '操作审计',
  cache: '缓存管理',
  settings: '系统设置'
}

function selectMenu(value: string) {
  router.push({ name: value as MenuKey })
}

async function loadCurrentView() {
  try {
    if (activeMenu.value === 'access') await admin.loadAccessLogs()
    if (activeMenu.value === 'audit' && isAdmin.value) await admin.loadAuditLogs()
  } catch {
    ElMessage.error('加载页面数据失败')
  }
}

async function logout() {
  await session.logout()
  await router.push({ name: 'login' })
}

onMounted(async () => {
  try {
    await admin.loadAll(Boolean(isAdmin.value))
  } catch {
    ElMessage.error('加载后台数据失败')
  }
})

watch(() => activeMenu.value, loadCurrentView)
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
      <el-menu :default-active="activeMenu" class="admin-menu" @select="selectMenu">
        <el-menu-item index="overview"><el-icon><DataAnalysis /></el-icon><span>总览</span></el-menu-item>
        <el-menu-item index="links"><el-icon><Link /></el-icon><span>短链管理</span></el-menu-item>
        <el-menu-item index="keys"><el-icon><Key /></el-icon><span>API Key</span></el-menu-item>
        <el-menu-item index="access"><el-icon><List /></el-icon><span>访问记录</span></el-menu-item>
        <el-menu-item index="sessions"><el-icon><Monitor /></el-icon><span>登录会话</span></el-menu-item>
        <template v-if="isAdmin">
          <el-menu-item index="users"><el-icon><User /></el-icon><span>用户管理</span></el-menu-item>
          <el-menu-item index="plugins"><el-icon><Connection /></el-icon><span>插件管理</span></el-menu-item>
          <el-menu-item index="audit"><el-icon><List /></el-icon><span>操作审计</span></el-menu-item>
          <el-menu-item index="cache"><el-icon><Coin /></el-icon><span>缓存管理</span></el-menu-item>
          <el-menu-item index="settings"><el-icon><Setting /></el-icon><span>系统设置</span></el-menu-item>
        </template>
      </el-menu>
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
        <div class="page-container">
          <div class="page-heading">
            <h1>{{ menuTitle[activeMenu] }}</h1>
          </div>
          <RouterView />
        </div>
      </el-main>
    </el-container>
  </el-container>
</template>

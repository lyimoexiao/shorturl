import { createRouter, createWebHistory } from 'vue-router'
import { useSessionStore } from '../stores/session'

export const router = createRouter({
  history: createWebHistory('/admin/'),
  routes: [
    { path: '/login', name: 'login', component: () => import('../components/LoginView.vue') },
    {
      path: '/',
      component: () => import('../components/AdminLayout.vue'),
      meta: { requiresAuth: true },
      children: [
        { path: '', name: 'overview', component: () => import('../components/DashboardView.vue') },
        { path: 'links', name: 'links', component: () => import('../components/LinksView.vue') },
        { path: 'keys', name: 'keys', component: () => import('../components/ApiKeysView.vue') },
        { path: 'access', name: 'access', component: () => import('../components/LogsView.vue'), props: { kind: 'access' } },
        { path: 'sessions', name: 'sessions', component: () => import('../components/SessionsView.vue') },
        { path: 'passkeys', name: 'passkeys', component: () => import('../components/PasskeysView.vue') },
        { path: 'users', name: 'users', component: () => import('../components/UsersView.vue'), meta: { admin: true } },
        { path: 'plugins', name: 'plugins', component: () => import('../components/PluginsView.vue'), meta: { admin: true } },
        { path: 'audit', name: 'audit', component: () => import('../components/LogsView.vue'), props: { kind: 'audit' }, meta: { admin: true } },
        { path: 'cache', name: 'cache', component: () => import('../components/CacheView.vue'), meta: { admin: true } },
        { path: 'settings', name: 'settings', component: () => import('../components/SettingsView.vue'), meta: { admin: true } },
        { path: 'plugin-pages/:pluginId/:pageKey', name: 'plugin-page', component: () => import('../components/PluginPageView.vue'), meta: { admin: true } }
      ]
    },
    { path: '/:pathMatch(.*)*', redirect: '/login' }
  ]
})

router.beforeEach(async to => {
  const session = useSessionStore()
  if (!session.ready) await session.restore()
  if (to.meta.requiresAuth && !session.user) return { name: 'login' }
  if (to.name === 'login' && session.user) return { name: 'overview' }
  if (to.meta.admin && session.user?.role !== 'admin') return { name: 'overview' }
  return true
})

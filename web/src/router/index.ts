import { createRouter, createWebHistory } from 'vue-router'
import { useSessionStore } from '../stores/session'
import AdminLayout from '../components/AdminLayout.vue'
import LoginView from '../components/LoginView.vue'
import DashboardView from '../components/DashboardView.vue'
import LinksView from '../components/LinksView.vue'
import UsersView from '../components/UsersView.vue'
import ApiKeysView from '../components/ApiKeysView.vue'
import LogsView from '../components/LogsView.vue'
import SettingsView from '../components/SettingsView.vue'

export const router = createRouter({
  history: createWebHistory('/admin/'),
  routes: [
    { path: '/login', name: 'login', component: LoginView },
    {
      path: '/',
      component: AdminLayout,
      meta: { requiresAuth: true },
      children: [
        { path: '', name: 'overview', component: DashboardView },
        { path: 'links', name: 'links', component: LinksView },
        { path: 'keys', name: 'keys', component: ApiKeysView },
        { path: 'access', name: 'access', component: LogsView, props: { kind: 'access' } },
        { path: 'users', name: 'users', component: UsersView, meta: { admin: true } },
        { path: 'audit', name: 'audit', component: LogsView, props: { kind: 'audit' }, meta: { admin: true } },
        { path: 'settings', name: 'settings', component: SettingsView, meta: { admin: true } }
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

import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import 'element-plus/dist/index.css'
import 'element-plus/theme-chalk/dark/css-vars.css'
import './style.css'
import App from './App.vue'
import { router } from './router'
import { applyThemeMode, resolveThemeMode } from './stores/theme'

applyThemeMode(resolveThemeMode())
createApp(App).use(createPinia()).use(ElementPlus).use(router).mount('#app')

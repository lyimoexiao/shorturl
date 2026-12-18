import { computed, ref } from 'vue'
import { defineStore } from 'pinia'

export type ThemeMode = 'light' | 'dark'

const THEME_STORAGE_KEY = 'shorturl-theme'

function readStoredTheme(): ThemeMode | null {
  try {
    const storedMode = window.localStorage.getItem(THEME_STORAGE_KEY)
    if (storedMode === 'light' || storedMode === 'dark')
      return storedMode
    return null
  } catch {
    return null
  }
}

export function resolveThemeMode(): ThemeMode {
  const storedMode = readStoredTheme()
  if (storedMode)
    return storedMode
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

export function applyThemeMode(mode: ThemeMode) {
  document.documentElement.classList.toggle('dark', mode === 'dark')
  document.documentElement.style.colorScheme = mode
}

function persistThemeMode(mode: ThemeMode) {
  try {
    window.localStorage.setItem(THEME_STORAGE_KEY, mode)
  } catch {}
}

export const useThemeStore = defineStore('theme', () => {
  const mode = ref<ThemeMode>(resolveThemeMode())
  const isDark = computed(() => mode.value === 'dark')

  applyThemeMode(mode.value)

  function setMode(value: ThemeMode) {
    mode.value = value
    applyThemeMode(value)
    persistThemeMode(value)
  }

  function toggle() {
    setMode(mode.value === 'dark' ? 'light' : 'dark')
  }

  return { mode, isDark, setMode, toggle }
})

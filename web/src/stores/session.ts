import { ref } from 'vue'
import { defineStore } from 'pinia'
import { api, type User } from '../api'
import { getPasskeyAssertion, type PasskeyAssertionOptionsJSON, type PasskeyOptionsResponse } from '../webauthn'

export const useSessionStore = defineStore('session', () => {
  const user = ref<User | null>(null)
  const ready = ref(false)
  const loading = ref(false)
  const passkeyLoading = ref(false)

  async function restore() {
    try {
      const response = await api.get<User>('/auth/me')
      user.value = response.data
    } catch {
      user.value = null
    } finally {
      ready.value = true
    }
  }

  async function login(username: string, password: string) {
    loading.value = true
    try {
      const response = await api.post<User>('/auth/login', { username, password })
      user.value = response.data
    } finally {
      loading.value = false
    }
  }

  async function loginWithPasskey() {
    passkeyLoading.value = true
    try {
      const optionsResponse = await api.post<PasskeyOptionsResponse<PasskeyAssertionOptionsJSON>>('/auth/passkey/login/options')
      const credential = await getPasskeyAssertion(optionsResponse.data.options)
      const response = await api.post<User>(`/auth/passkey/login/verify?challenge_id=${encodeURIComponent(optionsResponse.data.challenge_id)}`, credential)
      user.value = response.data
    } finally {
      passkeyLoading.value = false
    }
  }

  async function logout() {
    await api.post('/auth/logout')
    user.value = null
  }

  return { user, ready, loading, passkeyLoading, restore, login, loginWithPasskey, logout }
})

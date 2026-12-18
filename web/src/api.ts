import axios from 'axios'

export const api = axios.create({ baseURL: '/api', withCredentials: true })

export interface User {
  id: number
  username: string
  role: string
  active: boolean
  created_at: string
}

export interface Rule {
  type: 'geo' | 'ua' | 'ref'
  mode?: 'allow' | 'deny'
  pattern?: string
  country_code?: string
  target_url?: string
  priority?: number
}

export interface Link {
  id: number
  code: string
  short_url: string
  destination_url: string
  owner_id: number
  active: boolean
  created_at: string
  expires_at?: string
  rules: Rule[]
}

export interface APIKey {
  id: number
  name: string
  prefix: string
  created_at: string
  last_used_at?: string
  revoked_at?: string
}

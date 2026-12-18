import type { FormItemRule } from 'element-plus'
import type { PluginField } from './api'

export type PluginScalarValue = string | number | boolean | undefined
export type PluginListItem = Record<string, PluginScalarValue>
export type PluginFormValue = PluginScalarValue | PluginListItem[]

export interface PluginFieldRuleOptions {
  configuredSecrets?: Record<string, boolean>
  secretPathPrefix?: string
}

export function initialScalarValue(field: PluginField, current?: unknown): PluginScalarValue {
  if (field.secret) return ''
  const raw = current ?? field.default
  if (field.type === 'boolean') {
    if (typeof raw === 'boolean') return raw
    return Boolean(raw)
  }
  if (field.type === 'number' || field.type === 'integer') {
    if (raw === undefined || raw === null || raw === '') return undefined
    const number = Number(raw)
    return Number.isFinite(number) ? number : undefined
  }
  if (field.type === 'select') {
    return typeof raw === 'string' ? raw : ''
  }
  return typeof raw === 'string' ? raw : ''
}

export function createListItem(field: PluginField): PluginListItem {
  return initialListItem(field, {})
}

function initialListItem(field: PluginField, current: unknown): PluginListItem {
  const source = current && typeof current === 'object' && !Array.isArray(current)
    ? current as Record<string, unknown>
    : {}
  const item: PluginListItem = {}
  for (const sub of field.item_fields || [])
    item[sub.key] = initialScalarValue(sub, source[sub.key])
  return item
}

export function initialFieldValue(field: PluginField, current?: unknown): PluginFormValue {
  if (field.type === 'list') {
    const raw = current ?? field.default
    if (!Array.isArray(raw)) return []
    return raw.map(item => initialListItem(field, item))
  }
  return initialScalarValue(field, current)
}

export function buildPluginFieldModel(fields: PluginField[], current?: Record<string, unknown>) {
  const model: Record<string, PluginFormValue> = {}
  for (const field of fields)
    model[field.key] = initialFieldValue(field, current?.[field.key])
  return model
}

function configuredAt(options: PluginFieldRuleOptions, path: string) {
  return Boolean(options.configuredSecrets?.[path])
}

export function buildPluginFieldRules(field: PluginField, options: PluginFieldRuleOptions = {}): FormItemRule[] {
  const rules: FormItemRule[] = []
  if (field.type === 'list') {
    rules.push({
      validator: (_rule, value: PluginFormValue, callback) => {
        const message = validateFieldValue(field, value, options, options.secretPathPrefix || '')
        if (message) callback(new Error(message))
        else callback()
      },
      trigger: 'change'
    })
    return rules
  }
  const trigger = field.type === 'boolean' || field.type === 'select' ? 'change' : 'blur'
  const secretPath = `${options.secretPathPrefix || ''}${field.key}`
  const skipRequired = field.secret && configuredAt(options, secretPath)
  if (field.required && field.type !== 'boolean' && !skipRequired) {
    rules.push({
      required: true,
      whitespace: field.type === 'string' || field.type === 'select',
      message: field.type === 'select' ? `请选择${field.label}` : `请填写${field.label}`,
      trigger
    })
  }
  if (field.type === 'string') {
    if (field.format === 'uri') {
      rules.push({
        validator: (_rule, value: string, callback) => {
          if (!value || isValidHTTPURL(value)) callback()
          else callback(new Error(`${field.label}必须是有效的 http 或 https 地址`))
        },
        trigger: 'blur'
      })
    }
    if (field.pattern) {
      let expression: RegExp | undefined
      try {
        expression = new RegExp(field.pattern)
      } catch {
        expression = undefined
      }
      if (expression) {
        rules.push({
          validator: (_rule, value: string, callback) => {
            if (!value || expression?.test(value)) callback()
            else callback(new Error(`${field.label}格式不正确`))
          },
          trigger: 'blur'
        })
      }
    }
  }
  if (field.type === 'number' || field.type === 'integer') {
    rules.push({
      validator: (_rule, value: number | undefined, callback) => {
        if (value === undefined || value === null) {
          callback()
          return
        }
        if (!Number.isFinite(value)) {
          callback(new Error(`${field.label}必须是数字`))
          return
        }
        if (field.type === 'integer' && !Number.isInteger(value)) {
          callback(new Error(`${field.label}必须是整数`))
          return
        }
        if (field.min !== undefined && value < field.min) {
          callback(new Error(`${field.label}不能小于 ${field.min}`))
          return
        }
        if (field.max !== undefined && value > field.max) {
          callback(new Error(`${field.label}不能大于 ${field.max}`))
          return
        }
        callback()
      },
      trigger: 'change'
    })
  }
  return rules
}

function validateScalar(field: PluginField, value: PluginScalarValue, options: PluginFieldRuleOptions, path: string): string | undefined {
  if (field.secret) {
    if (field.required && !configuredAt(options, path) && (typeof value !== 'string' || value.trim() === ''))
      return `请填写${field.label}`
    return undefined
  }
  if (field.type === 'boolean') {
    if (value === undefined || typeof value === 'boolean') return undefined
    return `${field.label}必须是布尔值`
  }
  if (field.type === 'string') {
    const text = typeof value === 'string' ? value : ''
    if (field.required && text.trim() === '') return `请填写${field.label}`
    if (text.trim() === '') return undefined
    if (field.format === 'uri' && !isValidHTTPURL(text)) return `${field.label}必须是有效的 http 或 https 地址`
    if (field.pattern) {
      try {
        if (!new RegExp(field.pattern).test(text)) return `${field.label}格式不正确`
      } catch {
        return undefined
      }
    }
    return undefined
  }
  if (field.type === 'select') {
    const text = typeof value === 'string' ? value : ''
    if (text === '' && !field.required) return undefined
    if (!(field.options || []).some(option => option.value === text)) return `请选择${field.label}`
    return undefined
  }
  if (field.type === 'number' || field.type === 'integer') {
    if (value === undefined || value === null || value === '') {
      return field.required ? `请填写${field.label}` : undefined
    }
    const number = Number(value)
    if (!Number.isFinite(number)) return `${field.label}必须是数字`
    if (field.type === 'integer' && !Number.isInteger(number)) return `${field.label}必须是整数`
    if (field.min !== undefined && number < field.min) return `${field.label}不能小于 ${field.min}`
    if (field.max !== undefined && number > field.max) return `${field.label}不能大于 ${field.max}`
    return undefined
  }
  return undefined
}

function validateList(field: PluginField, value: PluginFormValue, options: PluginFieldRuleOptions, prefix: string) {
  const items = Array.isArray(value) ? value : []
  const minItems = field.min_items ?? 0
  const maxItems = field.max_items ?? 32
  if (items.length < minItems) return `${field.label}至少需要 ${minItems} 项`
  if (items.length > maxItems) return `${field.label}最多允许 ${maxItems} 项`
  if (field.required && items.length === 0) return `请至少添加一项${field.label}`
  const seen = new Set<string>()
  const subFields = field.item_fields || []
  for (const [index, item] of items.entries()) {
    const itemLabel = `${field.label}第 ${index + 1} 项`
    const rawKey = item[field.item_key_field || ''] ?? ''
    const itemKey = typeof rawKey === 'string' ? rawKey.trim() : String(rawKey)
    for (const sub of subFields) {
      const secretPath = `${prefix}${field.key}.${itemKey}.${sub.key}`
      const message = validateScalar(sub, item[sub.key], options, secretPath)
      if (message) return `${itemLabel}：${message}`
    }
    if (itemKey === '') return `${itemLabel}：请填写标识`
    if (seen.has(itemKey)) return `${itemLabel}：标识 ${itemKey} 不能重复`
    seen.add(itemKey)
  }
  return undefined
}

export function validateFieldValue(field: PluginField, value: PluginFormValue, options: PluginFieldRuleOptions = {}, prefix = ''): string | undefined {
  if (field.type === 'list') return validateList(field, value, options, prefix)
  return validateScalar(field, value as PluginScalarValue, options, `${prefix}${field.key}`)
}

function buildListItemPayload(field: PluginField, item: PluginListItem) {
  const payload: Record<string, unknown> = {}
  for (const sub of field.item_fields || []) {
    const value = item[sub.key]
    if (sub.secret) {
      if (typeof value === 'string' && value.trim() !== '')
        payload[sub.key] = value
      continue
    }
    if (value === undefined || value === null) continue
    payload[sub.key] = value
  }
  return payload
}

export function buildPluginFieldPayload(fields: PluginField[], values: Record<string, PluginFormValue>) {
  const payload: Record<string, unknown> = {}
  for (const field of fields) {
    if (field.secret) continue
    const value = values[field.key]
    if (value === undefined) continue
    if (field.type === 'list') {
      const items = Array.isArray(value) ? value : []
      payload[field.key] = items.map(item => buildListItemPayload(field, item))
      continue
    }
    payload[field.key] = value
  }
  return payload
}

export function listSecretPaths(fields: PluginField[], values: Record<string, PluginFormValue>): string[] {
  const paths: string[] = []
  for (const field of fields) {
    if (field.secret) {
      paths.push(field.key)
      continue
    }
    if (field.type !== 'list') continue
    const items = Array.isArray(values[field.key]) ? values[field.key] as PluginListItem[] : []
    for (const item of items) {
      const rawKey = item[field.item_key_field || ''] ?? ''
      const itemKey = typeof rawKey === 'string' ? rawKey.trim() : ''
      if (!itemKey) continue
      for (const sub of field.item_fields || []) {
        if (sub.secret) paths.push(`${field.key}.${itemKey}.${sub.key}`)
      }
    }
  }
  return paths
}

export function isValidHTTPURL(value: string) {
  try {
    const parsed = new URL(value)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:'
  } catch {
    return false
  }
}

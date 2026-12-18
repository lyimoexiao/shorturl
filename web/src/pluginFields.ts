import type { FormItemRule } from 'element-plus'
import type { PluginField } from './api'

export type PluginFormValue = string | number | boolean | undefined

export function initialFieldValue(field: PluginField, current?: unknown): PluginFormValue {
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

export function buildPluginFieldModel(fields: PluginField[], current?: Record<string, unknown>) {
  const model: Record<string, PluginFormValue> = {}
  for (const field of fields)
    model[field.key] = initialFieldValue(field, current?.[field.key])
  return model
}

export function buildPluginFieldRules(field: PluginField, options: { secretConfigured?: boolean } = {}): FormItemRule[] {
  const rules: FormItemRule[] = []
  const trigger = field.type === 'boolean' || field.type === 'select' ? 'change' : 'blur'
  const skipRequired = field.secret && options.secretConfigured
  if (field.required && field.type !== 'boolean' && !skipRequired) {
    rules.push({
      required: true,
      whitespace: field.type === 'string' || field.type === 'select',
      message: `请填写${field.label}`,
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

export function buildPluginFieldPayload(fields: PluginField[], values: Record<string, PluginFormValue>) {
  const payload: Record<string, unknown> = {}
  for (const field of fields) {
    if (field.secret) continue
    const value = values[field.key]
    if (value === undefined) continue
    if (field.type === 'select' && value === '' && !field.required) continue
    payload[field.key] = value
  }
  return payload
}

export function isValidHTTPURL(value: string) {
  try {
    const parsed = new URL(value)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:'
  } catch {
    return false
  }
}

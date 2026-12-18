export interface PasskeyCredentialDescriptorJSON {
  id: string
  type: PublicKeyCredentialType
  transports?: AuthenticatorTransport[]
}

export interface PasskeyCreationOptionsJSON {
  publicKey: {
    rp: { id?: string, name: string }
    user: { id: string, name: string, displayName: string }
    challenge: string
    pubKeyCredParams: PublicKeyCredentialParameters[]
    timeout?: number
    excludeCredentials?: PasskeyCredentialDescriptorJSON[]
    authenticatorSelection?: AuthenticatorSelectionCriteria
    attestation?: AttestationConveyancePreference
  }
}

export interface PasskeyAssertionOptionsJSON {
  publicKey: {
    challenge: string
    rpId?: string
    timeout?: number
    allowCredentials?: PasskeyCredentialDescriptorJSON[]
    userVerification?: UserVerificationRequirement
  }
}

export interface PasskeyOptionsResponse<T> {
  challenge_id: string
  options: T
}

export interface PasskeyCredentialJSON {
  id: string
  rawId: string
  type: PublicKeyCredentialType
  authenticatorAttachment?: AuthenticatorAttachment
  clientExtensionResults: AuthenticationExtensionsClientOutputs
  response: Record<string, unknown>
}

function decodeBase64Url(value: string): ArrayBuffer {
  const normalized = value.replace(/-/g, '+').replace(/_/g, '/')
  const padded = normalized.padEnd(Math.ceil(normalized.length / 4) * 4, '=')
  const binary = atob(padded)
  const bytes = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index += 1)
    bytes[index] = binary.charCodeAt(index)
  return bytes.buffer as ArrayBuffer
}

function encodeBase64Url(buffer: ArrayBuffer): string {
  const bytes = new Uint8Array(buffer)
  let binary = ''
  for (let index = 0; index < bytes.length; index += 1)
    binary += String.fromCharCode(bytes[index])
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

function credentialBase(credential: PublicKeyCredential): Omit<PasskeyCredentialJSON, 'response' | 'type'> & { type: PublicKeyCredentialType } {
  return {
    id: credential.id,
    rawId: encodeBase64Url(credential.rawId),
    type: credential.type as PublicKeyCredentialType,
    ...(credential.authenticatorAttachment ? { authenticatorAttachment: credential.authenticatorAttachment } : {}),
    clientExtensionResults: credential.getClientExtensionResults()
  }
}

export function isPasskeySupported(): boolean {
  return typeof window !== 'undefined'
    && typeof window.PublicKeyCredential !== 'undefined'
    && typeof navigator.credentials?.create === 'function'
    && typeof navigator.credentials?.get === 'function'
}

export async function createPasskeyCredential(options: PasskeyCreationOptionsJSON): Promise<PasskeyCredentialJSON> {
  if (!isPasskeySupported())
    throw new Error('当前浏览器或设备不支持 Passkey')
  const publicKey = options.publicKey
  const creationOptions: PublicKeyCredentialCreationOptions = {
    challenge: decodeBase64Url(publicKey.challenge),
    rp: publicKey.rp,
    user: {
      ...publicKey.user,
      id: decodeBase64Url(publicKey.user.id)
    },
    pubKeyCredParams: publicKey.pubKeyCredParams,
    timeout: publicKey.timeout,
    excludeCredentials: publicKey.excludeCredentials?.map(item => ({
      ...item,
      id: decodeBase64Url(item.id)
    })),
    authenticatorSelection: publicKey.authenticatorSelection,
    attestation: publicKey.attestation
  }
  const credential = await navigator.credentials.create({ publicKey: creationOptions })
  if (!(credential instanceof PublicKeyCredential))
    throw new Error('未能创建 Passkey')
  const response = credential.response
  if (!('attestationObject' in response))
    throw new Error('未能读取 Passkey 注册响应')
  const attestationResponse = response as AuthenticatorAttestationResponse
  return {
    ...credentialBase(credential),
    response: {
      clientDataJSON: encodeBase64Url(attestationResponse.clientDataJSON),
      attestationObject: encodeBase64Url(attestationResponse.attestationObject),
      transports: attestationResponse.getTransports?.() ?? []
    }
  }
}

export async function getPasskeyAssertion(options: PasskeyAssertionOptionsJSON): Promise<PasskeyCredentialJSON> {
  if (!isPasskeySupported())
    throw new Error('当前浏览器或设备不支持 Passkey')
  const publicKey = options.publicKey
  const requestOptions: PublicKeyCredentialRequestOptions = {
    challenge: decodeBase64Url(publicKey.challenge),
    rpId: publicKey.rpId,
    timeout: publicKey.timeout,
    allowCredentials: publicKey.allowCredentials?.map(item => ({
      ...item,
      id: decodeBase64Url(item.id)
    })),
    userVerification: publicKey.userVerification
  }
  const credential = await navigator.credentials.get({ publicKey: requestOptions })
  if (!(credential instanceof PublicKeyCredential))
    throw new Error('未能获取 Passkey')
  const response = credential.response
  if (!('signature' in response))
    throw new Error('未能读取 Passkey 登录响应')
  const assertionResponse = response as AuthenticatorAssertionResponse
  return {
    ...credentialBase(credential),
    response: {
      clientDataJSON: encodeBase64Url(assertionResponse.clientDataJSON),
      authenticatorData: encodeBase64Url(assertionResponse.authenticatorData),
      signature: encodeBase64Url(assertionResponse.signature),
      ...(assertionResponse.userHandle ? { userHandle: encodeBase64Url(assertionResponse.userHandle) } : {})
    }
  }
}

const passkeyServerMessages: Record<string, string> = {
  'current origin does not match the configured server URL': '当前访问域名与系统设置的外部访问地址不一致',
  'current origin does not match the request host': '当前访问地址不支持 Passkey',
  'invalid or expired passkey challenge': 'Passkey 验证已过期，请重试',
  'passkey login failed': 'Passkey 登录失败，请重试',
  'passkey verification failed': 'Passkey 验证失败，请重试',
  'passkeys are not available for this origin': '当前访问地址不支持 Passkey',
  'passkeys require HTTPS except on localhost': 'Passkey 需要 HTTPS 访问（localhost 除外）',
  'passkeys require a domain name and do not support IP addresses': 'Passkey 不支持 IP 地址，请使用域名访问',
  'this passkey is already registered': '该 Passkey 已注册'
}

export function resolvePasskeyError(error: unknown, fallback: string): string {
  if (error instanceof DOMException) {
    switch (error.name) {
      case 'NotAllowedError':
      case 'AbortError':
        return '操作已取消或超时'
      case 'InvalidStateError':
        return '该设备已注册过此 Passkey'
      case 'SecurityError':
        return '当前访问地址不支持 Passkey，请使用 HTTPS 或 localhost'
      case 'NotSupportedError':
        return '当前浏览器或设备不支持 Passkey'
      default:
        break
    }
  }
  if (error && typeof error === 'object' && 'response' in error) {
    const response = (error as { response?: { data?: { error?: unknown } } }).response
    const message = response?.data?.error
    if (typeof message === 'string')
      return passkeyServerMessages[message] ?? message
  }
  if (error instanceof Error && error.message)
    return passkeyServerMessages[error.message] ?? error.message
  return fallback
}

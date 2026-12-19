import { describe, expect, it, vi } from 'vitest'

import {
  ApiClient,
  ApiError,
  MAX_CUSTOM_PETS,
  MAX_PETS_TOTAL,
  UnauthorizedError,
  parseAgentEvent,
  parseCharacterSection,
  type AnalyzeInput,
  type CanvasDetail,
  type CanvasGraph,
  type CanvasSummary,
  type Channel,
  type ApiKeyRecord,
  type AssistantReceiptInput,
  type AssistantStreamInput,
  type CreateAssistantSessionInput,
  type CreatedApiKey,
  type GeneratePromptInput,
  type HealthReport,
  type PromptTemplate,
  type PromptTemplateInput,
  type PromptTemplateOption,
  type PetConfigInfo,
  type PetEntry,
  type PetEntryInput,
  type PetsDocument,
  type QuotaEntry,
  type SaveGraphResult,
  type SessionInfo,
  type StorageSettings,
  type StorageSettingsInput,
} from './index'

const healthy: HealthReport = {
  service: 'gateway',
  status: 'ok',
  checks: {
    mysql: { status: 'up' },
    redis: { status: 'up' },
  },
}

const session: SessionInfo = {
  token: 'jwt-token-value',
  expires_at: '2026-09-09T12:00:00Z',
  username: 'admin',
}

function stubFetch(status: number, body: unknown) {
  return vi.fn().mockResolvedValue({ status, json: () => Promise.resolve(body) })
}

function clientWith(fetchImpl: ReturnType<typeof stubFetch>): ApiClient {
  return new ApiClient({ fetch: fetchImpl as unknown as typeof fetch })
}

/** 用 ReadableStream 顶替 Response.body(31 号票流式测试同款,顶层版供
 * 91 号票助手流测试使用;切块下发验证跨 chunk 粘包缓冲)。 */
function sseFetch(raw: string, chunks = 2) {
  const encoder = new TextEncoder()
  const size = Math.ceil(raw.length / chunks)
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      for (let i = 0; i < raw.length; i += size) {
        controller.enqueue(encoder.encode(raw.slice(i, i + size)))
      }
      controller.close()
    },
  })
  return vi.fn().mockResolvedValue({ status: 200, body: stream })
}

function clientWithBase(fetchImpl: ReturnType<typeof stubFetch>): ApiClient {
  return new ApiClient({ base: '/api', fetch: fetchImpl as unknown as typeof fetch })
}

describe('ApiClient.health', () => {
  it('requests /healthz under the base path and returns the parsed report', async () => {
    const fetchImpl = stubFetch(200, healthy)
    const client = new ApiClient({ base: '/api', fetch: fetchImpl as unknown as typeof fetch })

    await expect(client.health()).resolves.toEqual(healthy)
    expect(fetchImpl).toHaveBeenCalledWith('/api/healthz', expect.anything())
  })

  it('strips trailing slashes from the base path', async () => {
    const fetchImpl = stubFetch(200, healthy)
    const client = new ApiClient({ base: '/api/', fetch: fetchImpl as unknown as typeof fetch })

    await client.health()
    expect(fetchImpl).toHaveBeenCalledWith('/api/healthz', expect.anything())
  })

  it('resolves with the degraded report when the backend answers 503', async () => {
    const degraded: HealthReport = {
      service: 'canvas',
      status: 'degraded',
      checks: { mysql: { status: 'down', error: 'connection refused' }, redis: { status: 'up' } },
    }
    const client = clientWith(stubFetch(503, degraded))

    await expect(client.health()).resolves.toEqual(degraded)
  })

  it('rejects on unexpected HTTP statuses', async () => {
    const client = clientWith(stubFetch(404, { message: 'not found' }))

    await expect(client.health()).rejects.toThrow('HTTP 404')
  })

  it('calls the injected fetch in a way that satisfies native binding requirements', async () => {
    // 浏览器的原生 window.fetch 脱离 window 作为 this 调用时会抛 Illegal invocation。
    const nativeLikeFetch = vi.fn(function (this: unknown) {
      if (this === undefined) {
        throw new TypeError("Failed to execute 'fetch' on 'Window': Illegal invocation")
      }
      return Promise.resolve({ status: 200, json: () => Promise.resolve(healthy) })
    })
    const client = new ApiClient({ fetch: nativeLikeFetch as unknown as typeof fetch })

    await expect(client.health()).resolves.toEqual(healthy)
  })
})

describe('ApiClient auth', () => {
  it('authStatus requests /auth/status and reports initialization state', async () => {
    const fetchImpl = stubFetch(200, { initialized: false })
    const client = new ApiClient({ base: '/api', fetch: fetchImpl as unknown as typeof fetch })

    await expect(client.authStatus()).resolves.toEqual({ initialized: false })
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/auth/status')
    expect((init as RequestInit).method).toBe('GET')
  })

  it('login posts JSON credentials to /auth/login and returns the session', async () => {
    const fetchImpl = stubFetch(200, session)
    const client = new ApiClient({ base: '/api', fetch: fetchImpl as unknown as typeof fetch })

    await expect(client.login('admin', 's3cret-password')).resolves.toEqual(session)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/auth/login')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify({ username: 'admin', password: 's3cret-password' }))
  })

  it('initAdmin posts JSON credentials to /auth/init and returns the session', async () => {
    const fetchImpl = stubFetch(201, session)
    const client = new ApiClient({ base: '/api', fetch: fetchImpl as unknown as typeof fetch })

    await expect(client.initAdmin('admin', 's3cret-password')).resolves.toEqual(session)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/auth/init')
    expect((init as RequestInit).method).toBe('POST')
  })

  it('me attaches the bearer token from getToken', async () => {
    const fetchImpl = stubFetch(200, { username: 'admin', expires_at: session.expires_at })
    const client = new ApiClient({
      base: '/api',
      fetch: fetchImpl as unknown as typeof fetch,
      getToken: () => session.token,
    })

    await client.me()
    const [, init] = fetchImpl.mock.calls[0]
    expect((init as RequestInit).headers).toBeInstanceOf(Headers)
    expect(((init as RequestInit).headers as Headers).get('Authorization')).toBe(`Bearer ${session.token}`)
  })

  it('sends no Authorization header when getToken returns null', async () => {
    const fetchImpl = stubFetch(200, { username: 'admin', expires_at: session.expires_at })
    const client = new ApiClient({
      base: '/api',
      fetch: fetchImpl as unknown as typeof fetch,
      getToken: () => null,
    })

    await client.me()
    const [, init] = fetchImpl.mock.calls[0]
    expect(Array.from(((init as RequestInit).headers as Headers).keys())).not.toContain('authorization')
  })

  it('rejects 401 with UnauthorizedError carrying the backend code and message', async () => {
    const fetchImpl = stubFetch(401, { error: { code: 'invalid_credentials', message: '用户名或密码错误' } })
    const client = new ApiClient({ base: '/api', fetch: fetchImpl as unknown as typeof fetch })

    const err = await client.login('admin', 'wrong-password').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(UnauthorizedError)
    expect((err as UnauthorizedError).code).toBe('invalid_credentials')
    expect((err as UnauthorizedError).message).toBe('用户名或密码错误')
  })

  it('rejects other error statuses with ApiError carrying the status', async () => {
    const fetchImpl = stubFetch(409, { error: { code: 'already_initialized', message: '管理员账号已存在,请直接登录' } })
    const client = new ApiClient({ base: '/api', fetch: fetchImpl as unknown as typeof fetch })

    const err = await client.initAdmin('admin', 's3cret-password').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).not.toBeInstanceOf(UnauthorizedError)
    expect((err as ApiError).status).toBe(409)
    expect((err as ApiError).code).toBe('already_initialized')
  })

  it('maps non-JSON error bodies (proxies, empty pages) to a generic ApiError', async () => {
    const fetchImpl = vi.fn().mockResolvedValue({
      status: 502,
      json: () => Promise.reject(new SyntaxError('Unexpected token < in JSON')),
    })
    const client = new ApiClient({ base: '/api', fetch: fetchImpl as unknown as typeof fetch })

    const err = await client.login('admin', 's3cret-password').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(502)
    expect((err as ApiError).code).toBe('error')
    expect((err as ApiError).message).toBe('请求失败 (HTTP 502)')
  })

  it('resolves 204 responses to undefined without parsing a body', async () => {
    const fetchImpl = vi.fn().mockResolvedValue({ status: 204, json: () => Promise.resolve(null) })
    const client = clientWithBase(fetchImpl as never)

    await expect(client.deleteChannel(7)).resolves.toBeUndefined()
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/channels/7')
    expect((init as RequestInit).method).toBe('DELETE')
  })
})

describe('ApiClient channels', () => {
  const channel: Channel = {
    id: 1,
    name: 'openai-main',
    type: 'openai',
    base_url: 'https://api.openai.com/v1',
    has_key: true,
    key_hint: '…9876',
    model_map: { 'gpt-4o': 'gpt-4o-2024-11-20' },
    capabilities: ['chat'],
    priority: 10,
    weight: 1,
    enabled: true,
    created_at: '2026-09-02T12:00:00Z',
    updated_at: '2026-09-02T12:00:00Z',
  }

  it('listChannels unwraps the channels envelope and attaches the token', async () => {
    const fetchImpl = stubFetch(200, { channels: [channel] })
    const client = new ApiClient({
      base: '/api',
      fetch: fetchImpl as unknown as typeof fetch,
      getToken: () => session.token,
    })

    await expect(client.listChannels()).resolves.toEqual([channel])
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/channels')
    expect(((init as RequestInit).headers as Headers).get('Authorization')).toBe(
      `Bearer ${session.token}`,
    )
  })

  it('createChannel posts the full config including the vendor secret', async () => {
    const fetchImpl = stubFetch(201, channel)
    const client = clientWithBase(fetchImpl)

    const input = {
      name: 'openai-main',
      type: 'openai',
      base_url: 'https://api.openai.com/v1',
      api_key: 'sk-vendor-secret',
      model_map: { 'gpt-4o': 'gpt-4o' },
      priority: 10,
      weight: 1,
      enabled: true,
    }
    await expect(client.createChannel(input)).resolves.toEqual(channel)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/channels')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))
  })

  it('updateChannel PUTs to the id path (blank api_key keeps stored secret)', async () => {
    const fetchImpl = stubFetch(200, channel)
    const client = clientWithBase(fetchImpl)

    await client.updateChannel(3, { ...channel, api_key: '', id: undefined } as never)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/channels/3')
    expect((init as RequestInit).method).toBe('PUT')
  })

  it('testChannel POSTs and returns the probe verdict (200 even on failure)', async () => {
    const verdict = { ok: false, latency_ms: 87, error: '上游返回 HTTP 401' }
    const fetchImpl = stubFetch(200, verdict)
    const client = clientWithBase(fetchImpl)

    await expect(client.testChannel(3)).resolves.toEqual(verdict)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/channels/3/test')
    expect((init as RequestInit).method).toBe('POST')
  })
})

describe('ApiClient keys', () => {
  const key: ApiKeyRecord = {
    id: 5,
    name: 'canvas-service',
    prefix: 'sk-abcd1234',
    quota_usd: 12.5,
    status: 'active',
    agent_enabled: false,
    expires_at: null,
    revoked_at: null,
    created_at: '2026-09-02T12:00:00Z',
    updated_at: '2026-09-02T12:00:00Z',
  }

  it('createKey returns the full sk- value exactly once', async () => {
    const created: CreatedApiKey = { ...key, key: 'sk-full-value-only-once' }
    const fetchImpl = stubFetch(201, created)
    const client = clientWithBase(fetchImpl)

    await expect(
      client.createKey({ name: 'canvas-service', initial_quota_usd: 10 }),
    ).resolves.toEqual(created)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/keys')
    expect((init as RequestInit).body).toBe(
      JSON.stringify({ name: 'canvas-service', initial_quota_usd: 10 }),
    )
  })

  it('createKey forwards the agent_enabled opt-in flag (98 号票)', async () => {
    const created: CreatedApiKey = { ...key, agent_enabled: true, key: 'sk-agent-capable' }
    const fetchImpl = stubFetch(201, created)
    const client = clientWithBase(fetchImpl)

    await expect(
      client.createKey({ name: 'canvas-service', agent_enabled: true }),
    ).resolves.toEqual(created)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/keys')
    expect((init as RequestInit).body).toBe(
      JSON.stringify({ name: 'canvas-service', agent_enabled: true }),
    )
  })

  it('listKeys unwraps the keys envelope (prefix only, never the full value)', async () => {
    const fetchImpl = stubFetch(200, { keys: [key] })
    const client = clientWithBase(fetchImpl)

    await expect(client.listKeys()).resolves.toEqual([key])
    expect(fetchImpl.mock.calls[0][0]).toBe('/api/admin/keys')
  })

  it('revokeKey POSTs to the revoke path', async () => {
    const revoked = { ...key, status: 'revoked' as const }
    const fetchImpl = stubFetch(200, revoked)
    const client = clientWithBase(fetchImpl)

    await expect(client.revokeKey(5)).resolves.toEqual(revoked)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/keys/5/revoke')
    expect((init as RequestInit).method).toBe('POST')
  })

  it('topUpKey posts amount_usd and returns the refreshed balance', async () => {
    const topped = { ...key, quota_usd: 15 }
    const fetchImpl = stubFetch(200, topped)
    const client = clientWithBase(fetchImpl)

    await expect(client.topUpKey(5, 2.5)).resolves.toEqual(topped)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/keys/5/topup')
    expect((init as RequestInit).body).toBe(JSON.stringify({ amount_usd: 2.5 }))
  })

  it('updateApiKeyAgent PUTs the enabled flag and returns the refreshed key (98 号票)', async () => {
    const flipped = { ...key, agent_enabled: true }
    const fetchImpl = stubFetch(200, flipped)
    const client = clientWithBase(fetchImpl)

    await expect(client.updateApiKeyAgent(5, true)).resolves.toEqual(flipped)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/keys/5/agent')
    expect((init as RequestInit).method).toBe('PUT')
    expect((init as RequestInit).body).toBe(JSON.stringify({ enabled: true }))
  })

  it('keyQuotaLog unwraps the ledger entries, newest first', async () => {
    const entries: QuotaEntry[] = [
      { id: 2, delta_usd: 2.5, balance_usd: 12.5, reason: 'manual_topup', created_at: '2026-09-02T13:00:00Z' },
      { id: 1, delta_usd: 10, balance_usd: 10, reason: 'initial', created_at: '2026-09-02T12:00:00Z' },
    ]
    const fetchImpl = stubFetch(200, { entries })
    const client = clientWithBase(fetchImpl)

    await expect(client.keyQuotaLog(5)).resolves.toEqual(entries)
    expect(fetchImpl.mock.calls[0][0]).toBe('/api/admin/keys/5/quota-log')
  })
})

describe('ApiClient canvases', () => {
  const summary: CanvasSummary = {
    id: 2,
    name: '第一张画布',
    version: 4,
    ip_id: 3,
    ip_name: '默认 IP',
    type: 'animation',
    created_at: '2026-09-03T08:00:00Z',
    updated_at: '2026-09-03T09:30:00Z',
  }
  const graph: CanvasGraph = { nodes: [{ id: 'n1', type: 'prompt' }], edges: [] }

  it('listCanvases unwraps the canvases envelope and attaches the token', async () => {
    const fetchImpl = stubFetch(200, { canvases: [summary] })
    const client = new ApiClient({
      base: '/api',
      fetch: fetchImpl as unknown as typeof fetch,
      getToken: () => session.token,
    })

    await expect(client.listCanvases()).resolves.toEqual([summary])
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases')
    expect(((init as RequestInit).headers as Headers).get('Authorization')).toBe(
      `Bearer ${session.token}`,
    )
  })

  it('createCanvas POSTs the name + ip_id and returns the created detail', async () => {
    const detail: CanvasDetail = { ...summary, graph: { nodes: [], edges: [] } }
    const fetchImpl = stubFetch(201, detail)
    const client = clientWithBase(fetchImpl)

    await expect(client.createCanvas({ name: '第一张画布', ip_id: 3 })).resolves.toEqual(detail)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify({ name: '第一张画布', ip_id: 3 }))
  })

  it('getCanvas GETs the id path and returns detail with graph', async () => {
    const detail: CanvasDetail = { ...summary, graph }
    const fetchImpl = stubFetch(200, detail)
    const client = clientWithBase(fetchImpl)

    await expect(client.getCanvas(2)).resolves.toEqual(detail)
    expect(fetchImpl.mock.calls[0][0]).toBe('/api/canvases/2')
  })

  it('renameCanvas PATCHes {name} to the id path', async () => {
    const fetchImpl = stubFetch(200, summary)
    const client = clientWithBase(fetchImpl)

    await expect(client.renameCanvas(2, '新名字')).resolves.toEqual(summary)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/2')
    expect((init as RequestInit).method).toBe('PATCH')
    expect((init as RequestInit).body).toBe(JSON.stringify({ name: '新名字' }))
  })

  it('deleteCanvas DELETEs to the id path (204 → undefined)', async () => {
    const fetchImpl = vi.fn().mockResolvedValue({ status: 204, json: () => Promise.resolve(null) })
    const client = clientWithBase(fetchImpl as never)

    await expect(client.deleteCanvas(2)).resolves.toBeUndefined()
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/2')
    expect((init as RequestInit).method).toBe('DELETE')
  })

  it('saveCanvasGraph PUTs {graph, version} and returns the next version', async () => {
    const result: SaveGraphResult = { version: 5, updated_at: '2026-09-03T09:31:00Z' }
    const fetchImpl = stubFetch(200, result)
    const client = clientWithBase(fetchImpl)

    await expect(client.saveCanvasGraph(2, graph, 4)).resolves.toEqual(result)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/2/graph')
    expect((init as RequestInit).method).toBe('PUT')
    expect((init as RequestInit).body).toBe(JSON.stringify({ graph, version: 4 }))
  })

  it('saveCanvasGraph surfaces 409 as ApiError with code version_conflict', async () => {
    const fetchImpl = stubFetch(409, { error: { code: 'version_conflict', message: '画布已在其他窗口被修改' } })
    const client = clientWithBase(fetchImpl)

    const err = await client.saveCanvasGraph(2, graph, 4).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(409)
    expect((err as ApiError).code).toBe('version_conflict')
  })
})

describe('ApiClient prompt templates (admin)', () => {
  const template: PromptTemplate = {
    id: 3,
    name: '文生图-中文',
    description: '按主题写英文生图提示词',
    template: '请为主题「{topic}」写一段英文文生图提示词,只输出提示词本身。',
    target: 'image',
    enabled: true,
    created_at: '2026-09-03T08:00:00Z',
    updated_at: '2026-09-03T08:00:00Z',
  }

  it('listPromptTemplates unwraps the templates envelope', async () => {
    const fetchImpl = stubFetch(200, { templates: [template] })
    const client = clientWithBase(fetchImpl)

    await expect(client.listPromptTemplates()).resolves.toEqual([template])
    expect(fetchImpl.mock.calls[0][0]).toBe('/api/admin/prompt-templates')
  })

  it('createPromptTemplate posts the input and returns the created row', async () => {
    const fetchImpl = stubFetch(201, template)
    const client = clientWithBase(fetchImpl)

    const input: PromptTemplateInput = { name: template.name, template: template.template }
    await expect(client.createPromptTemplate(input)).resolves.toEqual(template)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/prompt-templates')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))
  })

  it('updatePromptTemplate PUTs to the id path', async () => {
    const fetchImpl = stubFetch(200, { ...template, enabled: false })
    const client = clientWithBase(fetchImpl)

    await client.updatePromptTemplate(3, { name: template.name, template: template.template, enabled: false })
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/prompt-templates/3')
    expect((init as RequestInit).method).toBe('PUT')
  })

  it('deletePromptTemplate DELETEs to the id path (204 → undefined)', async () => {
    const fetchImpl = vi.fn().mockResolvedValue({ status: 204, json: () => Promise.resolve(null) })
    const client = clientWithBase(fetchImpl as never)

    await expect(client.deletePromptTemplate(3)).resolves.toBeUndefined()
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/prompt-templates/3')
    expect((init as RequestInit).method).toBe('DELETE')
  })
})

describe('ApiClient prompt generation (canvas)', () => {
  it('listPromptTemplateCatalog unwraps the catalog envelope', async () => {
    const options: PromptTemplateOption[] = [
      { id: 3, name: '文生图-中文', description: '按主题写英文生图提示词', target: 'image' },
    ]
    const fetchImpl = stubFetch(200, { templates: options })
    const client = clientWithBase(fetchImpl)

    await expect(client.listPromptTemplateCatalog()).resolves.toEqual(options)
    expect(fetchImpl.mock.calls[0][0]).toBe('/api/prompt-templates')
  })

  it('listPromptModels unwraps the models envelope and defaults prices (38 号票)', async () => {
    const fetchImpl = stubFetch(200, { models: ['chat-a', 'chat-b'] })
    const client = clientWithBase(fetchImpl)

    await expect(client.listPromptModels()).resolves.toEqual({
      models: ['chat-a', 'chat-b'],
      prices: {},
    })
    expect(fetchImpl.mock.calls[0][0]).toBe('/api/prompt-models')
  })

  it('listPromptModels carries the price summaries through', async () => {
    const fetchImpl = stubFetch(200, {
      models: ['chat-a'],
      prices: { 'chat-a': { unit: 'token', input_cny_per_mtokens: 2, output_cny_per_mtokens: 8 } },
    })
    const client = clientWithBase(fetchImpl)

    await expect(client.listPromptModels()).resolves.toEqual({
      models: ['chat-a'],
      prices: { 'chat-a': { unit: 'token', input_cny_per_mtokens: 2, output_cny_per_mtokens: 8 } },
    })
  })

  it('generatePrompt POSTs to the canvas path and returns the text', async () => {
    const fetchImpl = stubFetch(200, { text: 'a neon city at dusk' })
    const client = clientWithBase(fetchImpl)

    const input: GeneratePromptInput = {
      node_id: 'agent-1-1',
      template_id: 3,
      topic: '把色调改暖',
      model: 'chat-m',
      history: [
        { role: 'user', content: '赛博朋克城市' },
        { role: 'assistant', content: 'a neon cyberpunk city' },
      ],
    }
    await expect(client.generatePrompt(7, input)).resolves.toEqual({ text: 'a neon city at dusk' })
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/generate-prompt')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))
  })

  it('generatePrompt surfaces upstream errors as ApiError with the code', async () => {
    const fetchImpl = stubFetch(502, { error: { code: 'upstream_error', message: 'gateway 402: 余额不足' } })
    const client = clientWithBase(fetchImpl)

    const err = await client
      .generatePrompt(7, { template_id: 3, topic: '任意', model: 'chat-m' })
      .catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(502)
    expect((err as ApiError).code).toBe('upstream_error')
  })

  // ---- generatePromptStream(31 号票:SSE 流式)----

  /** 用 ReadableStream 顶替 Response.body,并按给定切块下发字节 —— 切点
   * 落在事件中间,验证跨 chunk 的粘包缓冲。 */
  function sseFetch(raw: string, chunks = 2) {
    const encoder = new TextEncoder()
    const size = Math.ceil(raw.length / chunks)
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        for (let i = 0; i < raw.length; i += size) {
          controller.enqueue(encoder.encode(raw.slice(i, i + size)))
        }
        controller.close()
      },
    })
    return vi.fn().mockResolvedValue({ status: 200, body: stream })
  }

  it('generatePromptStream relays deltas and resolves the accumulated text', async () => {
    const raw =
      'data: {"delta":"a neon "}\n\n' +
      'data: {"delta":"cyberpunk city"}\n\n' +
      'data: [DONE]\n\n'
    const fetchImpl = sseFetch(raw)
    const client = clientWithBase(fetchImpl)

    const deltas: string[] = []
    await expect(
      client.generatePromptStream(7, { topic: '任意', model: 'chat-m' }, (d) => deltas.push(d)),
    ).resolves.toEqual({ text: 'a neon cyberpunk city' })
    expect(deltas).toEqual(['a neon ', 'cyberpunk city'])
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/generate-prompt/stream')
    expect((init as RequestInit).method).toBe('POST')
  })

  it('generatePromptStream carries the character section frame through (52 号票历史固化)', async () => {
    const raw =
      'data: {"character_section":"【角色设定】\\n名字:林小满"}\n\n' +
      'data: {"delta":"a neon "}\n\n' +
      'data: [DONE]\n\n'
    const client = clientWithBase(sseFetch(raw))

    const deltas: string[] = []
    await expect(
      client.generatePromptStream(7, { topic: '任意', model: 'chat-m' }, (d) => deltas.push(d)),
    ).resolves.toEqual({ text: 'a neon ', character_section: '【角色设定】\n名字:林小满' })
    expect(deltas).toEqual(['a neon '])
  })

  it('generatePromptStream throws on a mid-stream error frame', async () => {
    const raw = 'data: {"delta":"部分"}\n\n' + 'data: {"error":{"code":"upstream_error","message":"上游断了"}}\n\n'
    const client = clientWithBase(sseFetch(raw))

    const deltas: string[] = []
    const err = await client
      .generatePromptStream(7, { topic: '任意', model: 'chat-m' }, (d) => deltas.push(d))
      .catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(502)
    expect((err as ApiError).message).toBe('上游断了')
    expect(deltas).toEqual(['部分'])
  })

  it('generatePromptStream throws when the stream ends without a done marker', async () => {
    const client = clientWithBase(sseFetch('data: {"delta":"半句"}\n\n'))
    const err = await client
      .generatePromptStream(7, { topic: '任意', model: 'chat-m' }, () => {})
      .catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).code).toBe('upstream_error')
  })

  it('generatePromptStream surfaces pre-stream validation errors as ApiError', async () => {
    const fetchImpl = stubFetch(400, { error: { code: 'model_not_priced', message: '未配置 token 计价' } })
    const client = clientWithBase(fetchImpl)

    const err = await client
      .generatePromptStream(7, { topic: '任意', model: 'img-m' }, () => {})
      .catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(400)
    expect((err as ApiError).code).toBe('model_not_priced')
  })

  // ---- agentStream(63 号票:Agent 工具循环 SSE)----

  it('parseAgentEvent decodes the five event shapes and skips the rest', () => {
    expect(parseAgentEvent('[DONE]')).toBeNull()
    expect(parseAgentEvent('not json')).toBeNull()
    expect(parseAgentEvent('{"type":"unknown_shape"}')).toBeNull()
    expect(parseAgentEvent('{"delta":"legacy"}')).toBeNull()

    expect(parseAgentEvent('{"type":"delta","text":"你好"}')).toEqual({ type: 'delta', text: '你好' })
    expect(parseAgentEvent('{"type":"delta"}')).toBeNull()

    expect(parseAgentEvent('{"type":"tool_call","id":"c1","name":"create_character","args":{"name":"张三"}}')).toEqual({
      type: 'tool_call',
      id: 'c1',
      name: 'create_character',
      args: { name: '张三' },
    })
    expect(parseAgentEvent('{"type":"tool_call","id":"c1","name":"create_character"}')).toEqual({
      type: 'tool_call',
      id: 'c1',
      name: 'create_character',
    })
    expect(parseAgentEvent('{"type":"tool_call","name":"缺 id"}')).toBeNull()

    expect(
      parseAgentEvent('{"type":"tool_result","id":"c1","name":"create_character","summary":"已创建","payload":{"draft":1}}'),
    ).toEqual({ type: 'tool_result', id: 'c1', name: 'create_character', summary: '已创建', payload: { draft: 1 } })
    // payload 显式 null 是合法载荷(无前端可应用物)。
    expect(parseAgentEvent('{"type":"tool_result","id":"c1","name":"t","payload":null}')).toEqual({
      type: 'tool_result',
      id: 'c1',
      name: 't',
      payload: null,
    })
    expect(parseAgentEvent('{"type":"tool_result","id":"c1","name":"t"}')).toEqual({
      type: 'tool_result',
      id: 'c1',
      name: 't',
    })

    expect(parseAgentEvent('{"type":"done","text":"完成","summary":"本轮工具调用:t(s)"}')).toEqual({
      type: 'done',
      text: '完成',
      summary: '本轮工具调用:t(s)',
    })
    expect(parseAgentEvent('{"type":"done","text":"完成"}')).toEqual({ type: 'done', text: '完成' })
    expect(parseAgentEvent('{"type":"done"}')).toBeNull()

    expect(parseAgentEvent('{"type":"error","error":{"code":"upstream_error","message":"断了"}}')).toEqual({
      type: 'error',
      error: { code: 'upstream_error', message: '断了' },
    })
    expect(parseAgentEvent('{"type":"error"}')).toEqual({ type: 'error', error: {} })
  })

  it('parseCharacterSection picks the head frame only', () => {
    expect(parseCharacterSection('{"character_section":"【角色设定】\\n名字:林小满"}')).toBe(
      '【角色设定】\n名字:林小满',
    )
    expect(parseCharacterSection('{"type":"delta","text":"你好"}')).toBeUndefined()
    expect(parseCharacterSection('garbage')).toBeUndefined()
  })

  it('agentStream relays deltas and tool events, resolves with done text and summary', async () => {
    const raw =
      'data: {"character_section":"【角色设定】\\n名字:林小满"}\n\n' +
      'data: {"type":"delta","text":"好的。"}\n\n' +
      'data: {"type":"tool_call","id":"c1","name":"create_character","args":{"name":"张三"}}\n\n' +
      'data: {"type":"tool_result","id":"c1","name":"create_character","summary":"已创建 张三","payload":{"draft":1}}\n\n' +
      'data: {"type":"delta","text":"完成了。"}\n\n' +
      'data: {"type":"done","text":"好的。\\n\\n完成了。","summary":"本轮工具调用:create_character(已创建 张三)"}\n\n' +
      'data: [DONE]\n\n'
    const fetchImpl = sseFetch(raw)
    const client = clientWithBase(fetchImpl)

    const deltas: string[] = []
    const calls: unknown[] = []
    const results: unknown[] = []
    await expect(
      client.agentStream(7, { topic: '建角色', model: 'chat-m' }, {
        onDelta: (d) => deltas.push(d),
        onToolCall: (ev) => calls.push(ev),
        onToolResult: (ev) => results.push(ev),
      }),
    ).resolves.toEqual({
      text: '好的。\n\n完成了。',
      summary: '本轮工具调用:create_character(已创建 张三)',
      character_section: '【角色设定】\n名字:林小满',
    })
    expect(deltas).toEqual(['好的。', '完成了。'])
    expect(calls).toHaveLength(1)
    expect(results).toHaveLength(1)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/agent/stream')
    expect((init as RequestInit).method).toBe('POST')
  })

  it('agentStream throws ApiError on a mid-stream error frame', async () => {
    const raw =
      'data: {"type":"delta","text":"部分"}\n\n' +
      'data: {"type":"error","error":{"code":"upstream_error","message":"余额不足"}}\n\n'
    const client = clientWithBase(sseFetch(raw))

    const deltas: string[] = []
    const err = await client
      .agentStream(7, { topic: '建角色', model: 'chat-m' }, { onDelta: (d) => deltas.push(d) })
      .catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(502)
    expect((err as ApiError).code).toBe('upstream_error')
    expect((err as ApiError).message).toBe('余额不足')
    expect(deltas).toEqual(['部分'])
  })

  it('agentStream throws when the stream ends without a done event', async () => {
    const client = clientWithBase(sseFetch('data: {"type":"delta","text":"半句"}\n\n'))
    const err = await client.agentStream(7, { topic: 'x', model: 'chat-m' }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).code).toBe('upstream_error')
  })

  it('agentStream surfaces pre-stream validation errors as ApiError', async () => {
    const fetchImpl = stubFetch(400, { error: { code: 'model_not_priced', message: '未配置 token 计价' } })
    const client = clientWithBase(fetchImpl)

    const err = await client.agentStream(7, { topic: 'x', model: 'img-m' }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(400)
    expect((err as ApiError).code).toBe('model_not_priced')
  })

  it('analyzeMedia POSTs the media reference to the canvas analyze path', async () => {
    const fetchImpl = stubFetch(200, { text: '# 分镜表\n…' })
    const client = clientWithBase(fetchImpl)

    const input: AnalyzeInput = {
      node_id: 'analysis-1-1',
      media_url: '/api/assets/5/content',
      media_kind: 'video',
      model: 'chat-m',
    }
    await expect(client.analyzeMedia(7, input)).resolves.toEqual({ text: '# 分镜表\n…' })
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/analyze')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))
  })
})

describe('ApiClient asset library (14 号票)', () => {
  const assets = [
    {
      id: 2,
      kind: 'video',
      canvas_id: 7,
      canvas_name: '主画布',
      task_id: 'ct_v',
      model: 'vid-m',
      prompt: 'p',
      url: 'https://vid.example/a.mp4',
      content_type: 'video/mp4',
      size_bytes: 123,
      content_url: '/api/assets/2/content',
      created_at: '2026-09-04T12:00:00Z',
    },
  ]

  it('lists assets with filters as query parameters', async () => {
    const fetchImpl = stubFetch(200, { assets })
    const client = clientWithBase(fetchImpl)

    await expect(client.listAssets({ kind: 'video', canvas_id: 7, limit: 10, offset: 5 })).resolves.toEqual(assets)
    expect(fetchImpl).toHaveBeenCalledWith('/api/assets?kind=video&canvas_id=7&limit=10&offset=5', expect.anything())
  })

  it('omits empty query parameters', async () => {
    const fetchImpl = stubFetch(200, { assets: [] })
    const client = clientWithBase(fetchImpl)

    await expect(client.listAssets()).resolves.toEqual([])
    expect(fetchImpl).toHaveBeenCalledWith('/api/assets', expect.anything())
  })

  it('deletes an asset with DELETE and no body', async () => {
    const fetchImpl = stubFetch(204, null)
    const client = clientWithBase(fetchImpl)

    await expect(client.deleteAsset(2)).resolves.toBeUndefined()
    expect(fetchImpl).toHaveBeenCalledWith('/api/assets/2', expect.objectContaining({ method: 'DELETE' }))
  })
})

describe('ApiClient usage audit', () => {
  const usageLog = {
    id: 12,
    key_id: 7,
    channel_id: 3,
    channel_name: 'deepseek-main',
    public_model: 'deepseek-chat',
    upstream_model: 'ds-up',
    unit: 'token',
    prompt_tokens: 120,
    completion_tokens: 340,
    request: null,
    duration_ms: 1234,
    status: 'success',
    charge_usd: 0.02125,
    upstream_error: '',
    source: 'canvas=1 task=ct_1 node=n1',
    created_at: '2026-09-04T08:00:00Z',
  }

  it('lists usage logs with filters as query parameters and unwraps the page', async () => {
    const fetchImpl = stubFetch(200, { logs: [usageLog], total: 41 })
    const client = clientWithBase(fetchImpl)

    await expect(
      client.listUsageLogs({
        from: '2026-09-01T00:00:00Z',
        to: '2026-09-04T00:00:00Z',
        key_id: 7,
        channel_id: 3,
        model: 'deepseek-chat',
        status: 'success',
        source: 'canvas',
        limit: 25,
        offset: 50,
      }),
    ).resolves.toEqual({ logs: [usageLog], total: 41 })
    expect(fetchImpl).toHaveBeenCalledWith(
      '/api/admin/usage/logs?from=2026-09-01T00%3A00%3A00Z&to=2026-09-04T00%3A00%3A00Z&key_id=7&channel_id=3&model=deepseek-chat&status=success&source=canvas&limit=25&offset=50',
      expect.anything(),
    )
  })

  it('omits empty usage-log parameters', async () => {
    const fetchImpl = stubFetch(200, { logs: [], total: 0 })
    const client = clientWithBase(fetchImpl)

    await expect(client.listUsageLogs()).resolves.toEqual({ logs: [], total: 0 })
    expect(fetchImpl).toHaveBeenCalledWith('/api/admin/usage/logs', expect.anything())
  })

  it('requests summaries with the by dimension plus shared filters', async () => {
    const buckets = [{ day: '2026-09-04', requests: 3, errors: 1, charge_usd: 0.5 }]
    const fetchImpl = stubFetch(200, { buckets })
    const client = clientWithBase(fetchImpl)

    await expect(client.usageSummary({ by: 'day', source: 'direct' })).resolves.toEqual(buckets)
    expect(fetchImpl).toHaveBeenCalledWith(
      '/api/admin/usage/summary?by=day&source=direct',
      expect.anything(),
    )
  })
})

describe('ApiClient uploadAsset (18 号票)', () => {
  it('posts multipart form to /assets/upload and unwraps the asset', async () => {
    const asset = {
      id: 9,
      kind: 'image',
      canvas_id: 0,
      canvas_name: '',
      task_id: '',
      model: '',
      prompt: '',
      url: '',
      content_type: 'image/png',
      size_bytes: 4,
      content_url: '/api/assets/9/content',
      created_at: '2026-09-11T12:00:00Z',
    }
    const fetchImpl = stubFetch(201, { asset })
    const client = clientWithBase(fetchImpl)

    const file = new File([new Uint8Array([0x89, 0x50, 0x4e, 0x47])], 'photo.png', { type: 'image/png' })
    await expect(client.uploadAsset(file, 'image')).resolves.toEqual(asset)

    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/assets/upload')
    expect((init as RequestInit).method).toBe('POST')
    const body = (init as RequestInit).body as FormData
    expect(body).toBeInstanceOf(FormData)
    expect(body.get('kind')).toBe('image')
    expect(body.get('file')).toBe(file)
    // multipart 的 Content-Type 由 fetch 编码时生成,手工设置会丢 boundary。
    expect(new Headers((init as RequestInit).headers).has('Content-Type')).toBe(false)
  })
})

describe('ApiClient storage settings', () => {
  const storage: StorageSettings = {
    driver: 'oss',
    relay_persist: true,
    oss: {
      endpoint: 'oss-cn-hangzhou.aliyuncs.com',
      bucket: 'infinitechance',
      public_base_url: 'https://infinitechance.oss-cn-hangzhou.aliyuncs.com',
      has_access_key: true,
      access_key_hint: '…z9ab',
      has_secret: true,
      secret_hint: '…wxyz',
    },
    cos: {
      endpoint: '',
      bucket: '',
      public_base_url: '',
      has_secret_id: false,
      has_secret_key: false,
    },
    updated_at: '2026-09-11T12:00:00Z',
  }

  it('getStorageSettings unwraps the storage envelope', async () => {
    const fetchImpl = stubFetch(200, { storage })
    const client = clientWithBase(fetchImpl)

    await expect(client.getStorageSettings()).resolves.toEqual(storage)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/settings/storage')
    expect((init as RequestInit).method).toBe('GET')
  })

  it('updateStorageSettings PUTs the config (blank secrets keep stored ones)', async () => {
    const fetchImpl = stubFetch(200, { storage })
    const client = clientWithBase(fetchImpl)

    const input: StorageSettingsInput = {
      driver: 'oss',
      oss: {
        endpoint: 'oss-cn-hangzhou.aliyuncs.com',
        bucket: 'infinitechance',
        public_base_url: '',
        access_key: '',
        secret_key: '',
      },
    }
    await expect(client.updateStorageSettings(input)).resolves.toEqual(storage)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/settings/storage')
    expect((init as RequestInit).method).toBe('PUT')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))
  })
})

// ---- 桌宠(92 号票上传/画布面,94 号票多桌宠管理)----

// S3 评审修复:上限常量是给 UI 用的镜像,值钉死与后端 internal/settings
// 的 MaxCustomPets / MaxPetsTotal 对齐(漂移即此测红)。
describe('pets 上限镜像常量', () => {
  it('mirror the backend caps (MaxCustomPets=20 / MaxPetsTotal=21)', () => {
    expect(MAX_CUSTOM_PETS).toBe(20)
    expect(MAX_PETS_TOTAL).toBe(21)
  })
})

describe('ApiClient pets (94 号票多桌宠)', () => {
  const entry: PetEntry = {
    id: '3f2504e0-4f89-11d3-9a0c-0305e82c3301',
    name: '皮皮',
    greeting: '你好',
    chips: ['帮我建一组分镜'],
    model: 'chat-main',
    idle_image: 'uploads/20261120/aaa.gif',
    interactive_image: '',
  }
  const doc: PetsDocument = {
    active_id: 'default',
    pets: [
      { id: 'default', name: '绿毛球', greeting: '', chips: [], model: '', idle_image: '', interactive_image: '' },
      entry,
    ],
    updated_at: '2026-11-20T12:00:00Z',
  }

  it('getPets unwraps the doc envelope from the gateway admin path', async () => {
    const fetchImpl = stubFetch(200, { doc })
    const client = clientWithBase(fetchImpl)

    await expect(client.getPets()).resolves.toEqual(doc)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/pets')
    expect((init as RequestInit).method).toBe('GET')
  })

  it('createPet POSTs the entry input and unwraps the created pet', async () => {
    const fetchImpl = stubFetch(201, { pet: entry })
    const client = clientWithBase(fetchImpl)

    const input: PetEntryInput = { name: '皮皮', chips: ['帮我建一组分镜'] }
    await expect(client.createPet(input)).resolves.toEqual(entry)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/pets')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))
  })

  it('updatePet PUTs the merge input to the entry path', async () => {
    const fetchImpl = stubFetch(200, { pet: entry })
    const client = clientWithBase(fetchImpl)

    const input: PetEntryInput = { greeting: '换个问候', chips: [] }
    await expect(client.updatePet(entry.id, input)).resolves.toEqual(entry)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe(`/api/admin/pets/${encodeURIComponent(entry.id)}`)
    expect((init as RequestInit).method).toBe('PUT')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))
  })

  it('deletePet DELETEs the entry path and tolerates the empty 204 body', async () => {
    const fetchImpl = stubFetch(204, undefined)
    const client = clientWithBase(fetchImpl)

    await expect(client.deletePet(entry.id)).resolves.toBeUndefined()
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe(`/api/admin/pets/${encodeURIComponent(entry.id)}`)
    expect((init as RequestInit).method).toBe('DELETE')
  })

  it('setPetActive PUTs the pointer body to the active path and unwraps the doc', async () => {
    const fetchImpl = stubFetch(200, { doc })
    const client = clientWithBase(fetchImpl)

    await expect(client.setPetActive(entry.id)).resolves.toEqual(doc)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/pets/active')
    expect((init as RequestInit).method).toBe('PUT')
    expect((init as RequestInit).body).toBe(JSON.stringify({ id: entry.id }))
  })

  it('uploadPetImage posts multipart file to the gateway admin path and unwraps the image', async () => {
    const image = { key: 'uploads/20261119/x.gif', content_type: 'image/gif', size_bytes: 6 }
    const fetchImpl = stubFetch(201, { image })
    const client = clientWithBase(fetchImpl)

    const file = new File([new Uint8Array([0x47, 0x49, 0x46, 0x38])], 'pet.gif', { type: 'image/gif' })
    await expect(client.uploadPetImage(file)).resolves.toEqual(image)

    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/admin/settings/pet/image')
    expect((init as RequestInit).method).toBe('POST')
    const body = (init as RequestInit).body as FormData
    expect(body).toBeInstanceOf(FormData)
    expect(body.get('file')).toBe(file)
    // multipart 的 Content-Type 由 fetch 编码时生成,手工设置会丢 boundary。
    expect(new Headers((init as RequestInit).headers).has('Content-Type')).toBe(false)
  })

  it('getPetConfig unwraps the canvas-side pet envelope', async () => {
    const info: PetConfigInfo = {
      name: '绿毛球',
      greeting: '',
      chips: [],
      model: '',
      idle_image: '',
      interactive_image: '',
    }
    const fetchImpl = stubFetch(200, { pet: info })
    const client = clientWithBase(fetchImpl)

    await expect(client.getPetConfig()).resolves.toEqual(info)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/pet/config')
    expect((init as RequestInit).method).toBe('GET')
  })
})

// ---- 画布助手(91 号票)----

describe('ApiClient canvas assistant (91 号票)', () => {
  it('assistantSession CRUD posts/lists/patches/deletes on the assistant paths', async () => {
    const session = {
      id: 5, canvas_id: 7, title: '', mode: 'ask',
      messages: [{ role: 'user', content: '你好' }],
      created_at: '2026-11-19T00:00:00Z', updated_at: '2026-11-19T00:00:00Z',
    }
    const fetchImpl = stubFetch(201, { session })
    const client = clientWithBase(fetchImpl)

    const input: CreateAssistantSessionInput = {}
    await expect(client.createAssistantSession(7, input)).resolves.toEqual({ session })
    let [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/assistant/sessions')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))

    fetchImpl.mockClear()
    await client.listAssistantSessions(7)
    ;[url] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/assistant/sessions')

    fetchImpl.mockClear()
    await client.updateAssistantSession(7, 5, { mode: 'full' })
    ;[url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/assistant/sessions/5')
    expect((init as RequestInit).method).toBe('PATCH')
    expect((init as RequestInit).body).toBe('{"mode":"full"}')

    fetchImpl.mockClear()
    await client.deleteAssistantSession(7, 5)
    ;[url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/assistant/sessions/5')
    expect((init as RequestInit).method).toBe('DELETE')
  })

  it('sendAssistantReceipt posts the receipt to the session receipts path', async () => {
    const fetchImpl = stubFetch(204, null)
    const client = clientWithBase(fetchImpl)

    const input: AssistantReceiptInput = {
      call_id: 'call_1',
      status: 'applied',
      result: { nodes: [{ index: 0, id: 'image-9' }] },
    }
    await client.sendAssistantReceipt(7, 5, input)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/assistant/sessions/5/receipts')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))
  })

  it('assistantStream relays the five shapes and resolves with done text', async () => {
    const raw =
      'data: {"type":"delta","text":"好的。"}\n\n' +
      'data: {"type":"tool_call","id":"c1","name":"create_nodes","args":{"nodes":[{"type":"image"}]}}\n\n' +
      'data: {"type":"tool_result","id":"c1","name":"create_nodes","summary":"已应用","payload":{"nodes":[{"index":0,"id":"image-9"}]}}\n\n' +
      'data: {"type":"done","text":"好的。","summary":"本轮工具调用:create_nodes(已应用)"}\n\n' +
      'data: [DONE]\n\n'
    const fetchImpl = sseFetch(raw)
    const client = clientWithBase(fetchImpl)

    const calls: unknown[] = []
    const results: unknown[] = []
    const input: AssistantStreamInput = { session_id: 5, message: '加一个节点', model: 'chat-m' }
    await expect(client.assistantStream(7, input, { onToolCall: (ev) => calls.push(ev), onToolResult: (ev) => results.push(ev) })).resolves.toEqual({
      text: '好的。',
      summary: '本轮工具调用:create_nodes(已应用)',
    })
    expect(calls).toHaveLength(1)
    expect(results).toHaveLength(1)
    const [url, init] = fetchImpl.mock.calls[0]
    expect(url).toBe('/api/canvases/7/assistant/stream')
    expect((init as RequestInit).method).toBe('POST')
    expect((init as RequestInit).body).toBe(JSON.stringify(input))
  })

  it('assistantStream surfaces the receipt timeout error frame', async () => {
    const raw = 'data: {"type":"error","error":{"code":"receipt_timeout","message":"等待前端回执超时"}}\n\n'
    const client = clientWithBase(sseFetch(raw))
    const err = await client
      .assistantStream(7, { session_id: 5, message: '改', model: 'chat-m' })
      .catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).code).toBe('receipt_timeout')
  })

  it('assistantStream throws when the stream ends without done', async () => {
    const client = clientWithBase(sseFetch('data: {"type":"delta","text":"半句"}\n\n'))
    const err = await client.assistantStream(7, { session_id: 5, message: 'x', model: 'chat-m' }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).code).toBe('upstream_error')
  })

  it('assistantStream surfaces pre-stream validation errors as ApiError', async () => {
    const client = clientWithBase(stubFetch(400, { error: { code: 'model_not_priced', message: '未配置 token 计价' } }))
    const err = await client.assistantStream(7, { session_id: 5, message: 'x', model: 'img-m' }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(400)
    expect((err as ApiError).code).toBe('model_not_priced')
  })
})

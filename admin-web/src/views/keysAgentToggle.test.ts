// Agent 面作用域开关(98 号票):乐观更新、失败回滚、忙时忽略——列表上的
// 一个开关必须保证的三件事。
import type { ApiKeyRecord } from '@infinitechance/api'
import { describe, expect, it } from 'vitest'
import { nextTick, ref } from 'vue'

import { useAgentToggle } from './keysAgentToggle'

function row(id: number, agent_enabled: boolean): ApiKeyRecord {
  return {
    id,
    name: `k${id}`,
    prefix: `sk-${id}`,
    quota_usd: 0,
    status: 'active',
    agent_enabled,
    expires_at: null,
    revoked_at: null,
    created_at: '',
    updated_at: '',
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, reject, resolve }
}

describe('useAgentToggle', () => {
  it('先原地翻状态,请求成功后以服务端返回的行替换', async () => {
    const keys = ref([row(1, false), row(2, true)])
    const pending = deferred<ApiKeyRecord>()
    const calls: Array<[number, boolean]> = []
    const { toggle, togglingId } = useAgentToggle(keys, (id, enabled) => {
      calls.push([id, enabled])
      return pending.promise
    })

    const done = toggle(keys.value[0]!, true)
    await nextTick()
    expect(keys.value.map((k) => k.agent_enabled)).toEqual([true, true])
    expect(togglingId.value).toBe(1)

    pending.resolve({ ...row(1, true), name: '服务端改名' })
    await expect(done).resolves.toBe(true)
    expect(calls).toEqual([[1, true]])
    expect(keys.value[0]).toMatchObject({ agent_enabled: true, name: '服务端改名' })
    expect(togglingId.value).toBeNull()
  })

  it('请求失败时回滚该行并把错误抛给调用方', async () => {
    const keys = ref([row(1, false)])
    const pending = deferred<ApiKeyRecord>()
    const { toggle, togglingId } = useAgentToggle(keys, () => pending.promise)

    const done = toggle(keys.value[0]!, true)
    await nextTick()
    expect(keys.value[0]!.agent_enabled).toBe(true)

    pending.reject(new Error('网络断了'))
    await expect(done).rejects.toThrow('网络断了')
    expect(keys.value).toEqual([row(1, false)])
    expect(togglingId.value).toBeNull()
  })

  it('上一行还在翻转时忽略新的点击,不发请求', async () => {
    const keys = ref([row(1, false), row(2, false)])
    const pending = deferred<ApiKeyRecord>()
    let calls = 0
    const { toggle } = useAgentToggle(keys, () => {
      calls++
      return pending.promise
    })

    const first = toggle(keys.value[0]!, true)
    await expect(toggle(keys.value[1]!, true)).resolves.toBe(false)
    expect(calls).toBe(1)
    expect(keys.value.map((k) => k.agent_enabled)).toEqual([true, false])

    pending.resolve(row(1, true))
    await first
    await expect(toggle(keys.value[1]!, true)).resolves.toBe(true)
    expect(calls).toBe(2)
  })
})

import type { ApiKeyRecord } from '@infinitechance/api'
import { ref, type Ref } from 'vue'

/** 一次开关请求:对应 PUT /admin/keys/:id/agent,回服务端刷新后的 key 行。 */
export type AgentToggleUpdate = (id: number, enabled: boolean) => Promise<ApiKeyRecord>

/**
 * API key 列表上的 Agent 面作用域开关(98 号票)。开关是轻请求:原地先翻
 * 状态更跟手,失败回滚该行;同一时刻只允许一行在翻转,免得并发点击互相
 * 回滚。已吊销/已过期的 key 照常可翻——开关只是许可,可用性由状态裁决
 * (与服务端一致)。KeysView 只负责把 togglingId 接到 Switch 的 loading、
 * 把 toggle 接到 @change 并把抛出的错误提示出来。
 */
export function useAgentToggle(keys: Ref<ApiKeyRecord[]>, update: AgentToggleUpdate) {
  /** 正在翻转中的行 id;null = 空闲。 */
  const togglingId = ref<number | null>(null)

  function replace(id: number, row: ApiKeyRecord) {
    keys.value = keys.value.map((k) => (k.id === id ? row : k))
  }

  /**
   * 翻转一行。返回是否真的发出了请求——上一行还在翻转时直接忽略(返回
   * false)。请求失败时该行已回滚,错误原样抛给调用方去提示。
   */
  async function toggle(key: ApiKeyRecord, enabled: boolean): Promise<boolean> {
    if (togglingId.value !== null) {
      return false
    }
    togglingId.value = key.id
    replace(key.id, { ...key, agent_enabled: enabled })
    try {
      replace(key.id, await update(key.id, enabled))
    } catch (e) {
      replace(key.id, key)
      throw e
    } finally {
      togglingId.value = null
    }
    return true
  }

  return { togglingId, toggle }
}

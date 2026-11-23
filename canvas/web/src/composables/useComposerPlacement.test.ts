// 90 号票:composer 常规/展开两态各估高(readFileSync 范式不适用于
// composable,这里直接以最小 fake 节点驱动 computed,连 Vue 响应式一起
// 验)。估高值是 clamp 行为的契约:改对话框布局要连本测试一起改。
import { describe, expect, it } from 'vitest'
import { computed, ref } from 'vue'
import type { GraphNode, ViewportTransform } from '@vue-flow/core'

import { useComposerPlacement } from './useComposerPlacement'

/** 最小节点形状:composable 只读 position 与 dimensions。 */
function fakeNode(x: number, y: number, w = 200, h = 160): GraphNode {
  return {
    position: { x, y },
    dimensions: { width: w, height: h },
  } as unknown as GraphNode
}

function place(node: GraphNode | null, mode: 'image' | 'video', expanded: boolean, wrapW = 1600, wrapH = 900) {
  const style = useComposerPlacement({
    node: computed(() => node),
    mode: ref(mode),
    expanded: ref(expanded),
    wrapEl: ref({ clientWidth: wrapW, clientHeight: wrapH } as HTMLDivElement),
    viewport: ref<ViewportTransform>({ x: 0, y: 0, zoom: 1 }),
  })
  return style.value
}

/** 96 号票:对话框底缘距画布区底缘的最小距离 = 视图胶囊条上缘(距下 14 +
 * 高 38)+ 避让间距 12。票面几何的字面量,不从 viewDock 导入(否则两头同改
 * 一起漂,钉不住)。 */
const DOCK_CLEAR = 64

describe('useComposerPlacement(90 号票:常规/展开两态各估高)', () => {
  it('无节点时隐藏(v-if 兜底不变)', () => {
    expect(place(null, 'image', false)).toEqual({ display: 'none' })
  })

  it('贴节点正下方 + 12px,水平居中(换算不变)', () => {
    const s = place(fakeNode(300, 100), 'image', false)
    expect(s.left).toBe('400px')
    expect(s.top).toBe('272px')
    expect(s.transform).toBe('translateX(-50%)')
  })

  it('96 号票·靠左节点:对话框左缘停在工具岛右缘 + 避让间距,不压工具岛', () => {
    // 期望值出自票面几何:工具岛距左 14 + 宽 56 = 右缘 70,再留避让间距 12 →
    // 对话框左缘 82;返回值是中心,加半宽 280 = 362。
    expect(place(fakeNode(100, 100), 'image', false).left).toBe('362px')
    // 节点再往左也一样:左界是硬下限。
    expect(place(fakeNode(-400, 100), 'image', false).left).toBe('362px')
  })

  it('常规态底部 clamp:画布矮时按模式估高收(视频比图片高),底缘让开视图胶囊条', () => {
    const wrapH = 560
    const img = place(fakeNode(300, 100), 'image', false, 1600, wrapH)
    const vid = place(fakeNode(300, 100), 'video', false, 1600, wrapH)
    expect(img.top).toBe(`${wrapH - DOCK_CLEAR - 328}px`)
    expect(vid.top).toBe(`${wrapH - DOCK_CLEAR - 364}px`)
  })

  it('展开态 textarea 翻倍(+124),clamp 更收紧;画布过矮时兜底 8px', () => {
    const wrapH = 560
    const img = place(fakeNode(300, 100), 'image', true, 1600, wrapH)
    const vid = place(fakeNode(300, 100), 'video', true, 1600, wrapH)
    expect(img.top).toBe(`${wrapH - DOCK_CLEAR - 452}px`)
    expect(vid.top).toBe(`${wrapH - DOCK_CLEAR - 488}px`)
    const tiny = place(fakeNode(300, 100), 'video', true, 1600, 120)
    expect(tiny.top).toBe('8px')
  })

  it('96 号票·靠下节点:对话框底缘停在视图胶囊条上缘 + 避让间距,不压胶囊条', () => {
    // 期望值出自票面几何:胶囊条距下 14 + 高 38 = 上缘距底 52,再留避让间距 12
    // → 对话框底缘距画布区底缘 64;减图片常规态估高 328 = 508。节点自然位置
    // (572)落在旧下界之内、新下界之外 —— 这条钉住的是胶囊条让位本身。
    expect(place(fakeNode(300, 400), 'image', false, 1600, 900).top).toBe('508px')
  })

  it('96 号票·窄视口退化:左右界相撞时左界优先(工具岛不让位),对话框右侧溢出', () => {
    // 画布 600 宽装不下「左界 362 + 半宽 280」:右界(600 - 288 = 312)低于左界,
    // 夹到左界 —— 靠左、靠右的节点都停在 362,不出现负位移区间。
    expect(place(fakeNode(100, 100), 'image', false, 600, 900).left).toBe('362px')
    expect(place(fakeNode(560, 100), 'image', false, 600, 900).left).toBe('362px')
  })

  it('96 号票·1440×900 最低可用档:靠左靠下的节点,对话框完整落在工具岛与胶囊条之外', () => {
    const s = place(fakeNode(0, 724), 'image', false, 1440, 900)
    // 左缘 362 - 280 = 82(工具岛右缘 70 + 12);右缘 642,距画布右缘 798。
    // 底缘 508 + 328 = 836 = 900 - 64(胶囊条上缘 + 避让间距)。
    expect(s.left).toBe('362px')
    expect(s.top).toBe('508px')
  })
})

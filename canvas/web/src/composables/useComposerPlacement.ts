import { computed, type ComputedRef, type Ref } from 'vue'
import type { GraphNode, ViewportTransform } from '@vue-flow/core'

import {
  COMPOSER_AVOID_GAP,
  TOOL_RAIL_LEFT,
  TOOL_RAIL_WIDTH,
  VIEW_DOCK_BOTTOM,
  VIEW_DOCK_HEIGHT,
} from '../viewDock'

/** 悬浮定位:贴选中节点正下方(视口变换 + 节点尺寸换算成画布区坐标,
 * 拖动/缩放/图片加载都跟随),并 clamp 在画布区内。90 号票重排后,clamp
 * 的估算高度按模式 × 常规/展开两态取档:展开 toggle 把 textarea
 * min-height 120 → 240(约 +124px),视频参考条带角色行比图片条略高。
 * 58 号票阶段一自 CanvasEditorView 抽出,90 号票加 expanded 档;96 号票起
 * clamp 另为画布左缘的工具岛与左下角的视图胶囊条预留避让区(宽度不变)。 */
export function useComposerPlacement(opts: {
  node: ComputedRef<GraphNode | null>
  mode: Ref<'image' | 'video'>
  /** 展开态(90 号票):输入区大留白两档,展开时 clamp 估算高 +124。 */
  expanded: Ref<boolean>
  wrapEl: Ref<HTMLDivElement | null>
  viewport: Ref<ViewportTransform>
}): ComputedRef<Record<string, string>> {
  const { node, mode, expanded, wrapEl, viewport } = opts
  return computed<Record<string, string>>(() => {
    const n = node.value
    if (!n) {
      // v-if 已挡住渲染,这里只是类型兜底。
      const hidden: Record<string, string> = { display: 'none' }
      return hidden
    }
    const vp = viewport.value
    const wrapW = wrapEl.value?.clientWidth ?? 0
    const wrapH = wrapEl.value?.clientHeight ?? 0
    const halfW = 280
    const estH = (mode.value === 'video' ? 364 : 328) + (expanded.value ? 124 : 0)
    const dims = n.dimensions
    const left = vp.x + (n.position.x + (dims?.width ?? 200) / 2) * vp.zoom
    const top = vp.y + (n.position.y + (dims?.height ?? 160)) * vp.zoom + 12
    // 96 号票:画布左缘有常驻的工具岛,夹取为它预留避让区 —— 左界 = 工具岛
    // 右缘 + 避让间距(宽度不变,只限位移范围)。左右界相撞(画布比「岛 +
    // 对话框」还窄)时左界优先:工具岛不让位,对话框右侧溢出,与此前贴左
    // 优先同向。数值取自 viewDock.ts 的几何常量。
    const minLeft = TOOL_RAIL_LEFT + TOOL_RAIL_WIDTH + COMPOSER_AVOID_GAP + halfW
    const clampedLeft = Math.min(Math.max(left, minLeft), Math.max(wrapW - halfW - 8, minLeft))
    // 画布左下角有常驻的视图胶囊条:对话框底缘停在它的上缘 + 避让间距(同上,
    // 只限位移范围)。画布矮到装不下时仍兜底贴顶 8px(胶囊条此时被压,破就破)。
    const dockClear = VIEW_DOCK_BOTTOM + VIEW_DOCK_HEIGHT + COMPOSER_AVOID_GAP
    const clampedTop = Math.min(Math.max(top, 8), Math.max(wrapH - dockClear - estH, 8))
    const placed: Record<string, string> = {
      left: `${clampedLeft}px`,
      top: `${clampedTop}px`,
      transform: 'translateX(-50%)',
    }
    return placed
  })
}

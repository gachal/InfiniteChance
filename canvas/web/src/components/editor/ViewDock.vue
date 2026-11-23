<script setup lang="ts">
// 视图胶囊条(96 号票):画布左下角的悬浮胶囊,装视图导航。第一段:回全景 ·
// 缩小 · 缩放滑杆 · 放大 + 百分比读数;一道细竖线;第二段:小地图开关 ·
// 帮助。纯上抛组件:缩放态由视图经 zoom 传入(滑杆位置与读数都由它换算),
// 小地图开关态由 minimapOpen 传入。回全景 / 缩小 / 放大只报意图,步长与
// 参数(回全景同快捷键 F 那一套)留在视图。
// 滑杆是指针件:指针操作一结束(pointerup)就主动让出焦点 —— <input> 聚焦
// 时键盘守卫把它算作「正在输入」,F / ? / ⌘Z 会一直失效到失焦;方向键
// 调整不经 pointerup,焦点保留,可以连按。
import {
  sliderToZoom,
  VIEW_DOCK_BOTTOM,
  VIEW_DOCK_HEIGHT,
  VIEW_DOCK_LEFT,
  zoomToSlider,
  ZOOM_SLIDER_MAX,
  ZOOM_SLIDER_MIN,
} from '../../viewDock'
import CanvasIcons from './CanvasIcons.vue'

defineProps<{
  /** 画布当前缩放(倍率,0.2–2):滑杆位置与百分比读数都由它换算。 */
  zoom: number
  /** 小地图是否开着:按下态与 aria-pressed 由它驱动。 */
  minimapOpen: boolean
}>()

const emit = defineEmits<{
  /** 回全景(同快捷键 F)。 */
  fit: []
  zoomOut: []
  zoomIn: []
  /** 拖动滑杆:载荷是换算并钳制后的画布倍率,拖动过程中连续上抛。 */
  'update:zoom': [zoom: number]
  toggleMinimap: []
  help: []
}>()

function onSliderInput(event: Event): void {
  const el = event.currentTarget as HTMLInputElement | null
  if (el) {
    emit('update:zoom', sliderToZoom(Number(el.value)))
  }
}

/** 指针操作结束即让出焦点(理由见文件头)。 */
function onSliderPointerUp(event: PointerEvent): void {
  const el = event.currentTarget as HTMLInputElement | null
  el?.blur()
}
</script>

<template>
  <!-- 定位数值绑 viewDock.ts 的常量(单一事实源)。挂在画布区里
       (.canvas-wrap 是 position: relative),left / bottom 相对画布区左下角。 -->
  <div
    class="view-dock"
    role="toolbar"
    aria-label="视图导航"
    :style="{
      left: `${VIEW_DOCK_LEFT}px`,
      bottom: `${VIEW_DOCK_BOTTOM}px`,
      height: `${VIEW_DOCK_HEIGHT}px`,
    }"
  >
    <div class="dock-seg">
      <button
        type="button"
        class="dock-key"
        title="回全景(F)"
        aria-label="回全景"
        @click="emit('fit')"
      >
        <CanvasIcons name="fit" />
      </button>
      <button
        type="button"
        class="dock-key"
        title="缩小"
        aria-label="缩小"
        @click="emit('zoomOut')"
      >
        <CanvasIcons name="minus" />
      </button>
      <input
        type="range"
        class="dock-slider"
        :min="ZOOM_SLIDER_MIN"
        :max="ZOOM_SLIDER_MAX"
        step="1"
        :value="zoomToSlider(zoom)"
        aria-label="缩放"
        @input="onSliderInput"
        @pointerup="onSliderPointerUp"
      >
      <button
        type="button"
        class="dock-key"
        title="放大"
        aria-label="放大"
        @click="emit('zoomIn')"
      >
        <CanvasIcons name="plus" />
      </button>
      <span class="dock-zoom">{{ zoomToSlider(zoom) }}%</span>
    </div>
    <span
      class="dock-divider"
      aria-hidden="true"
    />
    <div class="dock-seg">
      <button
        type="button"
        class="dock-key"
        title="小地图"
        aria-label="小地图"
        :aria-pressed="minimapOpen"
        @click="emit('toggleMinimap')"
      >
        <CanvasIcons name="map" />
      </button>
      <button
        type="button"
        class="dock-key"
        title="帮助(?)"
        aria-label="帮助"
        @click="emit('help')"
      >
        <CanvasIcons name="help" />
      </button>
    </div>
  </div>
</template>

<style scoped>
/* 浮面壳:浮面填充 + 1px 控制线外缘 + 胶囊圆角 + 控件浮影(ToolRail 同族,
   接班 vue-flow 缩放控件与小地图那一档「常驻悬浮件」)。z 领
   --z-canvas-float:高于桌宠与画布内容,低于右键菜单、编辑层、帮助浮层与
   灯箱。left / bottom / height 绑 viewDock.ts 的常量(见模板 :style),
   这里不写第二份。 */
.view-dock {
  position: absolute;
  z-index: var(--z-canvas-float);
  display: flex;
  align-items: center;
  gap: var(--sp-xs);
  padding: 0 5px;
  background: var(--bg-navy);
  border: 1px solid var(--line-control);
  border-radius: var(--r-pill);
  box-shadow: var(--shadow-control);
}

.dock-seg {
  display: flex;
  align-items: center;
  gap: 2px;
}

.dock-key {
  display: grid;
  place-items: center;
  width: 28px;
  height: 28px;
  padding: 0;
  border: none;
  border-radius: var(--r-md);
  background: transparent;
  color: var(--text-secondary);
  cursor: pointer;
  /* 焦点环走全局 :focus-visible,这里不自写。 */
  transition:
    background-color var(--dur-fast) var(--ease),
    color var(--dur-fast) var(--ease);
}

.dock-key:hover {
  background: var(--wash-soft);
  color: var(--text-primary);
}

/* 小地图开关的按下态:状态只住在 aria-pressed 上,样式跟着它走。与 hover
   同权重、源序在后 —— 按下的开关悬停时仍是按下态。 */
.dock-key[aria-pressed='true'] {
  background: var(--wash-active);
  color: var(--text-primary);
}

/* 分两段的细竖线:分区线档(与面板头部分割线同一档)。 */
.dock-divider {
  align-self: stretch;
  width: 1px;
  margin: 9px 3px;
  background: var(--line-section);
}

/* 缩放滑杆:原生外观 + accent-color(仓库既有滑杆同款),不另画轨道。 */
.dock-slider {
  width: 96px;
  height: 28px;
  margin: 0;
  accent-color: var(--primary);
  cursor: pointer;
}

/* 百分比读数:等宽数字 + 定宽,20% ↔ 200% 之间位数变化时整条胶囊不抖。 */
.dock-zoom {
  min-width: 42px;
  padding-right: var(--sp-xs);
  color: var(--text-secondary);
  font-size: var(--fs-label);
  font-variant-numeric: tabular-nums;
  text-align: center;
}
</style>

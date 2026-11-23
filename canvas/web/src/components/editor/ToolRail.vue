<script setup lang="ts">
// 工具岛(96 号票):画布左缘垂直居中的常驻胶囊,创建与面板的常驻入口。
// 自上而下:白圆「+」→ 素材库 / 生成记录 / 上传三枚图标键。纯上抛组件:
// 「+」只报菜单锚点用得到的两条边(按钮 client 矩形的右缘与顶缘),菜单开在
// 哪、落点在哪都由视图决定(自工具岛添加的节点走无锚点落位,没有右键坐标
// 可用);三键是 toggle,开关状态在视图手里,本组件不做开启态标记(票面);
// 唯一的入参是 uploading —— 上传进行中把上传键禁掉。
import { TOOL_RAIL_LEFT, TOOL_RAIL_WIDTH } from '../../viewDock'
import CanvasIcons from './CanvasIcons.vue'

/** 「+」按钮的 client 坐标锚点:菜单左上角开在「右缘 + 间距、顶缘」处(右键
 * 菜单本就用 client 坐标,同一口径)。只带用得到的两条边,左缘与底缘不报。 */
export interface ToolRailAnchor {
  right: number
  top: number
}

const emit = defineEmits<{
  /** 点「+」:载荷是按钮此刻的 client 坐标锚点。 */
  plus: [anchor: ToolRailAnchor]
  toggleAssets: []
  toggleRecords: []
  upload: []
}>()

/** 量按钮真实渲染出的矩形,而不是取事件坐标:键盘触发 click 时没有坐标,
 * 而菜单位置本来只跟按钮在哪有关。 */
function onPlus(event: MouseEvent): void {
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  emit('plus', { right: rect.right, top: rect.top })
}

defineProps<{
  /** 上传进行中:上传键禁用。与右键菜单「上传」条目读视图里的同一个状态——
   * 在途时再选的文件会被 onUploadChange 的守卫静默丢弃,入口本身要关掉。 */
  uploading: boolean
}>()
</script>

<template>
  <!-- 定位数值绑 viewDock.ts 的常量(单一事实源)。挂在画布区里
       (.canvas-wrap 是 position: relative),top: 50% 即画布区纵向中点。 -->
  <div
    class="tool-rail"
    role="toolbar"
    aria-label="画布工具"
    aria-orientation="vertical"
    :style="{ left: `${TOOL_RAIL_LEFT}px`, width: `${TOOL_RAIL_WIDTH}px` }"
  >
    <button
      type="button"
      class="rail-plus"
      title="添加(创作 / 规划 / 组织 / 面板)"
      aria-label="添加"
      @click="onPlus"
    >
      <CanvasIcons name="plus" />
    </button>
    <button
      type="button"
      class="rail-key"
      title="素材库"
      aria-label="素材库"
      @click="emit('toggleAssets')"
    >
      <CanvasIcons name="folder" />
    </button>
    <button
      type="button"
      class="rail-key"
      title="生成记录"
      aria-label="生成记录"
      @click="emit('toggleRecords')"
    >
      <CanvasIcons name="history" />
    </button>
    <button
      type="button"
      class="rail-key"
      title="上传"
      aria-label="上传"
      :disabled="uploading"
      @click="emit('upload')"
    >
      <CanvasIcons name="upload" />
    </button>
  </div>
</template>

<style scoped>
/* 浮面壳:浮面填充 + 1px 控制线外缘 + 胶囊圆角(右键菜单 / 帮助浮层同族),
   配控件浮影 —— 它接班的正是 vue-flow 缩放控件与小地图那一档「常驻但
   不属于画布平面的悬浮件」。z 领 --z-canvas-float:高于桌宠与画布内容,
   低于右键菜单、编辑层、帮助浮层与灯箱。left / width 绑 viewDock.ts 的
   常量(见模板 :style),这里不写第二份。 */
.tool-rail {
  position: absolute;
  top: 50%;
  transform: translateY(-50%);
  z-index: var(--z-canvas-float);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--sp-xs);
  padding: var(--sp-sm);
  background: var(--bg-navy);
  border: 1px solid var(--line-control);
  border-radius: var(--r-pill);
  box-shadow: var(--shadow-control);
}

.tool-rail button {
  flex-shrink: 0;
  display: grid;
  place-items: center;
  padding: 0;
  border: none;
  border-radius: var(--r-pill);
  cursor: pointer;
  /* 焦点环走全局 :focus-visible,这里不自写。transform 也挂在基形上:「+」的
     主按钮微动效要用它,而 transition 是简写 —— 写进 .rail-plus 会被这条
     (.tool-rail button 权重更高)整体压掉。 */
  transition:
    background-color var(--dur-fast) var(--ease),
    color var(--dur-fast) var(--ease),
    transform var(--dur-fast) var(--ease);
}

/* 白圆「+」:全岛唯一的主操作(95 号票:白底 + 墨字),与下方三键隔一档。 */
.rail-plus {
  width: 40px;
  height: 40px;
  margin-bottom: var(--sp-xs);
  background: var(--primary);
  color: var(--primary-ink);
}

.rail-plus:hover {
  background: var(--primary-hover);
}

/* 主按钮微动效(DESIGN.md Motion 的 skill 数字):hover 上步 1px、按下回沉并
   微缩;hover 进入 150、按下 90 两档走 token。只在真指针环境生效,触屏不
   表演(登录主按钮、IP 页主按钮同款)。 */
@media (hover: hover) and (pointer: fine) {
  .rail-plus:hover:not(:disabled) {
    transform: translateY(-1px);
  }

  .rail-plus:active:not(:disabled) {
    transform: translateY(0) scale(0.985);
    transition-duration: var(--dur-press);
  }
}

/* 图标键:静默融合浮面,hover 才显底。三键是 toggle,不做开启态(票面)。 */
.rail-key {
  width: 36px;
  height: 36px;
  background: transparent;
  color: var(--text-secondary);
}

.rail-key:hover:not(:disabled) {
  background: var(--wash-soft);
  color: var(--text-primary);
}

/* 禁用态(上传进行中的上传键):opacity 0.4 + not-allowed,不改色,也不响应
   hover(DESIGN.md Buttons·Disabled)。 */
.rail-key:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}
</style>

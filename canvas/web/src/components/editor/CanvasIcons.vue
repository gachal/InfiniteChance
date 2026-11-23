<script setup lang="ts">
// 画布 chrome 的内联图标集(96 号票):工具岛与视图胶囊条用的八枚,单文件
// 自绘、零 npm 依赖 —— 现行纪律是不引图标库(76、77 号票),此前全站的
// 「图形」都靠文字与 CSS 画,图标键是第一批真图标。统一 24 画布、1.5px
// 描边、圆头圆角、不填充、currentColor:粗细与颜色由 <svg> 上的描边属性
// 一处定,每枚只交路径串,不各带一份描边参数。颜色随按钮的 color 走
// (「+」白圆上自然就是 --primary-ink),本文件不含任何色值。
const ICON_PATHS = {
  // 添加:工具岛白圆「+」,胶囊条上同一枚兼作放大。
  plus: ['M12 5v14', 'M5 12h14'],
  // 素材库。
  folder: ['M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z'],
  // 生成记录:钟面 + 逆时针回溯箭头(环收进箭尖,箭头是直角折线)。
  history: ['M3.5 12a8.5 8.5 0 1 0 1-3.5', 'M4.5 3.5v5h5', 'M12 7.5V12l3.8 2.2'],
  // 上传:出托盘的上行箭头。
  upload: [
    'M12 15.5V4',
    'M7.5 8.5 12 4l4.5 4.5',
    'M4 15.5v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3',
  ],
  // 回全景:四角取景框 + 居中的内容块(把内容收进视野)。
  fit: [
    'M4 9V6a2 2 0 0 1 2-2h3',
    'M15 4h3a2 2 0 0 1 2 2v3',
    'M20 15v3a2 2 0 0 1-2 2h-3',
    'M9 20H6a2 2 0 0 1-2-2v-3',
    'M9.5 9.5h5v5h-5z',
  ],
  // 缩小。
  minus: ['M5 12h14'],
  // 小地图:三折地图,两条折线。
  map: ['M3 6.5 9 4l6 2.5L21 4v13.5L15 20l-6-2.5L3 20z', 'M9 4v13.5', 'M15 6.5V20'],
  // 帮助:问号。句点画成极小的圆环 —— 环孔比描边还细,描完就是实心点,
  // 又不必给这一笔单独放宽描边。
  help: [
    'M9.2 9.4a3 3 0 1 1 4.3 1.85c-.8.6-1.5 1.2-1.5 2.75',
    'M12 17.8a.5.5 0 1 0 0-1 .5.5 0 1 0 0 1',
  ],
} as const

export type CanvasIconName = keyof typeof ICON_PATHS

defineProps<{
  name: CanvasIconName
}>()
</script>

<template>
  <!-- 装饰件:按钮自带 aria-label,图标对读屏隐藏。 -->
  <svg
    class="canvas-icon"
    viewBox="0 0 24 24"
    width="18"
    height="18"
    fill="none"
    stroke="currentColor"
    stroke-width="1.5"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <path
      v-for="(d, i) in ICON_PATHS[name]"
      :key="i"
      :d="d"
    />
  </svg>
</template>
